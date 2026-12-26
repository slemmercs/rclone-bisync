package models

import "testing"

func TestModelHelpers_Extra(t *testing.T) {
	if got := Ptr(42); got == nil || *got != 42 {
		t.Fatalf("expected *42, got %v", got)
	}
	var nilRes *IntegrityCheckResult
	if nilRes.Clone() != nil {
		t.Fatal("expected nil Clone for nil IntegrityCheckResult")
	}
	orig := &IntegrityCheckResult{DiffFiles: []string{"a.txt"}}
	cp := orig.Clone()
	cp.DiffFiles[0] = "b.txt"
	if orig.DiffFiles[0] != "a.txt" {
		t.Fatal("expected deep copy of DiffFiles")
	}
	if !TransferStatusSucceeded.IsTerminal() || !TransferStatusFailed.IsTerminal() || !TransferStatusCancelled.IsTerminal() || TransferStatusRunning.IsTerminal() {
		t.Fatal("unexpected IsTerminal results")
	}
	if !TransferOpSync.RequiresDryRun() || !TransferOpMove.RequiresDryRun() || !TransferOpMoveFile.RequiresDryRun() || TransferOpCopy.RequiresDryRun() {
		t.Fatal("unexpected RequiresDryRun results")
	}
}
