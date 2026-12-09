package repo

import (
	"bytes"
	"errors"
	"testing"

	"agentflow/internal/domain"
)

func TestRunAdmissionChecksFrozenIssueAssetsInTransaction(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	machine := domain.Runner{ID: "old", RunnerVersion: "0.12.0"}
	issue := domain.Issue{ID: "late-assets", ProjectID: "platform", Title: "Changed assets"}
	if err := s.PutRunner(machine); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateIssueWithAssets(issue, nil, nil); err != nil {
		t.Fatal(err)
	}
	run := domain.Run{ID: "freeze", Status: "queued", ExecutionContext: domain.TelemetryContext{IssueID: issue.ID, ExecutionRunnerID: machine.ID}}
	if err := s.CheckRunnerIssueAssets(run.ExecutionContext, machine); err != nil {
		t.Fatal(err)
	}
	att := IssueAttachment{ID: "late", Name: "late.md", Kind: IssueAttachmentKindMarkdown, Data: bytes.Repeat([]byte("x"), MaxInlineIssueAssetBytes+1)}
	if _, err := s.AddIssueAttachments(issue.ID, []IssueAttachment{att}, 2, 2<<20); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRun(run); !errors.Is(err, ErrIssueAssetTransferRequired) {
		t.Fatalf("run admission: %v", err)
	}
	if _, ok := s.RunState(run.ID); ok {
		t.Fatal("failed admission persisted a run")
	}
	if assets, err := s.RunIssueAssets(run.ID); err != nil || len(assets) != 0 {
		t.Fatalf("rolled back assets: %d, %v", len(assets), err)
	}
	machine.RunnerVersion = domain.RunnerVersionArtifactTransfer
	if err := s.PutRunner(machine); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if assets, err := s.RunIssueAssets(run.ID); err != nil || len(assets) != 1 || !bytes.Equal(assets[0].Data, att.Data) {
		t.Fatalf("frozen assets: %d, %v", len(assets), err)
	}
}

func TestIssueAttachmentsLifecycleAndLimits(t *testing.T) {
	store, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)

	// Atomic rollback on duplicate attachment ID.
	badIssue := domain.Issue{ID: "issue-att-rollback", ProjectID: "platform", Title: "Rollback"}
	dup := IssueAttachment{ID: "dup-id", Name: "proto.html", Kind: IssueAttachmentKindHTML, MediaType: "text/html; charset=utf-8", Size: 6, Data: []byte("<h1>Hi</h1>")}
	if err := store.CreateIssueWithAssets(badIssue, nil, []IssueAttachment{dup, dup}); err == nil {
		t.Fatal("expected duplicate attachment error")
	}
	if _, ok := store.Issue(badIssue.ID); ok {
		t.Fatal("issue row was not rolled back")
	}
	if items, err := store.IssueAttachments(badIssue.ID); err != nil || len(items) != 0 {
		t.Fatalf("attachments not rolled back: %v %v", items, err)
	}

	// Create issue with image + markdown + html + general file attachments.
	issue := domain.Issue{ID: "issue-att-1", ProjectID: "platform", Title: "Rich Requirement"}
	img := IssueImage{ID: "img-att-1", Name: "mock.png", MediaType: "image/png", Data: []byte("\x89PNG\r\n\x1a\n")}
	md := IssueAttachment{ID: "att-md", Name: "spec.md", Kind: IssueAttachmentKindMarkdown, MediaType: "text/markdown; charset=utf-8", Data: []byte("# Spec\n\nDetails")}
	html := IssueAttachment{ID: "att-html", Name: "proto.html", Kind: IssueAttachmentKindHTML, MediaType: "text/html; charset=utf-8", Data: []byte("<!doctype html><h1>Proto</h1>")}
	if err := store.CreateIssueWithAssets(issue, []IssueImage{img}, []IssueAttachment{md, html}); err != nil {
		t.Fatalf("CreateIssueWithAssets: %v", err)
	}
	imgsWithData, err := store.IssueImagesWithData(issue.ID)
	if err != nil || len(imgsWithData) != 1 || !bytes.Equal(imgsWithData[0].Data, img.Data) {
		t.Fatalf("IssueImagesWithData: %v %+v", err, imgsWithData)
	}
	if emptyAdd, err := store.AddIssueAttachments(issue.ID, nil, 10, 1024); err != nil || len(emptyAdd) != 0 {
		t.Fatalf("AddIssueAttachments(nil): %v %+v", err, emptyAdd)
	}

	meta, err := store.IssueAttachments(issue.ID)
	if err != nil || len(meta) != 2 {
		t.Fatalf("IssueAttachments: %v %v", meta, err)
	}
	if meta[0].ID != "att-md" || meta[0].Kind != IssueAttachmentKindMarkdown || meta[0].Size != int64(len(md.Data)) || len(meta[0].Data) != 0 {
		t.Fatalf("unexpected md metadata: %+v", meta[0])
	}
	if meta[1].ID != "att-html" || meta[1].Kind != IssueAttachmentKindHTML || len(meta[1].Data) != 0 {
		t.Fatalf("unexpected html metadata: %+v", meta[1])
	}

	full, err := store.IssueAttachment(issue.ID, "att-html")
	if err != nil || !bytes.Equal(full.Data, html.Data) {
		t.Fatalf("IssueAttachment: %v %q", err, full.Data)
	}

	// AddIssueAttachments enforces count and total byte limits.
	pdf := IssueAttachment{ID: "att-pdf", Name: "guide.pdf", Kind: IssueAttachmentKindFile, MediaType: "application/pdf", Data: []byte("%PDF-1.4")}
	if _, err := store.AddIssueAttachments(issue.ID, []IssueAttachment{pdf}, 2, 1024); !errors.Is(err, ErrIssueAttachmentCountLimit) {
		t.Fatalf("expected count limit error, got %v", err)
	}
	if _, err := store.AddIssueAttachments(issue.ID, []IssueAttachment{pdf}, 10, 10); !errors.Is(err, ErrIssueAttachmentTotalLimit) {
		t.Fatalf("expected total limit error, got %v", err)
	}
	added, err := store.AddIssueAttachments(issue.ID, []IssueAttachment{pdf}, 10, 1024)
	if err != nil || len(added) != 1 || added[0].ID != "att-pdf" {
		t.Fatalf("AddIssueAttachments: %v %+v", err, added)
	}

	// PutIssueWithCopiedImages also copies attachments to tracker issue.
	copied := issue
	copied.ID = "tapd-issue-att-1"
	if err := store.PutIssueWithCopiedImages(copied, issue.ID); err != nil {
		t.Fatalf("PutIssueWithCopiedImages: %v", err)
	}
	copiedAtts, err := store.IssueAttachments(copied.ID)
	if err != nil || len(copiedAtts) != 3 {
		t.Fatalf("expected 3 copied attachments, got %v %v", copiedAtts, err)
	}

	// Delete one attachment.
	deleted, err := store.DeleteIssueAttachment(issue.ID, "att-pdf")
	if err != nil || !deleted {
		t.Fatalf("DeleteIssueAttachment: %v %v", deleted, err)
	}
	deletedAgain, err := store.DeleteIssueAttachment(issue.ID, "att-pdf")
	if err != nil || deletedAgain {
		t.Fatalf("expected false on second delete, got %v %v", deletedAgain, err)
	}

	// DeleteIssue removes remaining attachments on original issue, while copied issue keeps its own.
	if err := store.DeleteIssue(issue.ID); err != nil {
		t.Fatalf("DeleteIssue: %v", err)
	}
	if left, err := store.IssueAttachments(issue.ID); err != nil || len(left) != 0 {
		t.Fatalf("expected 0 attachments after delete, got %v %v", left, err)
	}
	if still, err := store.IssueAttachmentsWithData(copied.ID); err != nil || len(still) != 3 {
		t.Fatalf("copied issue lost attachments: %v %v", still, err)
	}
}
