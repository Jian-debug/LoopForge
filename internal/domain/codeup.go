package domain

import (
	"net/url"
	"regexp"
	"strings"
)

const (
	GitPlatformCodeup = "codeup"
	CodeupHost        = "codeup.aliyun.com"
	MRProjectCodeup   = "codeup:" + CodeupHost + "/"
)

var codeupChange = regexp.MustCompile("^/(.+)/change/([1-9][0-9]*)/?$")
var codeupPage = regexp.MustCompile("/(change|changes|tree|blob|commits|commit|compare|branches|tags|settings|merge_requests|pull)(/|$)")

// CodeupPath keeps the organization and every subgroup in the API identifier.
func CodeupPath(path string) (string, bool) {
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if !strings.Contains(path, "/") || codeupPage.MatchString(path) {
		return "", false
	}
	for _, part := range strings.Split(path, "/") {
		if !externalPathPart.MatchString(part) || part == "." || part == ".." {
			return "", false
		}
	}
	return path, true
}

func CodeupRepositoryPath(raw string) (string, bool) {
	raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "git clone "))
	if path, ok := strings.CutPrefix(raw, "git@"+CodeupHost+":"); ok {
		return CodeupPath(path)
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Hostname(), CodeupHost) || u.RawPath != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	switch u.Scheme {
	case "https":
		if u.User != nil || u.Port() != "" && u.Port() != "443" {
			return "", false
		}
	case "ssh":
		if u.User.String() != "git" || u.Port() != "" && u.Port() != "22" {
			return "", false
		}
	default:
		return "", false
	}
	return CodeupPath(u.Path)
}

// Use the last successful gate even when the MR has since been merged or closed.
// A link quoted in an artifact or tool log is never proof of delivery.
func (r Run) verifiedCodeupMR(rc RepositoryContext) (DeliveryMR, bool) {
	var last *NodeRun
	var match DeliveryMR
	for _, n := range r.Nodes {
		if n == nil || n.Status != "succeeded" || last != nil && !n.FinishedAt.After(last.FinishedAt) {
			continue
		}
		for _, mr := range n.VerifiedCodeupMRs {
			if mr.RepositoryID == rc.RepositoryID && mr.Project == rc.DeliveryProject() && mr.SourceBranch == rc.WorkBranch {
				mr.GongfengState = mr.State
				last, match = n, mr
			}
		}
	}
	return match, last != nil
}

// Missing evidence must not fall through to the legacy no-MR completion path.
func (r Run) MissingCodeupDelivery(mrs []DeliveryMR) bool {
	for _, rc := range r.RepositoryContexts() {
		if rc.ReadOnly || rc.AlignOnly || rc.WorkBranch == "" || !strings.HasPrefix(rc.DeliveryProject(), MRProjectCodeup) {
			continue
		}
		found := false
		for _, mr := range mrs {
			if mr.RepositoryID == rc.RepositoryID && mr.Project == rc.DeliveryProject() {
				found = true
				break
			}
		}
		if !found {
			return true
		}
	}
	return false
}

func (r Repository) DeliveryProject() string {
	return (RepositoryContext{CloneURL: r.CloneURL, GongfengProjectID: r.GongfengProjectID}).DeliveryProject()
}

func (r RepositoryContext) DeliveryProject() string {
	if path, ok := CodeupRepositoryPath(r.CloneURL); ok {
		return MRProjectCodeup + path
	}
	return strings.TrimSpace(r.GongfengProjectID)
}
