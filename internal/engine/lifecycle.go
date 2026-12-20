package engine

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"agentflow/internal/apperr"
	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

type graphFinishReason uint8

const (
	finishOther graphFinishReason = iota
	finishFailedNode
	finishAllSinksSkipped
)

const allSinksSkippedMessage = "所有终点节点均被跳过，流程无法完成"

func continuingInterruptedAttempt(nr *domain.NodeRun) bool {
	if nr == nil || nr.Attempt <= 0 || strings.TrimSpace(nr.Error) != "" {
		return false
	}
	return strings.Contains(nr.Activity, "等待恢复")
}

func resetNodeForResume(r *domain.Run, nr *domain.NodeRun, activity string) {
	if nr == nil {
		return
	}
	switch nr.Status {
	case "running", "pending_input":
	default:
		return
	}
	nr.Status = "pending"
	nr.Error = ""
	nr.Activity = activity
	script := false
	for _, node := range r.WorkflowSnapshot.Nodes {
		if node.ID == nr.NodeID && isScriptNode(node) {
			script = true
			break
		}
	}
	if script {
		nr.ResumeSessionID = ""
		return
	}
	if sid := strings.TrimSpace(nr.SessionID); sid != "" {
		nr.ResumeSessionID = sid
	}
}

func resetInFlightNodesForResume(r *domain.Run, activity string) {
	if r == nil {
		return
	}
	for _, nr := range r.Nodes {
		resetNodeForResume(r, nr, activity)
	}
}

// settleStatusForCompletedGraph reports the terminal run status when every
// snapshot node is already finished and nothing is in flight. An empty graph
// is not settled: ResumeInterruptedRuns uses that case to recover orphans
// whose workflow snapshot was never frozen.
func settleStatusForCompletedGraph(wf domain.WorkflowDefinition, r domain.Run) (status, msg string, reason graphFinishReason, ok bool) {
	if wf.CollaborationMode == "group" || len(wf.Nodes) == 0 || r.HasActiveNode() {
		return "", "", finishOther, false
	}
	if allSucceeded(wf, r) {
		return "succeeded", "流水线执行完成", finishOther, true
	}
	if allRoutingFinished(wf, r) {
		return "failed", allSinksSkippedMessage, finishAllSinksSkipped, true
	}
	if hasWaiting(wf, r) {
		return "", "", finishOther, false
	}
	if hasFailed(wf, r) {
		return "failed", pipelineFailedMessage, finishFailedNode, true
	}
	return "", "", finishOther, false
}

// pipelineFailedMessage is the settle reason used when a node is still failed
// and nothing is left to run. A rework can clear that failure before the
// settle is written; callers must drop the settle in that case.
const pipelineFailedMessage = "流水线执行失败"

// scheduledIntegratePending reports that a scheduled run still has to merge its
// work branch into the integration branch. Node success is not the end of that
// run: integrateScheduledRun performs the merge afterwards. Marking the run
// succeeded in that window deletes the checkout while the push is using it.
func scheduledIntegratePending(r domain.Run) bool {
	if strings.TrimSpace(r.ExecutionContext.ScheduleJobID) == "" {
		return false
	}
	for _, rc := range r.RepositoryContexts() {
		if strings.TrimSpace(rc.IntegrateBranch) != "" && strings.TrimSpace(rc.WorkBranch) != "" {
			return true
		}
	}
	return false
}

func canSettleUnowned(r domain.Run, status string) bool {
	if status == "succeeded" && scheduledIntegratePending(r) {
		return false
	}
	got, _, _, ok := settleStatusForCompletedGraph(workflowForRun(nil, r), r)
	return ok && got == status
}

func (e *Engine) schedulerCancel(runID string) context.CancelFunc {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running[runID]
}

func (e *Engine) stopRunScheduler(runID string) {
	if cancel := e.schedulerCancel(runID); cancel != nil {
		cancel()
	}
}

func (e *Engine) isRunSchedulerActive(runID string) bool {
	e.mu.Lock()
	_, ok := e.running[runID]
	e.mu.Unlock()
	return ok
}

// forceTerminate settles a run whose aggregate status disagrees with in-flight
// workers, for example after a partial failure or split-brain recovery.
func (e *Engine) forceTerminate(snapshot domain.Run, status, msg string, audit *domain.RunCancellation) error {
	runID := snapshot.ID
	repair := audit != nil
	var stop context.CancelFunc
	if !repair {
		e.stopRunScheduler(runID)
	}
	updated, err := e.updateRunAfterCheck(runID, repair, func(r domain.Run) (bool, bool, error) {
		if repair {
			if r.Revision != snapshot.Revision || !domain.TerminalRunStatus(r.Status) || !r.HasActiveNode() {
				return true, false, repo.ErrRunDecisionStale
			}
			// A retry can register a different scheduler under the same ID after commit.
			stop = e.schedulerCancel(runID)
		}
		return false, false, nil
	}, func(r *domain.Run) {
		now := time.Now().UTC()
		if repair && !r.CancelRequested {
			e.event(r, "", domain.RunEventCancelRequested, "执行中取消")
			r.Events[len(r.Events)-1].Cancellation = audit
		}
		for _, nr := range r.Nodes {
			if nr == nil {
				continue
			}
			switch nr.Status {
			case "running", "pending_input", "waiting_approval":
				if status == "cancelled" {
					nr.Status = "cancelled"
					nr.Error = ""
					nr.Activity = "已由用户取消"
				} else {
					nr.Status = "failed"
					nr.Error = msg
					nr.RecoveryState = domain.RunRecoveryNone
				}
				nr.FinishedAt = now
			}
		}
		if status == "cancelled" || !domain.TerminalRunStatus(r.Status) {
			r.Status = status
			e.event(r, "", "run."+status, msg)
		}
	})
	if repair && (errors.Is(err, repo.ErrRunDecisionStale) || errors.Is(err, repo.ErrRunLeaseLost) || (!updated && err == nil)) {
		if latest, ok := e.repo.RunState(runID); ok && latest.Status == "cancelled" && !latest.HasActiveNode() {
			return nil
		}
		return apperr.New(apperr.Conflict, "运行状态已变化，取消未生效，请刷新后重试")
	}
	if err != nil || !updated {
		return err
	}
	if stop != nil {
		stop()
	}
	if status == "succeeded" || status == "cancelled" {
		if status == "succeeded" && e.preview != nil {
			if current, ok := e.repo.RunState(runID); ok && e.preview.BeginFinalization(current) {
				return nil
			}
		}
		e.cleanupRunWorkspace(runID)
	}
	return nil
}

// deliveryMRsFromRun resolves one delivery MR per run repository: Gongfeng
// lookup by work branch first, MR-bearing artifacts of the same project next.
func (e *Engine) deliveryMRsFromRun(run domain.Run) ([]domain.DeliveryMR, bool) {
	verified := true
	run.Artifacts = append([]domain.Artifact(nil), run.Artifacts...)
	for i, artifact := range run.Artifacts {
		if artifact.Content != "" || domain.MRArtifactPriority(artifact.Name, artifact.Path, artifact.NodeID) <= 0 {
			continue
		}
		if stored, ok := e.repo.Artifact(run.ID, artifact.ID); ok {
			run.Artifacts[i] = stored
		}
	}
	var byBranch func(domain.RepositoryContext) (domain.DeliveryMR, bool)
	if e.FindBranchMR != nil || e.FindBranchMRsInto != nil || run.RequiresCodeupVerification() {
		byBranch = func(rc domain.RepositoryContext) (domain.DeliveryMR, bool) {
			if project := rc.DeliveryProject(); strings.HasPrefix(project, domain.MRProjectCodeup) {
				if e.FindBranchMRsInto == nil {
					verified = false
					return domain.DeliveryMR{}, false
				}
				target := repositoryBaseBranch(rc)
				proof := run.CodeupProof(rc, target)
				mrs, err := e.FindBranchMRsInto(domain.BranchMRQuery{RemoteProject: project, ProjectID: run.ExecutionContext.ProjectID, ResponsibleUserID: run.ExecutionContext.ResponsibleUserID, SourceBranch: rc.WorkBranch, TargetBranch: target, CodeupProof: proof})
				if err != nil {
					log.Printf("resolve Codeup delivery MR run=%s: %v", run.ID, err)
					verified = false
				} else if len(mrs) == 1 && (proof == nil || proof.IID == mrs[0].IID && proof.Tip == mrs[0].HeadSHA) {
					return mrs[0], true
				} else if proof == nil || proof.IID != 0 || len(mrs) != 0 {
					verified = false
				}
				return domain.DeliveryMR{}, false
			}
			if e.FindBranchMR == nil {
				return domain.DeliveryMR{}, false
			}
			mr, ok, err := e.FindBranchMR(rc.GongfengProjectID, rc.WorkBranch)
			if err != nil {
				log.Printf("resolve delivery MR run=%s project=%s branch=%s: %v", run.ID, rc.GongfengProjectID, rc.WorkBranch, err)
				return domain.DeliveryMR{}, false
			}
			return mr, ok
		}
	}
	mrs := domain.ResolveRunDeliveryMRs(run, byBranch)
	return mrs, verified
}

func (e *Engine) registerRunDelivery(run domain.Run, at time.Time) {
	mrs, verified := e.deliveryMRsFromRun(run)
	if !verified {
		log.Printf("run %s awaiting Codeup delivery verification", run.ID)
		return
	}
	if run.RequiresCodeupVerification() {
		registered, err := e.repo.RegisterCodeupDelivery(run, mrs, at)
		if err != nil {
			log.Printf("register Codeup delivery for run %s: %v", run.ID, err)
		}
		if registered {
			e.updateRun(run.ID, func(r *domain.Run) {
				e.event(r, "", "codeup.delivery.registered", "Codeup 交付核验完成")
			})
		}
		return
	}
	if err := e.repo.MarkIssueDeliveredFromSOPMRs(run.ExecutionContext.IssueID, mrs, at); err != nil {
		log.Printf("register delivery for run %s: %v", run.ID, err)
	}
}

func (e *Engine) RetryCodeupDeliveries() {
	ids, err := e.repo.PendingCodeupDeliveries(time.Now().Add(-time.Minute))
	if err != nil {
		log.Printf("pending Codeup deliveries: %v", err)
		return
	}
	for _, id := range ids {
		run, ok := e.repo.RunState(id)
		if ok && run.Status == "succeeded" && run.RequiresCodeupVerification() && e.repo.CodeupDeliveryCurrent(run) {
			e.registerRunDelivery(run, time.Now().UTC())
		}
	}
}
