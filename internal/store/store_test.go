package store

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestCommentCRUDAndEmptyBodyRejected(t *testing.T) {
	s := Open(t.TempDir())
	c := wire.Comment{Session: "s", Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: "HEAD", Body: "hi"}
	saved, err := s.SaveComment(c)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" || saved.State != wire.StatePending || saved.CreatedAt == "" {
		t.Fatalf("not filled: %+v", saved)
	}
	got, err := s.GetComment(saved.ID)
	if err != nil || got.Body != "hi" {
		t.Fatalf("get=%+v err=%v", got, err)
	}
	list, err := s.ListComments("s")
	if err != nil || len(list) != 1 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if _, err := s.SaveComment(wire.Comment{Session: "s", Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: "HEAD"}); err == nil {
		t.Fatal("empty body accepted")
	}
	if err := s.DeleteComment(saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetComment(saved.ID); err == nil {
		t.Fatal("deleted comment still readable")
	}
}

func TestAgentRepliesPrefRoundTrip(t *testing.T) {
	s := Open(t.TempDir())
	if s.AgentReplies("s") {
		t.Fatal("replies pref should start hidden")
	}
	if err := s.SaveAgentReplies("s", true); err != nil {
		t.Fatal(err)
	}
	if !s.AgentReplies("s") {
		t.Fatal("replies pref not stored")
	}
	if err := s.SaveSession("s"); err != nil {
		t.Fatal(err)
	}
	if !s.AgentReplies("s") {
		t.Fatal("SaveSession cleared the replies pref")
	}
}

// A session saved while the toggle was still called notes keeps its state.
func TestLegacyNotesKeyStillAnswersTheRepliesPref(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	path := filepath.Join(dir, ".review", "sessions", "s", "session.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := []byte("{\n  \"session\": \"s\",\n  \"agentNotes\": true\n}\n")
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	if !s.AgentReplies("s") {
		t.Fatal("legacy notes key was ignored")
	}
	if err := s.SaveAgentReplies("s", false); err != nil {
		t.Fatal(err)
	}
	if s.AgentReplies("s") {
		t.Fatal("toggle off did not win over the legacy key")
	}
}

func TestSessionTurnEndKeepsBoundary(t *testing.T) {
	s := Open(t.TempDir())
	if err := s.SaveTurnStart("s", "refs/review/s/t000003"); err != nil {
		t.Fatal(err)
	}
	ref, open := s.TurnState("s")
	if ref != "refs/review/s/t000003" || !open {
		t.Fatalf("state = %q %v, want t000003 open", ref, open)
	}
	if err := s.SaveTurnEnd("s"); err != nil {
		t.Fatal(err)
	}
	ref, open = s.TurnState("s")
	if ref != "refs/review/s/t000003" || open {
		t.Fatalf("state after end = %q %v, want t000003 closed", ref, open)
	}
}

func TestSessionTurnStartSurvivesSessionRefresh(t *testing.T) {
	s := Open(t.TempDir())
	if got := s.TurnStart("s"); got != "" {
		t.Fatalf("turn start = %q, want empty", got)
	}
	if err := s.SaveTurnStart("s", "refs/review/s/t000001"); err != nil {
		t.Fatal(err)
	}
	if got := s.TurnStart("s"); got != "refs/review/s/t000001" {
		t.Fatalf("turn start = %q", got)
	}
	if err := s.SaveSession("s"); err != nil {
		t.Fatal(err)
	}
	if got := s.TurnStart("s"); got != "refs/review/s/t000001" {
		t.Fatalf("turn start after refresh = %q", got)
	}
}

func TestConcurrentSavesAreNotCorrupt(t *testing.T) {
	s := Open(t.TempDir())
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.SaveComment(wire.Comment{Session: "s", Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: "HEAD", Body: "b"})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	list, err := s.ListComments("s")
	if err != nil || len(list) != 20 {
		t.Fatalf("len=%d err=%v", len(list), err)
	}
	entries, _ := os.ReadDir(filepath.Join(s.Dir, "comments"))
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".json" {
			t.Fatalf("leftover temp file %s", e.Name())
		}
	}
}
