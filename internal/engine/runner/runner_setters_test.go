package runner

import (
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/security"
)

func TestSyncRunner_SettersAndIsNilInterface(t *testing.T) {
	r := &SyncRunner{}
	tm := security.NewTicketManager(time.Minute)
	r.SetTicketManager(tm)
	if r.Tickets != tm {
		t.Fatal("expected ticket manager attached")
	}
	r.SetIntegrityVerifier(nil)
	if r.Integrity != nil {
		t.Fatal("expected nil integrity verifier")
	}
	var typedNil *security.TicketManager
	if !isNilInterface(nil) {
		t.Fatal("expected true for untyped nil")
	}
	if !isNilInterface(typedNil) {
		t.Fatal("expected true for typed nil pointer")
	}
	if isNilInterface(tm) {
		t.Fatal("expected false for non-nil pointer")
	}
	if isNilInterface("hello") {
		t.Fatal("expected false for non-nil string")
	}
}
