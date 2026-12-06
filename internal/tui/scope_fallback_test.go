package tui

import (
	"testing"

	"reviewcli.dev/review/internal/review"
	"reviewcli.dev/review/internal/wire"
)

// scopedFake answers one view per scope kind and records the kinds it was
// asked for, so the fallback can be checked without a real repository.
type scopedFake struct {
	*fakeService
	byKind map[string]wire.View
	asked  []string
	tokens map[string]string
}

func (f *scopedFake) OpenScopeSpec(sp review.Scope) (wire.View, error) {
	f.asked = append(f.asked, sp.Kind)
	v, ok := f.byKind[sp.Kind]
	if !ok {
		return wire.View{}, errUnknownScope(sp.Kind)
	}
	return v, nil
}

func (f *scopedFake) ScopeToken(sp review.Scope) string { return f.tokens[sp.Kind] }

func (f *scopedFake) askedFor(kind string) bool {
	for _, k := range f.asked {
		if k == kind {
			return true
		}
	}
	return false
}

type unknownScope string

func (u unknownScope) Error() string { return "unknown scope " + string(u) }

func errUnknownScope(kind string) error { return unknownScope(kind) }

func emptyView(kind string) wire.View {
	return wire.View{Scope: kind, Refs: wire.Refs{From: kind + "-from", To: kind + "-to"}}
}

func workView() wire.View {
	return wire.View{
		Scope: "workingtree", Refs: wire.Refs{From: "head", To: "wref"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified"}},
	}
}

func fallbackService() *scopedFake {
	return &scopedFake{
		fakeService: &fakeService{
			tree:  wire.Tree{Ref: "wref", Entries: []wire.TreeEntry{{Path: "a.txt", Kind: "file"}}},
			files: map[string]wire.File{"a.txt": {Path: "a.txt", Ref: "wref", Lines: []wire.FileLine{{N: 1, Text: "one"}}}},
		},
		byKind: map[string]wire.View{
			review.ScopeTurn:        emptyView("turn"),
			review.ScopeSession:     emptyView("session"),
			review.ScopeWorkingTree: workView(),
			review.ScopeCommit:      emptyView("commit"),
		},
	}
}

// An empty turn or session scope has no files, so the cockpit cannot take a
// comment at all. Both kinds must land on the working tree instead.
func TestEmptySnapshotScopeFallsBackToWorkingTree(t *testing.T) {
	for _, kind := range []string{review.ScopeTurn, review.ScopeSession} {
		t.Run(kind, func(t *testing.T) {
			svc := fallbackService()
			m, err := NewModelScope(svc, "s", review.ScopeOf(kind), "handoff.json", wire.DeliverySend)
			if err != nil {
				t.Fatal(err)
			}
			if m.State.Scope != review.ScopeWorkingTree {
				t.Fatalf("scope = %q, want workingtree", m.State.Scope)
			}
			if m.State.File.Path != "a.txt" {
				t.Fatalf("file = %q, want a.txt", m.State.File.Path)
			}
			if want := kind + " scope empty · showing working tree"; m.State.Message != want {
				t.Fatalf("message = %q, want %q", m.State.Message, want)
			}
			if !svc.askedFor(review.ScopeWorkingTree) {
				t.Fatalf("workingtree scope never opened: %v", svc.asked)
			}
			// A comment taken after the fallback anchors to the fallback ref.
			if err := m.beginComment(wire.ScopeLine); err != nil {
				t.Fatalf("beginComment: %v", err)
			}
			m.State.EditorText = "fallback comment"
			if err := m.commitEditor(); err != nil {
				t.Fatalf("commitEditor: %v", err)
			}
			if len(svc.added) != 1 {
				t.Fatalf("added = %d, want 1", len(svc.added))
			}
			if got := svc.added[0].SnapshotRef; got != "wref" {
				t.Fatalf("snapshot ref = %q, want wref", got)
			}
		})
	}
}

// The handoff must describe the scope the cockpit is on, not the one it was
// asked for: Pi builds the bundle from whatever finish receives.
func TestSendReportsActiveScope(t *testing.T) {
	svc := fallbackService()
	m, err := NewModelScope(svc, "s", review.ScopeOf(review.ScopeSession), "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	var gotAction string
	var gotScope review.Scope
	m.Finish = func(action string, sp review.Scope) error {
		gotAction, gotScope = action, sp
		return nil
	}
	m.Update(KeyMsg{Key: "s"})
	if gotAction != wire.ActionSend {
		t.Fatalf("action = %q, want send", gotAction)
	}
	if gotScope.Kind != review.ScopeWorkingTree {
		t.Fatalf("scope = %q, want workingtree", gotScope.Kind)
	}
}

// Cancelling after a fallback must report the same active scope.
func TestCancelReportsActiveScope(t *testing.T) {
	svc := fallbackService()
	m, err := NewModelScope(svc, "s", review.ScopeOf(review.ScopeTurn), "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	var gotScope review.Scope
	m.Finish = func(action string, sp review.Scope) error {
		gotScope = sp
		return nil
	}
	m.Update(KeyMsg{Key: "q"})
	if gotScope.Kind != review.ScopeWorkingTree {
		t.Fatalf("scope = %q, want workingtree", gotScope.Kind)
	}
}

// A commit scope is not a session scope: it keeps its own refs and never
// borrows the working tree.
func TestEmptyCommitScopeKeepsRequestedScope(t *testing.T) {
	svc := fallbackService()
	m, err := NewModelScope(svc, "s", review.ScopeOf(review.ScopeCommit), "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	if m.State.Scope != review.ScopeCommit {
		t.Fatalf("scope = %q, want commit", m.State.Scope)
	}
	if svc.askedFor(review.ScopeWorkingTree) {
		t.Fatalf("commit scope opened the working tree: %v", svc.asked)
	}
	if m.State.Message != "" {
		t.Fatalf("message = %q, want empty", m.State.Message)
	}
}

// When the working tree is empty too, the requested scope stays and nothing
// is announced: there is simply nothing to review.
func TestEmptyScopeWithoutWorkingTreeChangesKeepsRequestedScope(t *testing.T) {
	svc := fallbackService()
	svc.byKind[review.ScopeWorkingTree] = emptyView("workingtree")
	m, err := NewModelScope(svc, "s", review.ScopeOf(review.ScopeSession), "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	if m.State.Scope != review.ScopeSession {
		t.Fatalf("scope = %q, want session", m.State.Scope)
	}
	if m.State.Message != "" {
		t.Fatalf("message = %q, want empty", m.State.Message)
	}
	if !svc.askedFor(review.ScopeWorkingTree) {
		t.Fatalf("workingtree scope never tried: %v", svc.asked)
	}
}

func deletedFileModel(t *testing.T) (*fakeService, *Model) {
	t.Helper()
	svc := &fakeService{
		view: wire.View{
			Scope: "workingtree", Refs: wire.Refs{From: "headref", To: "wref"},
			Files: []wire.FileDiff{{Path: "gone.txt", Status: "deleted"}},
		},
		tree:  wire.Tree{Ref: "wref"},
		files: map[string]wire.File{"gone.txt": {Path: "gone.txt", Lines: []wire.FileLine{{N: 1, Text: "bye"}}}},
	}
	m, err := NewModel(svc, "s", "workingtree", "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	if m.State.File.Side != wire.SideOld {
		t.Fatalf("side = %q, want old", m.State.File.Side)
	}
	return svc, m
}

// A deleted file only exists on the old side, so its comment anchors to the
// from ref; the to ref would reject the path as missing.
func TestDeletedFileCommentAnchorsToFromRef(t *testing.T) {
	svc, m := deletedFileModel(t)
	if err := m.beginComment(wire.ScopeLine); err != nil {
		t.Fatalf("beginComment: %v", err)
	}
	m.State.EditorText = "why remove this?"
	if err := m.commitEditor(); err != nil {
		t.Fatalf("commitEditor: %v", err)
	}
	if len(svc.added) != 1 {
		t.Fatalf("added = %d, want 1", len(svc.added))
	}
	got := svc.added[0]
	if got.SnapshotRef != "headref" {
		t.Fatalf("snapshot ref = %q, want headref", got.SnapshotRef)
	}
	if got.Side != wire.SideOld {
		t.Fatalf("side = %q, want old", got.Side)
	}
	if got.Scope != wire.ScopeLine || got.StartLine != 1 || got.EndLine != 1 {
		t.Fatalf("anchor = %s %d-%d, want line 1-1", got.Scope, got.StartLine, got.EndLine)
	}
	if got.Body != "why remove this?" {
		t.Fatalf("body = %q", got.Body)
	}
}

// The file scope follows the same rule as the line scope.
func TestDeletedFileScopeCommentAnchorsToFromRef(t *testing.T) {
	svc, m := deletedFileModel(t)
	if err := m.beginComment(wire.ScopeFile); err != nil {
		t.Fatalf("beginComment: %v", err)
	}
	m.State.EditorText = "whole file"
	if err := m.commitEditor(); err != nil {
		t.Fatalf("commitEditor: %v", err)
	}
	if len(svc.added) != 1 {
		t.Fatalf("added = %d, want 1", len(svc.added))
	}
	got := svc.added[0]
	if got.SnapshotRef != "headref" {
		t.Fatalf("snapshot ref = %q, want headref", got.SnapshotRef)
	}
	if got.Scope != wire.ScopeFile {
		t.Fatalf("scope = %q, want file", got.Scope)
	}
}
