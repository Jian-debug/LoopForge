// Package codeup implements the Yunxiao central-site change request API.
package codeup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"agentflow/internal/domain"
)

var ErrNotFound = errors.New("Codeup HTTP 404，请检查仓库、分支及令牌权限")

const base = "https://openapi-rdc.aliyuncs.com/oapi/v1/codeup/organizations/"

type Client struct {
	http                         *http.Client
	token, path, orgURL, repoURL string
}

func New(client *http.Client, cred domain.GitHTTPCredentialSecret, path string) (*Client, error) {
	if cred.Host != domain.CodeupHost || cred.Platform != domain.GitPlatformCodeup || cred.Token == "" {
		return nil, errors.New("请为 codeup.aliyun.com 配置 Codeup 个人访问令牌")
	}
	clean, ok := domain.CodeupPath(path)
	if !ok || clean != path {
		return nil, errors.New("Codeup 仓库路径无效")
	}
	org, _, _ := strings.Cut(path, "/")
	root := base + org
	return &Client{http: client, token: cred.Token, path: path, orgURL: root, repoURL: root + "/repositories/" + url.PathEscape(path)}, nil
}

// All destinations are constructed above. Never include the response body or credentials in errors.
func (c *Client) request(ctx context.Context, endpoint string, input, out any) (http.Header, error) {
	method := http.MethodGet
	if input != nil {
		method = http.MethodPost
	}
	return c.do(ctx, method, endpoint, input, out)
}

func (c *Client) do(ctx context.Context, method, endpoint string, input, out any) (http.Header, error) {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-yunxiao-token", c.token)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Codeup API: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		if res.StatusCode == http.StatusNotFound {
			return nil, ErrNotFound
		}
		if res.StatusCode == http.StatusForbidden {
			return nil, errors.New("Codeup HTTP 403，请检查云效组织 IP 白名单、仓库与令牌权限")
		}
		return nil, fmt.Errorf("Codeup HTTP %d，请检查仓库、分支及令牌权限", res.StatusCode)
	}
	if out == nil {
		return res.Header, nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out); err != nil {
		return nil, errors.New("Codeup 响应格式无效")
	}
	return res.Header, nil
}

func (c *Client) BranchHead(ctx context.Context, branch string) (string, error) {
	if !domain.ValidNewWorkBranchName(branch) {
		return "", errors.New("Codeup 分支名无效")
	}
	var ref struct {
		Name   string
		Commit struct{ ID string }
	}
	if _, err := c.request(ctx, c.repoURL+"/branches/"+url.PathEscape(branch), nil, &ref); err != nil {
		return "", err
	}
	if ref.Name != branch || ref.Commit.ID == "" {
		return "", errors.New("无法确认 Codeup 远端分支提交")
	}
	return ref.Commit.ID, nil
}

// MR gates compare the pushed SHA with the reviewed source version, not the
// branch tip (which can advance before Codeup has updated the review).
func (c *Client) ReviewHead(ctx context.Context, id int) (string, error) {
	source, _, err := c.reviewRefs(ctx, id)
	return source, err
}

func (c *Client) reviewRefs(ctx context.Context, id int) (string, string, error) {
	var patches []struct {
		RelatedMergeItemType, CommitID string
		VersionNo                      int
	}
	if _, err := c.request(ctx, c.repoURL+"/changeRequests/"+strconv.Itoa(id)+"/diffs/patches", nil, &patches); err != nil {
		return "", "", err
	}
	version, head := -1, ""
	targetVersion, target := -1, ""
	for _, p := range patches {
		if p.RelatedMergeItemType == "MERGE_TARGET" && p.VersionNo > targetVersion {
			targetVersion, target = p.VersionNo, p.CommitID
		}
		if p.RelatedMergeItemType == "MERGE_SOURCE" && p.VersionNo > version {
			version, head = p.VersionNo, p.CommitID
		}
	}
	if head == "" {
		return "", "", errors.New("Codeup 尚未返回 MR 源版本，请稍后核验")
	}
	return head, target, nil
}

func (c *Client) RepositoryID(ctx context.Context) (int64, error) {
	var repo struct{ ID int64 }
	if _, err := c.request(ctx, c.repoURL, nil, &repo); err != nil {
		return 0, err
	}
	if repo.ID <= 0 {
		return 0, errors.New("Codeup 未返回仓库 ID")
	}
	return repo.ID, nil
}

type change struct {
	LocalID                          int
	SourceProjectID, TargetProjectID int64
	SourceBranch, TargetBranch       string
	State, Status                    string
}

func (m change) delivery(path string) (domain.DeliveryMR, error) {
	state := m.Status
	if state == "" {
		state = m.State
	}
	switch strings.ToUpper(state) {
	case "UNDER_DEV", "UNDER_REVIEW", "TO_BE_MERGED", "OPENED":
		state = "opened"
	case "MERGED", "CLOSED":
		state = strings.ToLower(state)
	default:
		return domain.DeliveryMR{}, errors.New("Codeup 合并请求状态未知")
	}
	if m.LocalID <= 0 || m.TargetBranch == "" {
		return domain.DeliveryMR{}, errors.New("Codeup 合并请求缺少编号或目标分支")
	}
	project := domain.MRProjectCodeup + path
	return domain.DeliveryMR{URL: domain.GongfengMRURL(project, m.LocalID), IID: m.LocalID, Project: project, SourceBranch: m.SourceBranch, TargetBranch: m.TargetBranch, GongfengState: state, State: state}, nil
}

func (c *Client) Get(ctx context.Context, id int) (domain.DeliveryMR, error) {
	var m change
	if _, err := c.request(ctx, c.repoURL+"/changeRequests/"+strconv.Itoa(id), nil, &m); err != nil {
		return domain.DeliveryMR{}, err
	}
	if m.LocalID != id {
		return domain.DeliveryMR{}, errors.New("Codeup 合并请求编号不一致")
	}
	return m.delivery(c.path)
}

// VerifyGate rechecks the exact review, including a merge that deleted the source ref.
func (c *Client) VerifyGate(ctx context.Context, repo int64, proof domain.CodeupGateProof) ([]domain.DeliveryMR, error) {
	tip, err := c.BranchHead(ctx, proof.Source)
	missing := errors.Is(err, ErrNotFound)
	if err != nil && !missing {
		return nil, err
	}
	if !missing && tip != proof.Tip {
		return nil, errors.New("Codeup 工作分支在门禁后已变化，请重新核验")
	}
	if proof.IID == 0 {
		if missing && proof.Tip != "-" {
			return nil, errors.New("Codeup 无法确认门禁时的工作分支")
		}
		return nil, nil
	}
	var m change
	if _, err := c.request(ctx, c.repoURL+"/changeRequests/"+strconv.Itoa(proof.IID), nil, &m); err != nil {
		return nil, err
	}
	if m.LocalID != proof.IID || m.SourceProjectID != repo || m.TargetProjectID != repo || m.SourceBranch != proof.Source || m.TargetBranch != proof.Target {
		return nil, errors.New("Codeup 合并请求与门禁记录的仓库或分支不一致")
	}
	mr, err := m.delivery(c.path)
	if err != nil {
		return nil, err
	}
	if mr.State != "merged" && (missing || mr.State != "opened") {
		return nil, errors.New("Codeup 源分支缺失或合并请求已关闭")
	}
	mr.HeadSHA, err = c.ReviewHead(ctx, mr.IID)
	if err != nil {
		return nil, err
	}
	if mr.HeadSHA != proof.Tip {
		return nil, errors.New("Codeup 合并请求的源提交与门禁记录不一致")
	}
	return []domain.DeliveryMR{mr}, nil
}

func (c *Client) CheckMRRead(ctx context.Context, id int64) error {
	var list []change
	_, err := c.request(ctx, fmt.Sprintf("%s/changeRequests?projectIds=%d&perPage=1", c.orgURL, id), nil, &list)
	if err == nil && list == nil {
		return errors.New("Codeup 合并请求列表无效")
	}
	return err
}

// FindOpen only matches same-repository changes. A fork can have the same branch name.
func (c *Client) FindOpen(ctx context.Context, repo int64, source, target string) (domain.DeliveryMR, bool, error) {
	return c.find(ctx, repo, source, target, "opened", "")
}

// FindReviewed also accepts a merged change covering the exact pushed commit.
// Without a gate, require a live open review of the current branch tip.
func (c *Client) FindReviewed(ctx context.Context, repo int64, source, target, tip string) (domain.DeliveryMR, bool, error) {
	if tip == "" {
		head, err := c.BranchHead(ctx, source)
		if err != nil {
			return domain.DeliveryMR{}, false, err
		}
		return c.find(ctx, repo, source, target, "opened", head)
	}
	mr, ok, err := c.find(ctx, repo, source, target, "opened", tip)
	if ok || err != nil {
		return mr, ok, err
	}
	return c.find(ctx, repo, source, target, "merged", tip)
}

func (c *Client) find(ctx context.Context, repo int64, source, target, state, tip string) (domain.DeliveryMR, bool, error) {
	var zero domain.DeliveryMR
	for page := 1; page <= 100; page++ {
		endpoint := fmt.Sprintf("%s/changeRequests?projectIds=%d&state=%s&page=%d&perPage=20", c.orgURL, repo, state, page)
		var list []change
		headers, err := c.request(ctx, endpoint, nil, &list)
		if err != nil {
			return zero, false, err
		}
		if list == nil {
			return zero, false, errors.New("Codeup 合并请求列表无效")
		}
		for _, m := range list {
			if m.SourceProjectID != repo || m.TargetProjectID != repo || m.SourceBranch != source || m.TargetBranch != target {
				continue
			}
			mr, err := m.delivery(c.path)
			if err != nil {
				return zero, false, err
			}
			if mr.State != state {
				continue
			}
			if tip != "" {
				mr.HeadSHA, err = c.ReviewHead(ctx, mr.IID)
				if err != nil {
					return zero, false, err
				}
				if mr.HeadSHA != tip {
					continue
				}
			}
			return mr, true, nil
		}
		// Codeup can repeat the final page in X-Next-Page, even for an empty list.
		total, _ := strconv.Atoi(headers.Get("X-Total-Pages"))
		next := headers.Get("X-Next-Page")
		if total > 0 && page < total {
			continue
		}
		if total > 0 || next == "0" || len(list) < 20 && (next == "" || next == strconv.Itoa(page)) {
			return zero, false, nil
		}
	}
	return zero, false, errors.New("Codeup 合并请求列表未查完")
}

func (c *Client) Ensure(ctx context.Context, source, target, title, description string) (domain.DeliveryMR, error) {
	var zero domain.DeliveryMR
	if !domain.ValidNewWorkBranchName(source) || !domain.ValidNewWorkBranchName(target) || source == target {
		return zero, errors.New("请提供不同的有效源分支和目标分支")
	}
	if strings.TrimSpace(title) == "" || utf8.RuneCountInString(title) > 256 || utf8.RuneCountInString(description) > 10000 {
		return zero, errors.New("Codeup 标题须为 1 至 256 字，描述最多 10000 字")
	}
	repo, err := c.RepositoryID(ctx)
	if err != nil {
		return zero, err
	}
	if mr, ok, err := c.FindOpen(ctx, repo, source, target); ok || err != nil {
		return mr, err
	}
	input := map[string]any{"sourceProjectId": repo, "targetProjectId": repo, "sourceBranch": source, "targetBranch": target, "title": title, "description": description}
	var m change
	if _, err := c.request(ctx, c.repoURL+"/changeRequests", input, &m); err != nil {
		// A concurrent request may have created it, or the response may have been lost.
		if mr, ok, _ := c.FindOpen(ctx, repo, source, target); ok {
			return mr, nil
		}
		return zero, err
	}
	if m.SourceProjectID != repo || m.TargetProjectID != repo || m.SourceBranch != source || m.TargetBranch != target {
		return zero, errors.New("Codeup 返回的仓库或分支不匹配")
	}
	return m.delivery(c.path)
}
