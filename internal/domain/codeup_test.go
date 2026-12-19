package domain

import "testing"

func TestCodeupIdentityAndArtifacts(t *testing.T) {
	const root = "https://codeup.aliyun.com/org/group/repo"
	const project = MRProjectCodeup + "org/group/repo"
	for _, raw := range []string{root, root + ".git", "git@codeup.aliyun.com:org/group/repo.git", "ssh://git@codeup.aliyun.com:22/org/group/repo.git"} {
		if (RepositoryContext{CloneURL: raw}).DeliveryProject() != project {
			t.Fatal(raw)
		}
	}
	for _, bad := range []string{root + "/change/12", root + "/blob/main/file", root + "/tree/main", "https://user@codeup.aliyun.com/org/repo", "https://codeup.aliyun.com.evil/org/repo", "http://codeup.aliyun.com/org/repo"} {
		if _, ok := CodeupRepositoryPath(bad); ok {
			t.Fatal(bad)
		}
	}
	for _, bad := range []string{root + "/change/0", root + "/change/1/foo", root + "/change/9999999999999999999999", root + "/-/merge_requests/12", "https://evil.com/org/repo/change/1"} {
		if _, _, _, ok := ParseDeliveryMRURL(bad); ok {
			t.Fatal(bad)
		}
	}
	p, id, u, ok := ParseDeliveryMRURL(root + "/change/12?tab=files#x")
	if !ok || p != project || id != 12 || u != root+"/change/12" {
		t.Fatal(p, id, u)
	}
	run := Run{ExecutionContext: TelemetryContext{ResponsibleUserID: 17}, Repositories: []RepositoryContext{{RepositoryID: "one", CloneURL: root + ".git"}, {RepositoryID: "two", GongfengProjectID: "github:owner/app"}}, Artifacts: []Artifact{
		{Name: "mr-body", Content: "[MR](" + u + ") https://github.com/owner/app/pull/7 https://codeup.aliyun.com/org/other/change/8"},
		{Name: "repository-patch", Content: root + "/change/30"},
	}}
	got := ResolveRunDeliveryMRs(run, nil)
	if len(got) != 2 || got[0].IID != 12 || got[0].RegisteredBy != 17 || got[1].IID != 7 {
		t.Fatal(got)
	}
	run.Artifacts = nil
	run.Telemetry = []TelemetryEvent{{Attributes: map[string]any{"url": u}}}
	if got = ResolveRunDeliveryMRs(run, nil); len(got) != 1 || got[0].URL != u {
		t.Fatal(got)
	}
}
