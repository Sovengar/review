package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/review"
	"reviewcli.dev/review/internal/wire"
)

// scopedFake answers a different view per scope kind, so the fallback can be
// exercised without a real repository.
type scopedFake struct {
	*fakeService
	byKind map[string]wire.View
}

func (f *scopedFake) OpenScopeSpec(sp review.Scope) (wire.View, error) {
	if v, ok := f.byKind[sp.Kind]; ok {
		return v, nil
	}
	return f.fakeService.view, nil
}

func TestEmptySessionScopeFallsBackToWorkingTree(t *testing.T) {
	empty := wire.View{Scope: "session", Refs: wire.Refs{From: "sref", To: "sref"}}
	work := wire.View{
		Scope: "workingtree", Refs: wire.Refs{From: "head", To: "wref"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified"}},
	}
	base := &fakeService{
		view:  work,
		tree:  wire.Tree{Ref: "wref", Entries: []wire.TreeEntry{{Path: "a.txt", Kind: "file"}}},
		files: map[string]wire.File{"a.txt": {Path: "a.txt", Ref: "wref", Lines: []wire.FileLine{{N: 1, Text: "one"}}}},
	}
	svc := &scopedFake{fakeService: base, byKind: map[string]wire.View{
		review.ScopeSession:     empty,
		review.ScopeWorkingTree: work,
	}}

	m, err := NewModelScope(svc, "s", review.ScopeOf(review.ScopeSession), "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	if m.State.Scope != review.ScopeWorkingTree {
		t.Fatalf("scope = %q, want workingtree", m.State.Scope)
	}
	if m.State.File.Path != "a.txt" {
		t.Fatalf("file = %q, want a.txt", m.State.File.Path)
	}
	if !strings.Contains(m.State.Message, "session scope empty") {
		t.Fatalf("message = %q", m.State.Message)
	}
	if err := m.beginComment(wire.ScopeLine); err != nil {
		t.Fatalf("beginComment after fallback: %v", err)
	}
}

func TestEmptyWorkingTreeKeepsRequestedScope(t *testing.T) {
	empty := wire.View{Scope: "session", Refs: wire.Refs{From: "sref", To: "sref"}}
	base := &fakeService{view: empty, tree: wire.Tree{Ref: "sref"}}
	svc := &scopedFake{fakeService: base, byKind: map[string]wire.View{
		review.ScopeSession:     empty,
		review.ScopeWorkingTree: empty,
	}}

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
}

func TestDeletedFileCommentAnchorsToFromRef(t *testing.T) {
	view := wire.View{
		Scope: "workingtree", Refs: wire.Refs{From: "headref", To: "wref"},
		Files: []wire.FileDiff{{Path: "gone.txt", Status: "deleted"}},
	}
	svc := &fakeService{
		view:  view,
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
	m.State.Editor = true
	m.State.EditorText = "why remove this?"
	if err := m.beginComment(wire.ScopeLine); err != nil {
		t.Fatal(err)
	}
	m.State.EditorText = "why remove this?"
	if err := m.commitEditor(); err != nil {
		t.Fatal(err)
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
}
