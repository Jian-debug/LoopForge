package engine

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"agentflow/internal/codeup"
	"agentflow/internal/domain"
	"agentflow/internal/gitegress"
)

// Run the configured project check separately so failure or an early exit
// cannot be masked by the receipt writer. Verify the tested checkout again.
func codeupQuickCommand(check, script string) string {
	return `set -eu
tested=$(git rev-parse HEAD)
readonly tested
git diff --quiet HEAD --
resultdir=$(mktemp -d ./.loopforge-check.XXXXXXXX)
export LOOPFORGE_TEST_REPORT="$resultdir/junit.xml"
sh -ec ` + shellSingleQuote(check) + `
test -s "$LOOPFORGE_TEST_REPORT"
test ! -L "$LOOPFORGE_TEST_REPORT"
test ! -e codeup-junit.xml
test ! -L codeup-junit.xml
mv "$LOOPFORGE_TEST_REPORT" codeup-junit.xml
rmdir "$resultdir"
test "$(git rev-parse HEAD)" = "$tested"
git diff --quiet HEAD --
` + script
}

// Count named cases rather than trusting a command exit code or suite totals.
func codeupTestsPassed(data []byte) bool {
	type testCase struct {
		Name    string    `xml:"name,attr"`
		Status  string    `xml:"status,attr"`
		Failure *struct{} `xml:"failure"`
		Error   *struct{} `xml:"error"`
		Skipped *struct{} `xml:"skipped"`
	}
	type suite struct {
		XMLName  xml.Name
		Tests    *int       `xml:"tests,attr"`
		Failures int        `xml:"failures,attr"`
		Errors   int        `xml:"errors,attr"`
		Skipped  int        `xml:"skipped,attr"`
		Cases    []testCase `xml:"testcase"`
		Suites   []suite    `xml:"testsuite"`
	}
	var root suite
	if xml.Unmarshal(data, &root) != nil || (root.XMLName.Local != "testsuite" && root.XMLName.Local != "testsuites") {
		return false
	}
	passed := 0
	queue := []suite{root}
	for len(queue) > 0 {
		s := queue[0]
		queue = append(queue[1:], s.Suites...)
		if s.Failures != 0 || s.Errors != 0 || s.Skipped < 0 || s.Tests != nil && *s.Tests < s.Skipped {
			return false
		}
		for _, test := range s.Cases {
			if test.Failure != nil || test.Error != nil || strings.TrimSpace(test.Name) == "" {
				return false
			}
			// A skipped suite or a conflicting <skipped/> must never hide a
			// failed or unknown case status.
			switch test.Status {
			case "", "passed", "run", "success":
				if test.Skipped == nil && (s.Tests == nil || *s.Tests > s.Skipped) {
					passed++
				}
			case "skipped", "notrun", "disabled":
				continue
			default:
				return false
			}
		}
	}
	return passed > 0
}

// Match the GitHub delivery SOP's candidate, quick receipt and review marker.
// Only use current-attempt platform archives, never a runner's mutable workspace.
type codeupCandidate struct {
	Run             string
	PR              int
	Base, Head, URL string
}

func approvedCodeupCandidate(run domain.Run, read func(domain.Artifact) ([]byte, error)) (codeupCandidate, error) {
	var c codeupCandidate
	review := run.Nodes["verify"]
	if review == nil || review.GateResult == nil || review.GateResult.Decision != "pass" {
		return c, errors.New("Codeup 审查未明确通过")
	}
	files := map[string]string{"candidate": "intake", "review-diff": "intake", "verify-report": "verify", "quick": "quick", "quick-tests": "quick"}
	bodies := map[string][]byte{}
	for _, art := range run.Artifacts {
		node, needed := files[art.Name]
		if !needed || art.NodeID != node || run.Nodes[node] == nil || run.ArtifactIsStale(art) || art.Attempt != run.Nodes[node].Attempt {
			continue
		}
		if _, dup := bodies[art.Name]; dup || art.Size <= 0 {
			return c, fmt.Errorf("Codeup 审查产物重复或为空 %s", art.Name)
		}
		if art.Name == "review-diff" {
			bodies[art.Name] = nil
			continue
		}
		body, err := read(art)
		if err != nil {
			return c, err
		}
		bodies[art.Name] = body
	}
	if len(bodies) != len(files) || json.Unmarshal(bodies["candidate"], &c) != nil || c.Run != run.ID || c.PR <= 0 || c.URL == "" {
		return c, errors.New("Codeup 审查缺少本轮完整候选版本或产物")
	}
	var quick struct {
		Run, Base, Head, State, TestedHead string
	}
	if json.Unmarshal(bodies["quick"], &quick) != nil || quick.State != "passed" || quick.Run != c.Run || quick.Base != c.Base || quick.Head != c.Head || quick.TestedHead != c.Head {
		return c, errors.New("Codeup 快检未通过或版本与审查不一致")
	}
	if !codeupTestsPassed(bodies["quick-tests"]) {
		return c, errors.New("项目快检需要本次执行的 JUnit 报告，至少一个真实通过用例且无失败或错误")
	}
	marker := fmt.Sprintf("REVIEW_APPROVED %d %s %s", c.PR, c.Base, c.Head)
	count := 0
	for _, line := range strings.Split(string(bodies["verify-report"]), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "REVIEW_APPROVED") {
			if line != marker {
				return c, errors.New("Codeup 审查批准的版本不匹配")
			}
			count++
		}
	}
	if count != 1 {
		return c, errors.New("Codeup 审查报告缺少唯一的版本批准记录")
	}
	return c, nil
}

func (e *Engine) mergeCodeup(ctx context.Context, r domain.Run, node domain.WorkflowNode, gen, attempt int) (domain.CodeupGateProof, error) {
	var p domain.CodeupGateProof
	actor, wf := r.ExecutionContext, r.WorkflowSnapshot
	repos := r.RepositoryContexts()
	if len(repos) != 1 || actor.IssueID == "" || actor.ResponsibleUserID <= 0 || actor.TriggerUserID != actor.ResponsibleUserID || actor.IsEvolutionReplay() || wf.Status != "published" || wf.ProjectID != actor.ProjectID || domain.ValidateWorkflowDAG(wf) != nil {
		return p, errors.New("Codeup 自动合并仅允许责任人触发的单仓库已发布项目 SOP")
	}
	rc := repos[0]
	path, ok := domain.CodeupRepositoryPath(rc.CloneURL)
	if !ok || !rc.CreateNewWorkBranch || rc.ReadOnly || rc.AlignOnly || rc.WorkBranch == "" || rc.BaseBranch != node.CodeupMergeTarget {
		return p, errors.New("Codeup 仓库或实际目标分支与自动合并配置不一致")
	}
	current := func() bool {
		live, err := e.repo.RunWithNodes(r.ID)
		if err != nil || !e.ownsRun(live) || live.Generation != gen || live.Status != "running" || live.CancelRequested || live.PauseRequested || !e.repo.CodeupDeliveryCurrent(live) {
			return false
		}
		// A saved change or a retry invalidates the previous approval.
		published, ok := e.repo.Workflow(r.WorkflowID)
		if !ok || published.ID != wf.ID || published.Version != wf.Version || published.Status != "published" || published.Revision != wf.Revision || published.ProjectID != wf.ProjectID {
			return false
		}
		project, ok := e.repo.Project(actor.ProjectID)
		if !ok || !project.HasWritableMember(actor.ResponsibleUserID) {
			return false
		}
		issue, ok := e.repo.Issue(actor.IssueID)
		if !ok || issue.ProjectID != actor.ProjectID || issue.AssigneeUserID != actor.ResponsibleUserID {
			return false
		}
		ids := issue.EffectiveRepositoryIDs()
		if len(ids) == 0 {
			ids = []string{project.DefaultRepositoryID}
		}
		if len(ids) != 1 || ids[0] != rc.RepositoryID {
			return false
		}
		bound, ok := e.repo.Repository(rc.RepositoryID)
		if !ok || bound.ProjectID != actor.ProjectID || bound.CloneURL != rc.CloneURL {
			return false
		}
		enabled := false
		for _, n := range published.Nodes {
			nr := live.Nodes[n.ID]
			if nr == nil || r.Nodes[n.ID] == nil || nr.Attempt != r.Nodes[n.ID].Attempt || (n.ID == "verify" && (nr.GateResult == nil || nr.GateResult.Decision != "pass")) {
				return false
			}
			if n.ID == node.ID {
				enabled = n.CodeupTrustProtection && node.CodeupTrustProtection && n.CodeupMergeTarget == node.CodeupMergeTarget && nr.Status == "running" && nr.Attempt == attempt
			} else if nr.Status != "succeeded" {
				return false
			}
		}
		return enabled
	}
	if !current() {
		return p, errors.New("Codeup 任务、流程版本或前置步骤已失效")
	}
	c, err := approvedCodeupCandidate(r, func(a domain.Artifact) ([]byte, error) {
		_, body, err := e.repo.OpenArtifactContent(ctx, r.ID, a.ID)
		if err != nil {
			return nil, err
		}
		defer body.Close()
		data, err := io.ReadAll(io.LimitReader(body, 1<<20))
		if err != nil || int64(len(data)) != a.Size {
			return nil, fmt.Errorf("无法完整读取审查产物 %s", a.Name)
		}
		return data, nil
	})
	if err != nil {
		return p, err
	}
	p = domain.CodeupGateProof{RepositoryID: rc.RepositoryID, Project: rc.DeliveryProject(), Source: rc.WorkBranch, Target: rc.BaseBranch, Tip: c.Head, IID: c.PR}
	if c.URL != domain.GongfengMRURL(p.Project, p.IID) {
		return p, errors.New("Codeup MR 地址与当前仓库不一致")
	}
	cred, _ := e.repo.GitHTTPCredentialForHost(ctx, actor.ResponsibleUserID, domain.CodeupHost)
	client, err := codeup.New(gitegress.Client(e.repo.PlatformGitHTTPSAddresses), cred, path)
	if err != nil {
		return p, err
	}
	return p, client.MergeReviewed(ctx, p, c.Base, current)
}
