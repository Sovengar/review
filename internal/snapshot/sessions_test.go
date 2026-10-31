package snapshot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSessionDiscoveryAndMostRecent(t *testing.T) {
	dir := newRepo(t)
	alpha, err := New(repo(t, dir), "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := alpha.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	beta, err := New(repo(t, dir), "beta")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := beta.CaptureWorkspace(); err != nil {
		t.Fatal(err)
	}
	sessions, err := SessionsWithSnapshots(repo(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[0] != "alpha" || sessions[1] != "beta" {
		t.Fatalf("sessions=%v", sessions)
	}
	if got := MostRecentSession(repo(t, dir), sessions); got != "beta" {
		t.Fatalf("tie should pick beta, got %q", got)
	}
	// A higher turn label makes alpha the most recent.
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644)
	if _, err := alpha.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	if got := MostRecentSession(repo(t, dir), sessions); got != "alpha" {
		t.Fatalf("higher label should win, got %q", got)
	}
	// Empty and missing sessions are ignored rather than panicking.
	if got := MostRecentSession(repo(t, dir), nil); got != "" {
		t.Fatalf("no sessions should return empty, got %q", got)
	}
}

func TestSnapshotListingResolveAndInvalidInputs(t *testing.T) {
	dir := newRepo(t)
	r := repo(t, dir)
	m, err := New(r, "list")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CaptureWorkspace(); err != nil {
		t.Fatal(err)
	}
	turns, err := m.TurnSnapshots()
	if err != nil || len(turns) != 1 || turns[0].Kind != KindTurn {
		t.Fatalf("turns=%+v err=%v", turns, err)
	}
	workspaces, err := m.WorkspaceSnapshots()
	if err != nil || len(workspaces) != 1 || workspaces[0].Kind != KindWorkspace {
		t.Fatalf("workspaces=%+v err=%v", workspaces, err)
	}
	if _, _, err := ParseLabel("x000001"); err == nil {
		t.Fatal("invalid label accepted")
	}
	if _, _, err := ParseLabel("t1"); err == nil {
		t.Fatal("short label accepted")
	}
	if _, err := m.ResolveScope("bogus"); err == nil {
		t.Fatal("invalid scope accepted")
	}
	m.Session = "bad/session"
	if _, err := m.TurnSnapshots(); err == nil {
		t.Fatal("invalid session should fail turn listing")
	}
	empty, _ := New(r, "empty")
	if _, err := empty.ResolveScope(ScopeTurn); err == nil {
		t.Fatal("turn scope without snapshots should fail")
	}
	if _, err := empty.ResolveScope(ScopeSession); err == nil {
		t.Fatal("session scope without snapshots should fail")
	}
}
