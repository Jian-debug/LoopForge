package engine

import (
	"testing"

	"agentflow/internal/domain"
)

func TestCodeupConflictingJUnitStatus(t *testing.T) {
	for _, status := range []string{"failed", "error", "unknown"} {
		for _, child := range []string{"", "<skipped/>"} {
			for _, counts := range []string{`tests="1" skipped="1"`, `tests="1"`, `tests="0"`} {
				report := `<testsuites><testsuite><testcase name="passed"/></testsuite><testsuite ` + counts + `><testcase name="conflict" status="` + status + `">` + child + `</testcase></testsuite></testsuites>`
				if codeupTestsPassed([]byte(report)) {
					t.Errorf("accepted conflicting result %s", report)
				}
			}
		}
	}
}

func TestCodeupReviewUsesCurrentApproval(t *testing.T) {
	for _, tc := range []string{"ok", "blocked", "ambiguous", "wrong-head", "old", "quick", "missing-diff", "other-run", "untested", "zero-tests", "failed-test", "skipped-test", "missing-report", "mixed", "mixed-failure"} {
		t.Run(tc, func(t *testing.T) {
			r := domain.Run{ID: "run-1", Nodes: map[string]*domain.NodeRun{}}
			for _, id := range []string{"intake", "verify", "quick"} {
				r.Nodes[id] = &domain.NodeRun{Status: "succeeded", Attempt: 1}
			}
			r.Nodes["verify"].GateResult = &domain.GateResult{Decision: "pass"}
			marker := "REVIEW_APPROVED 7 a b"
			r.Artifacts = []domain.Artifact{
				newArtifact(r.ID, "intake", 1, "candidate", "", "", []byte(`{"run":"run-1","pr":7,"base":"a","head":"b","url":"link"}`)),
				newArtifact(r.ID, "verify", 1, "verify-report", "", "", []byte("review\r\n"+marker+"\r\n")),
				newArtifact(r.ID, "quick", 1, "quick", "", "", []byte(`{"state":"passed","run":"run-1","base":"a","head":"b","testedHead":"b"}`)),
				newArtifact(r.ID, "quick", 1, "quick-tests", "", "", []byte(`<testsuites><testsuite tests="1"><testcase name="test_real"/></testsuite></testsuites>`)),
				newArtifact(r.ID, "intake", 1, "review-diff", "", "", []byte("diff")),
			}
			switch tc {
			case "blocked":
				r.Nodes["verify"].GateResult.Decision = "human"
			case "ambiguous":
				r.Artifacts[1].Content += marker
			case "wrong-head":
				r.Artifacts[1].Content = marker + "a"
			case "old":
				r.Nodes["verify"].Attempt = 2
			case "quick":
				r.Artifacts[2].Content = `{"state":"passed","run":"run-1","base":"a","head":"stale"}`
			case "untested":
				r.Artifacts[2].Content = `{"state":"passed","run":"run-1","base":"a","head":"b","testedHead":"stale"}`
			case "mixed", "mixed-failure":
				failure := "0"
				if tc == "mixed-failure" {
					failure = "1"
				}
				r.Artifacts[3].Content = `<testsuites><testsuite tests="1" failures="` + failure + `"><testcase name="real"/></testsuite><testsuite tests="1" skipped="1"><testcase name="optional"><skipped/></testcase></testsuite><testsuite tests="0"/></testsuites>`
			case "zero-tests":
				r.Artifacts[3].Content = `<testsuite tests="0"/>`
			case "failed-test":
				r.Artifacts[3].Content = `<testsuite><testcase name="one"/><testcase name="two"><failure/></testcase></testsuite>`
			case "skipped-test":
				r.Artifacts[3].Content = `<testsuite><testcase name="one"><skipped/></testcase></testsuite>`
			case "missing-report":
				r.Artifacts[3].Attempt = 0
			case "missing-diff":
				r.Artifacts = r.Artifacts[:4]
			case "other-run":
				r.ID = "run-2"
			}
			_, err := approvedCodeupCandidate(r, func(a domain.Artifact) ([]byte, error) { return []byte(a.Content), nil })
			if (err == nil) != (tc == "ok" || tc == "mixed") {
				t.Fatalf("unexpected approval result: %v", err)
			}
		})
	}
}
