package review

import (
	"os"
	"path/filepath"
	"testing"
)

// ScopeToken is what the cockpit polls: it must change exactly when the agent
// writes a snapshot or starts a new turn, and it must never create one.
func TestScopeTokenFollowsSnapshotsAndBoundaries(t *testing.T) {
	dir := newRepo(t)
	// The store writes .review/ on the first token poll; a real repository
	// gitignores it, so the snapshot must not see it as a change.
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".review/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", ".gitignore")
	git(t, dir, "commit", "-q", "-m", "ignore review state")
	svc := service(t, dir)
	if got := svc.ScopeToken(ScopeOf(ScopeTurn)); got != "" {
		t.Fatalf("turn token with no snapshot = %q, want empty", got)
	}

	if _, err := svc.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	first := svc.ScopeToken(ScopeOf(ScopeTurn))
	if first == "" {
		t.Fatal("turn token empty after a snapshot")
	}
	if got := svc.ScopeToken(ScopeOf(ScopeWorkingTree)); got != "" {
		t.Fatalf("workingtree token = %q, want empty", got)
	}

	// An unchanged turn keeps the same token: no reload, no churn.
	if _, err := svc.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	if got := svc.ScopeToken(ScopeOf(ScopeTurn)); got != first {
		t.Fatalf("token changed on an unchanged turn: %q -> %q", first, got)
	}

	// A recorded boundary is part of the token even before a new snapshot.
	turns, err := svc.Snapshots.TurnSnapshots()
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.SaveTurnStart("s", turns[0].Ref); err != nil {
		t.Fatal(err)
	}
	if got := svc.ScopeToken(ScopeOf(ScopeTurn)); got == first {
		t.Fatalf("token ignored the turn boundary: %q", got)
	}

	// A new snapshot moves the session token too.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	third := svc.ScopeToken(ScopeOf(ScopeSession))
	if third == "" || third == first {
		t.Fatalf("session token = %q", third)
	}
}
