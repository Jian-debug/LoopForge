package domain

import "testing"

func TestCodeupMergeRequiresDeliveryStages(t *testing.T) {
	wf := WorkflowDefinition{ProjectID: "p", Nodes: []WorkflowNode{{ID: "intake", Type: "script"}, {ID: "quick", Type: "script", ExecutionScope: "repositories", ScriptLanguage: "shell", CodeupQuickCheck: "go test ./..."}, {ID: "verify", Type: "agent"}, {ID: "land", Type: "script", CodeupMergeTarget: "accept/test"}}}
	for _, pair := range [][2]string{{"intake", "quick"}, {"intake", "verify"}, {"verify", "land"}, {"quick", "land"}} {
		wf.Edges = append(wf.Edges, WorkflowEdge{Source: pair[0], Target: pair[1], When: "success"})
	}
	if ValidateWorkflowDAG(wf) == nil {
		t.Fatal("allowed implicit trust")
	}
	wf.Nodes[3].CodeupTrustProtection = true
	if err := ValidateWorkflowDAG(wf); err != nil {
		t.Fatal(err)
	}
	wf.Nodes[1].CodeupQuickCheck = ""
	if ValidateWorkflowDAG(wf) == nil {
		t.Fatal("allowed empty project check")
	}
	wf.Nodes[1].CodeupQuickCheck = "go test ./..."
	wf.Nodes = append(wf.Nodes, WorkflowNode{ID: "parallel", Type: "script"})
	if ValidateWorkflowDAG(wf) == nil {
		t.Fatal("allowed another terminal")
	}
	wf.Nodes = wf.Nodes[:4]
	wf.Edges[0].Condition = &WorkflowCondition{Type: "route"}
	if ValidateWorkflowDAG(wf) == nil {
		t.Fatal("allowed conditional edge")
	}
	wf.Edges[0].Condition = nil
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
