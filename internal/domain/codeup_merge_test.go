package domain

import "testing"

func TestCodeupMergeRequiresDeliveryStages(t *testing.T) {
	wf := WorkflowDefinition{ProjectID: "p", Nodes: []WorkflowNode{{ID: "intake", Type: "script"}, {ID: "quick", Type: "script"}, {ID: "verify", Type: "agent"}, {ID: "land", Type: "script", CodeupMergeTarget: "accept/test"}}}
	for _, pair := range [][2]string{{"intake", "quick"}, {"intake", "verify"}, {"verify", "land"}, {"quick", "land"}} {
		wf.Edges = append(wf.Edges, WorkflowEdge{Source: pair[0], Target: pair[1], When: "success"})
	}
	if err := ValidateWorkflowDAG(wf); err != nil {
		t.Fatal(err)
	}
	wf.Nodes[3].RunOnWorkspaceRebuild = true
	if ValidateWorkflowDAG(wf) == nil {
		t.Fatal("allowed preparation")
	}
	wf.Nodes[3].RunOnWorkspaceRebuild = false
	wf.Edges = wf.Edges[:3]
	if ValidateWorkflowDAG(wf) == nil {
		t.Fatal("allowed missing quick dependency")
	}
	wf.Nodes[3].CodeupMergeTarget = ""
	if err := ValidateWorkflowDAG(wf); err != nil {
		t.Fatal(err)
	}
}
