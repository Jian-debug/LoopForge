package repo

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"agentflow/internal/domain"

	"gorm.io/gorm"
)

// RunIssueAsset is a frozen issue attachment or legacy issue image.
type RunIssueAsset struct {
	ID          string `gorm:"primaryKey;size:32"`
	LegacyImage bool   `gorm:"primaryKey"`
	Name        string `gorm:"size:255"`
	Kind        string `gorm:"size:16"`
	MediaType   string `gorm:"size:128"`
	Data        []byte `gorm:"type:mediumblob"`
}

const MaxInlineIssueAssetBytes = 1 << 20

var ErrIssueAssetTransferRequired = errors.New("执行机器不支持传输需求附件")

func (a RunIssueAsset) CheckInline() error {
	if !a.LegacyImage && len(a.Data) <= MaxInlineIssueAssetBytes && utf8.Valid(a.Data) &&
		(a.Kind == IssueAttachmentKindMarkdown || a.Kind == IssueAttachmentKindHTML || strings.HasPrefix(a.MediaType, "text/") || a.MediaType == "application/json") {
		return nil
	}
	return fmt.Errorf("%w %q，请升级 Runner 至 %s 或更高版本", ErrIssueAssetTransferRequired, a.Name, domain.RunnerVersionArtifactTransfer)
}

// CheckRunnerIssueAssets checks the prospective inputs at preflight. Child
// LOOPs inherit their parent's frozen snapshot, even if the issue was edited.
func (r *RunsRepo) CheckRunnerIssueAssets(ec domain.TelemetryContext, runner domain.Runner) error {
	if ec.IssueID == "" || runner.ID == "" || runner.SupportsArtifactTransfer() {
		return nil
	}
	input := ""
	if issue, ok := r.issues.Issue(ec.IssueID); ok {
		input = issue.Description
	}
	return checkInlineIssueAssets(r.DB, ec.IssueID, ec.ParentRunID, domain.RunnerTask{RunnerID: runner.ID, Prompt: input})
}

// CheckQueuedRunnerIssueAssets uses exactly the snapshot the selected runner
// would execute, even after a later edit to the issue or its parent.
func (r *RunsRepo) CheckQueuedRunnerIssueAssets(run domain.Run, runner domain.Runner) error {
	if run.ExecutionContext.IssueID == "" || runner.ID == "" || runner.SupportsArtifactTransfer() {
		return nil
	}
	return checkInlineIssueAssets(r.DB, run.ExecutionContext.IssueID, run.ID, issueAssetTask(run, runner.ID))
}

func issueAssetTask(run domain.Run, runnerID string) domain.RunnerTask {
	return domain.RunnerTask{RunnerID: runnerID, RunID: run.ID, Prompt: run.Input, Sandbox: run.WorkflowSnapshot.SandboxSnapshot, ProjectCredentialIDs: run.WorkflowSnapshot.ProjectCredentialIDs}
}

func (r *RunsRepo) HasLegacyIssueImages(ec domain.TelemetryContext) (bool, error) {
	var count int64
	q := r.DB.Model(&issueImageRow{}).Where("issue_id = ?", ec.IssueID)
	if ec.ParentRunID != "" {
		q = r.DB.Model(&runIssueAssetRow{}).Where("run_id = ? AND legacy_image = ?", ec.ParentRunID, true)
	}
	err := q.Count(&count).Error
	return count != 0, err
}

func checkInlineIssueAssets(tx *gorm.DB, issueID, frozenRunID string, task domain.RunnerTask) error {
	// Stream only the first budget+1 bytes. A larger value cannot be inlined.
	var q *gorm.DB
	if frozenRunID != "" {
		q = tx.Raw(`SELECT name, kind, media_type, substr(data, 1, ?) AS data FROM run_issue_assets WHERE run_id = ? AND legacy_image = ?`, MaxInlineIssueAssetBytes+1, frozenRunID, false)
	} else {
		q = tx.Raw(`SELECT name, kind, media_type, substr(data, 1, ?) FROM issue_attachments WHERE issue_id = ?`, MaxInlineIssueAssetBytes+1, issueID)
	}
	rows, err := q.Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	// Include known task fields and count escaped JSON bytes on the wire.
	// Leave one legacy input file's budget for node-specific fields, the
	// manifest and other handoffs. The final assembled task is checked again.
	envelope, err := json.Marshal(map[string]any{"task": task})
	if err != nil {
		return err
	}
	remaining := domain.LegacyRunnerTaskPayloadLimit - len(envelope) - MaxInlineIssueAssetBytes
	for rows.Next() {
		var asset RunIssueAsset
		if err := rows.Scan(&asset.Name, &asset.Kind, &asset.MediaType, &asset.Data); err != nil {
			return err
		}
		if err := asset.CheckInline(); err != nil {
			return err
		}
		encoded, err := json.Marshal(domain.RunnerInputFile{Path: asset.Name, Content: string(asset.Data)})
		if err != nil {
			return err
		}
		remaining -= len(encoded) + 1
		if remaining < 0 {
			return fmt.Errorf("%w：附件合计编码后超出旧版 8 MiB 任务的可用容量，请升级 Runner 至 %s 或更高版本", ErrIssueAssetTransferRequired, domain.RunnerVersionArtifactTransfer)
		}
	}
	return rows.Err()
}

type runIssueAssetRow struct {
	RunID         string `gorm:"primaryKey;size:64"`
	RunIssueAsset `gorm:"embedded"`
	Position      int
}

func (runIssueAssetRow) TableName() string { return "run_issue_assets" }

func (r *RunsRepo) RunIssueAssets(runID string) ([]RunIssueAsset, error) {
	var assets []RunIssueAsset
	err := r.DB.Model(&runIssueAssetRow{}).Where("run_id = ?", runID).
		Order("legacy_image DESC, position, id").Find(&assets).Error
	return assets, err
}

func (r *RunsRepo) RunIssueAsset(runID, assetID string, legacyImage bool) (RunIssueAsset, error) {
	var row runIssueAssetRow
	err := r.DB.Where("run_id = ? AND id = ? AND legacy_image = ?", runID, assetID, legacyImage).Take(&row).Error
	return row.RunIssueAsset, err
}

// freezeRunIssueAssets runs in the admission transaction before any worker
// can claim the run. A sub-LOOP uses the inputs its parent was started with.
func (r *RunsRepo) freezeRunIssueAssets(tx *gorm.DB, run domain.Run) error {
	if run.IsWorkspace() || run.ExecutionContext.IssueID == "" {
		return nil
	}
	if parentID := run.ExecutionContext.ParentRunID; parentID != "" {
		return tx.Exec(`INSERT INTO run_issue_assets (run_id, id, legacy_image, name, kind, media_type, data, position)
			SELECT ?, id, legacy_image, name, kind, media_type, data, position FROM run_issue_assets WHERE run_id = ?`,
			run.ID, parentID).Error
	}

	issueID := run.ExecutionContext.IssueID
	if err := r.issues.lockIssueAttachmentOwner(tx, issueID); err != nil {
		if errors.Is(err, ErrIssueNotFound) {
			return nil
		}
		return err
	}
	if err := tx.Exec(`INSERT INTO run_issue_assets (run_id, id, legacy_image, name, kind, media_type, data, position)
		SELECT ?, id, ?, name, ?, media_type, data, position FROM issue_images WHERE issue_id = ?`,
		run.ID, true, IssueAttachmentKindImage, issueID).Error; err != nil {
		return err
	}
	return tx.Exec(`INSERT INTO run_issue_assets (run_id, id, legacy_image, name, kind, media_type, data, position)
		SELECT ?, id, ?, name, kind, media_type, data, position FROM issue_attachments WHERE issue_id = ?`,
		run.ID, false, issueID).Error
}
