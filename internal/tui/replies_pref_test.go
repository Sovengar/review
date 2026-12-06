package tui

import (
	"testing"

	"reviewcli.dev/review/internal/wire"
)

// repliesFake remembers the toggle the way the real service does.
type repliesFake struct {
	*fakeService
	on    bool
	saved []bool
}

func (f *repliesFake) AgentRepliesPref() bool { return f.on }
func (f *repliesFake) SaveAgentRepliesPref(on bool) error {
	f.on = on
	f.saved = append(f.saved, on)
	return nil
}

// repliesFixture has one user thread with an agent reply inside it.
func repliesFixture(t *testing.T, on bool) (*repliesFake, *Model) {
	t.Helper()
	base := &fakeService{
		view: wire.View{
			Scope: "turn", Refs: wire.Refs{From: "a", To: "b"},
			Files: []wire.FileDiff{{Path: "a.txt", Status: "modified"}},
			Comments: []wire.Comment{
				{ID: "u", Path: "a.txt", StartLine: 1, EndLine: 1, Body: "user root", Author: wire.AuthorUser, State: wire.StatePending},
				{ID: "a", Path: "a.txt", StartLine: 1, EndLine: 1, Body: "agent reply", Author: wire.AuthorAgent, ParentID: "u", State: wire.StatePending},
			},
		},
		tree:  wire.Tree{Ref: "b", Entries: []wire.TreeEntry{{Path: "a.txt", Kind: "file"}}},
		files: map[string]wire.File{"a.txt": {Path: "a.txt", Lines: []wire.FileLine{{N: 1, Text: "one"}}}},
	}
	svc := &repliesFake{fakeService: base, on: on}
	m, err := NewModel(svc, "s", "turn", "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	return svc, m
}

// A stored reply preference must win over the hidden default after a reopen.
func TestRepliesToggleIsRestoredOnOpen(t *testing.T) {
	_, m := repliesFixture(t, true)
	if !m.State.AgentReplies {
		t.Fatal("stored replies pref was ignored on open")
	}
}

// Toggling saves, so the next open shows the same state.
func TestRepliesToggleIsPersisted(t *testing.T) {
	svc, m := repliesFixture(t, false)
	if m.State.AgentReplies {
		t.Fatal("agent replies visible by default")
	}
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "r"})
	if !svc.on {
		t.Fatal("toggle was not persisted")
	}
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "r"})
	if svc.on {
		t.Fatal("toggle off was not persisted")
	}
	if len(svc.saved) != 2 {
		t.Fatalf("saved = %v, want two writes", svc.saved)
	}
}
