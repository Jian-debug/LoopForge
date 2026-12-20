package codeup

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"agentflow/internal/domain"
)

var fullSHA = regexp.MustCompile("^[0-9a-f]{40}$")

type mergeDetail struct {
	change
	AllRequirementsPass, SupportMergeFastForwardOnly bool
	ConflictCheckStatus, MergedRevision              string
	UnResolvedCommentCount                           *int
}

// MergeReviewed never creates or retargets a change. Codeup has no expected-head
// parameter. Check both refs immediately before POST and verify the resulting SHA.
// A retry after an ambiguous response may observe an already completed merge.
func (c *Client) MergeReviewed(ctx context.Context, p domain.CodeupGateProof, baseSHA string, current func() bool) error {
	if p.IID <= 0 || p.Project != domain.MRProjectCodeup+c.path || p.Source == p.Target || !fullSHA.MatchString(baseSHA) || !fullSHA.MatchString(p.Tip) || p.Tip == baseSHA {
		return errors.New("Codeup 审查版本无效")
	}
	repo, err := c.RepositoryID(ctx)
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("%s/changeRequests/%d", c.repoURL, p.IID)
	var m mergeDetail
	if _, err = c.request(ctx, endpoint, nil, &m); err != nil {
		return err
	}
	if m.LocalID != p.IID || m.SourceProjectID != repo || m.TargetProjectID != repo || m.SourceBranch != p.Source || m.TargetBranch != p.Target {
		return errors.New("Codeup MR 与审查的仓库或分支不一致")
	}
	if m.Status == "MERGED" {
		return c.verifyMerged(ctx, p, m)
	}
	if m.Status != "TO_BE_MERGED" || !m.AllRequirementsPass || !m.SupportMergeFastForwardOnly || m.ConflictCheckStatus != "NO_CONFLICT" || m.UnResolvedCommentCount == nil || *m.UnResolvedCommentCount != 0 {
		return errors.New("Codeup MR 未满足快速合并条件，请检查状态、冲突、评论及仓库门禁")
	}
	head, target, err := c.reviewRefs(ctx, p.IID)
	if err != nil {
		return err
	}
	if head != p.Tip || target != baseSHA {
		return errors.New("Codeup MR 版本已变化，请重新审查")
	}
	for _, ref := range []struct{ name, sha string }{{p.Target, baseSHA}, {p.Source, p.Tip}} {
		sha, err := c.BranchHead(ctx, ref.name)
		if err != nil {
			return err
		}
		if sha != ref.sha {
			return fmt.Errorf("Codeup 分支 %s 已变化，请重新审查", ref.name)
		}
	}
	if current == nil || !current() {
		return errors.New("Codeup 合并任务已失效")
	}
	var result mergeDetail
	if _, err = c.request(ctx, endpoint+"/merge", map[string]any{"mergeType": "ff-only", "removeSourceBranch": false}, &result); err != nil {
		return err
	}
	if result.SourceProjectID != repo || result.TargetProjectID != repo {
		return errors.New("无法确认 Codeup 合并仓库")
	}
	return c.verifyMerged(ctx, p, result)
}

func (c *Client) verifyMerged(ctx context.Context, p domain.CodeupGateProof, m mergeDetail) error {
	if m.LocalID != p.IID || m.SourceBranch != p.Source || m.TargetBranch != p.Target || m.Status != "MERGED" || m.MergedRevision != p.Tip {
		return errors.New("Codeup 合并结果与审查版本不一致，请核实远端")
	}
	tip, err := c.BranchHead(ctx, p.Target)
	if err != nil {
		return err
	}
	if tip != p.Tip {
		return errors.New("Codeup 目标分支与审查后的提交不一致")
	}
	return nil
}
