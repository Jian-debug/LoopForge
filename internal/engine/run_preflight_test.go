package engine

import (
	"strings"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

func TestSOPPreflightChecksSelectedRunnerBeforeStarting(t *testing.T) {
	store, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	workflow := domain.WorkflowDefinition{
		ID: "runner-preflight", Name: "Runner preflight", ProjectID: "platform", SandboxProfileID: repo.TestNativeSandboxID,
		Nodes: []domain.WorkflowNode{{ID: "gate", Name: "Confirm", Type: "approval"}},
	}
	if err := store.PutWorkflow(workflow); err != nil {
		t.Fatal(err)
	}
	e := New(store, nil)
	runner := domain.Runner{ID: "preflight-runner", Name: "Build machine", Status: domain.RunnerStatusOffline, OS: "linux", RunnerVersion: domain.RunnerVersionGitSSH}
	project, ok := store.Project(workflow.ProjectID)
	if !ok || project.OwnerID == 0 {
		t.Fatal("test project has no owner")
	}
	execution := domain.TelemetryContext{ProjectID: project.ID, ResponsibleUserID: project.OwnerID, ExecutionRunnerID: runner.ID, ExecutionPinned: true}
	repositories := []domain.RepositoryContext{{
		RepositoryID: "preflight-code", Name: "Private code", Provider: domain.RepositoryProviderSSH, CloneURL: "git@git.example.test:repos/code.git",
	}}
	for _, tc := range []struct {
		status         string
		supportsNative bool
		blocker        string
	}{
		{domain.RunnerStatusOffline, false, "当前离线"},
		{domain.RunnerStatusOnline, false, "不支持沙箱"},
		{domain.RunnerStatusOnline, true, ""},
	} {
		runner.Status, runner.NativeSandboxAvailable = tc.status, tc.supportsNative
		if err := store.PutRunner(runner); err != nil {
			t.Fatal(err)
		}
		check, err := e.PreflightSOPRun(t.Context(), workflow.ID, repositories, execution)
		if tc.blocker != "" {
			if err == nil || !strings.Contains(err.Error(), tc.blocker) {
				t.Fatalf("runner status %s, native=%v: got %v, want %q", tc.status, tc.supportsNative, err, tc.blocker)
			}
			continue
		}
		if err != nil || check.Target != "runner" || check.Machine != runner.Name {
			t.Fatalf("ready runner check = %+v, err=%v", check, err)
		}
		if len(check.Warnings) != 1 || !strings.Contains(check.Warnings[0], "SSH 密钥") {
			t.Fatalf("expected an SSH credential warning, got %v", check.Warnings)
		}
	}
	if err := store.SaveGitSSHKey(project.OwnerID, "", "git.example.test", "Fixture key", "key-material-for-test"); err != nil {
		t.Fatal(err)
	}
	check, err := e.PreflightSOPRun(t.Context(), workflow.ID, repositories, execution)
	if err != nil || len(check.Warnings) != 0 {
		t.Fatalf("ready runner with a matching key = %+v, err=%v", check, err)
	}
	if len(store.Runs()) != 0 {
		t.Fatal("preflight created a run")
	}
}

func TestSOPPreflightUnconditionalRepositorySteps(t *testing.T) {
	wf := domain.WorkflowDefinition{
		Nodes: []domain.WorkflowNode{
			{ID: "route", DefaultTarget: "fallback"}, {ID: "optional"}, {ID: "fallback"},
			{ID: "always"}, {ID: "join-all"}, {ID: "join-any", JoinRule: "none_failed_min_one_success"},
		},
		Edges: []domain.WorkflowEdge{
			{Source: "route", Target: "optional", Condition: &domain.WorkflowCondition{Type: "route"}},
			{Source: "route", Target: "fallback"},
			{Source: "route", Target: "always"},
			{Source: "always", Target: "join-all"}, {Source: "optional", Target: "join-all"},
			{Source: "always", Target: "join-any"}, {Source: "optional", Target: "join-any"},
		},
	}
	results := unconditionalSOPSteps(wf)
	for _, id := range []string{"route", "always", "join-any"} {
		if !results[id] {
			t.Errorf("%s is an unconditional step", id)
		}
	}
	for _, id := range []string{"optional", "fallback", "join-all"} {
		if results[id] {
			t.Errorf("%s is a conditional step", id)
		}
	}
}

func TestSOPPreflightAcceptsDirectRunnerLocalOnWindows(t *testing.T) {
	store, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	workflow := domain.WorkflowDefinition{
		ID: "win-local-preflight", Name: "Windows local preflight", ProjectID: "platform", AutoSelectSandbox: true,
		Nodes: []domain.WorkflowNode{{ID: "gate", Name: "Confirm", Type: "approval"}},
	}
	if err := store.PutWorkflow(workflow); err != nil {
		t.Fatal(err)
	}
	project, _ := store.Project(workflow.ProjectID)
	e := New(store, nil)
	runner := domain.Runner{
		ID: "win-preflight", Name: "Win Box", Status: domain.RunnerStatusOnline, OS: "windows",
		OwnerUserID: project.OwnerID, RunnerVersion: domain.RunnerVersionConversationSOPWorkspace,
	}
	if err := store.PutRunner(runner); err != nil {
		t.Fatal(err)
	}
	direct := domain.DirectRunnerSandbox(runner.ID)
	check, err := e.PreflightSOPRun(t.Context(), workflow.ID, nil, domain.TelemetryContext{
		ProjectID: project.ID, ResponsibleUserID: project.OwnerID,
		ExecutionRunnerID: runner.ID, ExecutionPinned: true, DispatchSandbox: &direct,
	})
	if err != nil || check.Target != "runner" || check.Sandbox != "本机直接运行" || check.AutoSandbox {
		t.Fatalf("windows runner-local preflight = %+v, err=%v", check, err)
	}
	if err := store.SetRunnerSharedProjects(runner.ID, project.OwnerID, []string{project.ID}); err != nil {
		t.Fatal(err)
	}
	bound := domain.TelemetryContext{
		ProjectID: project.ID, ResponsibleUserID: project.OwnerID, IssueRunnerID: runner.ID,
		ExecutionRunnerID: runner.ID, ExecutionPinned: true, DispatchSandbox: &direct,
	}
	if _, err := e.PreflightSOPRun(t.Context(), workflow.ID, nil, bound); err != nil {
		t.Fatal(err)
	}
	run, err := e.StartWithRepositories(t.Context(), workflow.ID, "", nil, bound)
	if err != nil || !run.ExecutionContext.WorkflowRunnerPinned || run.ExecutionContext.ExecutionRunnerID != runner.ID {
		t.Fatalf("start on the requirement's Windows local runner: %v, %v", run.ExecutionContext, err)
	}
	project.Members = append(project.Members, domain.ProjectMember{UserID: 42, Role: domain.ProjectRoleMember})
	if err := store.PutProject(project); err != nil {
		t.Fatal(err)
	}
	wsDirect := domain.DirectRunnerSandbox(runner.ID)
	ownerWS, err := e.StartConversationWorkspace("Preflight workspace", domain.TelemetryContext{
		ProjectID: project.ID, ResponsibleUserID: project.OwnerID,
		ExecutionPinned: true, ExecutionMode: domain.ExecutionModeRunner, ExecutionRunnerID: runner.ID,
		DispatchSandbox: &wsDirect,
	}, domain.DirectRunnerSandboxID)
	if err != nil {
		t.Fatal(err)
	}
	borrowCheck, err := e.PreflightSOPRun(t.Context(), workflow.ID, nil, domain.TelemetryContext{
		ProjectID: project.ID, ResponsibleUserID: project.OwnerID, WorkspaceRunID: ownerWS.ID,
	})
	if err != nil || borrowCheck.Sandbox != "本机直接运行" {
		t.Fatalf("owner borrow preflight = %+v, err=%v", borrowCheck, err)
	}
	if _, err := e.PreflightSOPRun(t.Context(), workflow.ID, nil, domain.TelemetryContext{
		ProjectID: project.ID, ResponsibleUserID: 42, WorkspaceRunID: ownerWS.ID,
	}); err == nil || !strings.Contains(err.Error(), "仅限机器所有者本人复用") {
		t.Fatalf("expected member borrow preflight rejection, got %v", err)
	}
	conflictDirect := domain.DirectRunnerSandbox(runner.ID)
	if _, err := e.PreflightSOPRun(t.Context(), workflow.ID, nil, domain.TelemetryContext{
		ProjectID: project.ID, ResponsibleUserID: project.OwnerID, WorkspaceRunID: ownerWS.ID,
		ExecutionPinned: true, ExecutionRunnerID: runner.ID, DispatchSandbox: &conflictDirect,
	}); err == nil || !strings.Contains(err.Error(), "选择执行机器") {
		t.Fatalf("expected conflicting workspace+dispatch preflight rejection, got %v", err)
	}
	runner.OS = "linux"
	if err := store.PutRunner(runner); err != nil {
		t.Fatal(err)
	}
	directLinux := domain.DirectRunnerSandbox(runner.ID)
	if _, err := e.PreflightSOPRun(t.Context(), workflow.ID, nil, domain.TelemetryContext{
		ProjectID: project.ID, ResponsibleUserID: project.OwnerID,
		ExecutionRunnerID: runner.ID, ExecutionPinned: true, DispatchSandbox: &directLinux,
	}); err == nil || !strings.Contains(err.Error(), "不支持沙箱") {
		t.Fatalf("expected non-windows runner-local rejection, got %v", err)
	}
	unpinned := domain.DirectRunnerSandbox(runner.ID)
	if _, err := e.PreflightSOPRun(t.Context(), workflow.ID, nil, domain.TelemetryContext{
		ProjectID: project.ID, ResponsibleUserID: project.OwnerID, DispatchSandbox: &unpinned,
	}); err == nil || !strings.Contains(err.Error(), "选择执行机器") {
		t.Fatalf("expected unpinned runner-local preflight rejection, got %v", err)
	}
	if frozenDirectRunnerSandbox(domain.Run{}) != nil ||
		frozenDirectRunnerSandbox(domain.Run{WorkflowSnapshot: domain.WorkflowDefinition{
			SandboxSnapshot: &domain.RunnerSandboxSpec{Profile: domain.SandboxProfile{ID: "docker", Driver: domain.SandboxDriverDocker}},
		}}) != nil {
		t.Fatal("non-local snapshot unexpectedly treated as runner-local")
	}
}
