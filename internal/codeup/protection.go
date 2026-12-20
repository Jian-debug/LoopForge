package codeup

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Only work with exact rules. Never shadow an existing source rule, or
// broaden a target ACL. The administrator provisions the target separately.
type protection struct {
	ID                                  int64
	Branch, UpdatedAt                   string
	AllowPushRoles, AllowMergeRoles     []int
	AllowPushUserIDs, AllowMergeUserIDs []string
}

func (r protection) noPush() bool {
	return r.ID > 0 && r.AllowPushRoles != nil && r.AllowPushUserIDs != nil && len(r.AllowPushRoles) == 0 && len(r.AllowPushUserIDs) == 0
}

func (r protection) locked() bool {
	return r.noPush() && r.AllowMergeRoles != nil && r.AllowMergeUserIDs != nil && len(r.AllowMergeRoles) == 0 && len(r.AllowMergeUserIDs) == 0
}

func (c *Client) protections(ctx context.Context) ([]protection, error) {
	var rules []protection
	headers, err := c.request(ctx, c.repoURL+"/protectedBranches", nil, &rules)
	if err != nil {
		return nil, err
	}
	if pages := headers.Get("X-Total-Pages"); rules == nil || pages != "" && pages != "1" {
		return nil, errors.New("无法完整核对 Codeup 分支保护规则")
	}
	return rules, nil
}

func (c *Client) checkProtection(ctx context.Context, source, target string, lockID int64) error {
	rules, err := c.protections(ctx)
	if err != nil {
		return err
	}
	var targetOK, sourceOK bool
	for _, r := range rules {
		switch {
		case r.Branch == source:
			if lockID == 0 || r.ID != lockID || !r.locked() {
				return errors.New("工作分支已有保护规则或尚未锁定，拒绝覆盖")
			}
			sourceOK = true
		case r.Branch == target:
			targetOK = r.noPush() && r.AllowMergeRoles != nil && len(r.AllowMergeRoles) == 0 && len(r.AllowMergeUserIDs) == 1 && r.AllowMergeUserIDs[0] != ""
		case strings.ContainsAny(r.Branch, "*?["):
			return errors.New("存在通配保护规则，无法安全创建精确工作分支锁")
		}
	}
	if !targetOK || lockID > 0 && !sourceOK {
		return errors.New("自动合并要求锁定工作分支，且目标精确保护规则禁止推送、仅允许一个指定用户合并")
	}
	return nil
}

func (c *Client) lockSource(ctx context.Context, source string) (protection, error) {
	var lock protection
	input := map[string]any{"branch": source, "allowMergeRoles": []int{}, "allowMergeUserIds": []string{}, "allowPushRoles": []int{}, "allowPushUserIds": []string{}}
	if _, err := c.request(ctx, c.repoURL+"/protectedBranches", input, &lock); err != nil {
		return protection{}, fmt.Errorf("创建 Codeup 工作分支锁失败，请核对远端规则 %s: %w", source, err)
	}
	if lock.ID <= 0 || lock.Branch != source {
		return protection{}, fmt.Errorf("无法确认工作分支锁，请核对远端规则 %s", source)
	}
	return lock, nil
}

func (c *Client) unlockSource(parent context.Context, lock protection) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	rules, err := c.protections(ctx)
	if err != nil {
		return err
	}
	for _, r := range rules {
		if r.ID != lock.ID {
			continue
		}
		if r.Branch != lock.Branch || r.UpdatedAt != lock.UpdatedAt || !r.locked() {
			return errors.New("保护规则已变化，保留规则以便核对")
		}
		_, err = c.do(ctx, http.MethodDelete, fmt.Sprintf("%s/protectedBranches/%d", c.repoURL, r.ID), nil, nil)
		return err
	}
	return nil
}
