package tui

import (
	"testing"

	"reviewcli.dev/review/internal/wire"
)

// notesFake remembers the toggle the way the real service does.
type notesFake struct {
	*fakeService
	on    bool
	saved []bool
}

func (f *notesFake) AgentNotesPref() bool { return f.on }
func (f *notesFake) SaveAgentNotesPref(on bool) error {
	f.on = on
	f.saved = append(f.saved, on)
	return nil
}

func notesFixture(t *testing.T, on bool) (*notesFake, *Model) {
	t.Helper()
	base := &fakeService{
		view: wire.View{
			Scope: "turn", Refs: wire.Refs{From: "a", To: "b"},
			Files: []wire.FileDiff{{Path: "a.txt", Status: "modified"}},
			Comments: []wire.Comment{
				{ID: "n1", Path: "a.txt", StartLine: 1, EndLine: 1, Body: "agent note", Author: wire.AuthorAgent, State: wire.StatePending},
				{ID: "u1", Path: "a.txt", StartLine: 1, EndLine: 1, Body: "user note", Author: wire.AuthorUser, State: wire.StatePending},
			},
		},
		tree:  wire.Tree{Ref: "b", Entries: []wire.TreeEntry{{Path: "a.txt", Kind: "file"}}},
		files: map[string]wire.File{"a.txt": {Path: "a.txt", Lines: []wire.FileLine{{N: 1, Text: "one"}}}},
	}
	svc := &notesFake{fakeService: base, on: on}
	m, err := NewModel(svc, "s", "turn", "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	return svc, m
}

// A stored notes preference must win over the hidden default after a reopen.
func TestNotesToggleIsRestoredOnOpen(t *testing.T) {
	_, m := notesFixture(t, true)
	if !m.State.AgentNotes {
		t.Fatal("stored notes pref was ignored on open")
	}
}

// Toggling saves, so the next open shows the same state.
func TestNotesToggleIsPersisted(t *testing.T) {
	svc, m := notesFixture(t, false)
	if m.State.AgentNotes {
		t.Fatal("notes visible by default")
	}
	m.Update(KeyMsg{Key: "a"})
	if !svc.on {
		t.Fatal("toggle was not persisted")
	}
	m.Update(KeyMsg{Key: "a"})
	if svc.on {
		t.Fatal("toggle off was not persisted")
	}
	if len(svc.saved) != 2 {
		t.Fatalf("saved = %v, want two writes", svc.saved)
	}
}
