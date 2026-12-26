package profiles

import "testing"

func TestService_NilSchedulerHelpers(t *testing.T) {
	var nilSvc *Service
	if nilSvc.IsAnySyncing() || nilSvc.IsProfileSyncing("p1") || nilSvc.IsQueuePaused() || nilSvc.ClearQueue() != 0 {
		t.Fatal("expected zero/false results on nil Service")
	}
	snap := nilSvc.GetQueueSnapshot()
	if snap.QueuedCount != 0 {
		t.Fatalf("expected empty queue snapshot, got %+v", snap)
	}
	nilSvc.PauseQueue()
	nilSvc.ResumeQueue()
	if err := nilSvc.CancelJob("p1"); err == nil {
		t.Fatal("expected error from CancelJob on nil Service")
	}
	if err := nilSvc.CancelQueuedJob("p1"); err == nil {
		t.Fatal("expected error from CancelQueuedJob on nil Service")
	}
}
