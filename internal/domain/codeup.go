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

// CodeupMRRequest describes a single operation on a frozen LOOP checkout.
type CodeupMRRequest struct {
	// Filled by the daemon from the claimed task, never trusted from a command.
	Attempt     int    `json:"attempt,omitempty"`
	Path        string `json:"path"`
	Source      string `json:"source"`
	Target      string `json:"target"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// CodeupGateProof freezes only the identity, never an old review state.
// IID zero means the gate observed no outstanding commits at this tip.
type CodeupGateProof struct {
	RepositoryID string `json:"repositoryId"`
	Project      string `json:"project"`
	Source       string `json:"source"`
	Target       string `json:"target"`
	Tip          string `json:"tip"`
	IID          int    `json:"iid,omitempty"`
}

func (r Run) CodeupProof(rc RepositoryContext, target string) *CodeupGateProof {
	var last *NodeRun
	var match *CodeupGateProof
	for _, n := range r.Nodes {
		if n == nil || n.Status != "succeeded" || last != nil && !n.FinishedAt.After(last.FinishedAt) {
			continue
		}
		for _, proof := range n.VerifiedCodeupMRs {
			if proof.RepositoryID == rc.RepositoryID && proof.Project == rc.DeliveryProject() && proof.Source == rc.WorkBranch && proof.Target == target {
				last, match = n, &proof
			}
		}
	}
	return match
}

// A legacy backfill has no live source tip and cannot safely infer completion.
func (r Run) RequiresCodeupVerification() bool {
	for _, rc := range r.RepositoryContexts() {
		if !rc.ReadOnly && !rc.AlignOnly && rc.WorkBranch != "" && strings.HasPrefix(rc.DeliveryProject(), MRProjectCodeup) {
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
