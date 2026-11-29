package tui

import (
	"testing"

	"reviewcli.dev/review/internal/review"
	"reviewcli.dev/review/internal/wire"
)

// liveService answers one view per kind and exposes a settable scope token, so
// the live poll can be driven without a repository.
type liveService struct {
	*fakeService
	byKind        map[string]wire.View
	tokens        map[string]string
	commentsToken string
}

func (f *liveService) OpenScopeSpec(sp review.Scope) (wire.View, error) {
	if v, ok := f.byKind[sp.Kind]; ok {
		return v, nil
	}
	return f.fakeService.OpenScope(sp.Kind)
}

func (f *liveService) ScopeToken(sp review.Scope) string { return f.tokens[sp.Kind] }

func (f *liveService) CommentsToken() string { return f.commentsToken }

func liveTurnView(from, to string) wire.View {
	return wire.View{
		Scope: "turn", Refs: wire.Refs{From: from, To: to},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified"}},
	}
}

func liveFixture(t *testing.T) (*liveService, *Model) {
	t.Helper()
	svc := &liveService{
		fakeService: &fakeService{
			tree:  wire.Tree{Ref: "t2", Entries: []wire.TreeEntry{{Path: "a.txt", Kind: "file"}}},
			files: map[string]wire.File{"a.txt": {Path: "a.txt", Lines: []wire.FileLine{{N: 1, Text: "one"}, {N: 2, Text: "two"}}}},
		},
		byKind: map[string]wire.View{review.ScopeTurn: liveTurnView("t1", "t2")},
		tokens: map[string]string{review.ScopeTurn: "boundary|t2"},
	}
	m, err := NewModelScope(svc, "s", review.ScopeOf(review.ScopeTurn), "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	return svc, m
}

// A new snapshot must reload an open turn scope without a keypress.
func TestFollowReloadsTurnOnNewSnapshot(t *testing.T) {
	svc, m := liveFixture(t)
	if m.Follow() {
		t.Fatal("first poll reloaded before any token was known")
	}
	next := liveTurnView("t2", "t3")
	svc.byKind[review.ScopeTurn] = next
	svc.tokens[review.ScopeTurn] = "boundary|t3"
	if !m.Follow() {
		t.Fatal("token change did not reload")
	}
	if m.State.View.Refs.To != "t3" {
		t.Fatalf("refs = %+v, want to t3", m.State.View.Refs)
	}
	if m.State.Message != "turn updated" {
		t.Fatalf("message = %q", m.State.Message)
	}
	// A poll with the same token must not reload again.
	if m.Follow() {
		t.Fatal("reloaded without a token change")
	}
}

// A turn that is empty at open time falls back to the working tree; the next
// turn must return to turn scope on its own.
func TestFollowReturnsFromWorkingTreeFallback(t *testing.T) {
	svc := &liveService{
		fakeService: &fakeService{
			tree:  wire.Tree{Ref: "wref", Entries: []wire.TreeEntry{{Path: "a.txt", Kind: "file"}}},
			files: map[string]wire.File{"a.txt": {Path: "a.txt", Lines: []wire.FileLine{{N: 1, Text: "one"}}}},
		},
		byKind: map[string]wire.View{
			review.ScopeTurn:        {Scope: "turn", Refs: wire.Refs{From: "t1", To: "t1"}},
			review.ScopeWorkingTree: workView(),
		},
		tokens: map[string]string{review.ScopeTurn: "boundary|t1"},
	}
	m, err := NewModelScope(svc, "s", review.ScopeOf(review.ScopeTurn), "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	if m.State.Scope != review.ScopeWorkingTree {
		t.Fatalf("scope = %q, want workingtree fallback", m.State.Scope)
	}
	if m.Follow() {
		t.Fatal("first poll reloaded")
	}
	svc.byKind[review.ScopeTurn] = liveTurnView("t1", "t2")
	svc.tokens[review.ScopeTurn] = "boundary|t2"
	if !m.Follow() {
		t.Fatal("did not return to turn scope")
	}
	if m.State.Scope != review.ScopeTurn {
		t.Fatalf("scope = %q, want turn", m.State.Scope)
	}
	if m.State.Message != "turn updated" {
		t.Fatalf("message = %q", m.State.Message)
	}
}

// When a live turn becomes empty, the fallback note must survive the poll.
func TestFollowKeepsFallbackNoteWhenTurnEmpties(t *testing.T) {
	svc, m := liveFixture(t)
	svc.byKind[review.ScopeWorkingTree] = workView()
	if m.Follow() {
		t.Fatal("first poll reloaded")
	}
	svc.tokens[review.ScopeTurn] = "boundary|t3"
	svc.byKind[review.ScopeTurn] = wire.View{Scope: "turn", Refs: wire.Refs{From: "t3", To: "t3"}}
	if !m.Follow() {
		t.Fatal("no reload on token change")
	}
	if m.State.Scope != review.ScopeWorkingTree {
		t.Fatalf("scope = %q, want workingtree", m.State.Scope)
	}
	if want := "turn scope empty · showing working tree"; m.State.Message != want {
		t.Fatalf("message = %q, want %q", m.State.Message, want)
	}
}

// A note written by the agent shows up on the next poll, without a keypress.
func TestFollowReloadsCommentsWhenANoteArrives(t *testing.T) {
	svc, m := liveFixture(t)
	if m.Follow() {
		t.Fatal("first poll reloaded")
	}
	withNote := liveTurnView("t1", "t2")
	withNote.Comments = []wire.Comment{{
		ID: "n1", Path: "a.txt", StartLine: 1, EndLine: 1, Body: "agent note",
		Author: wire.AuthorAgent, State: wire.StatePending,
	}}
	svc.byKind[review.ScopeTurn] = withNote
	svc.commentsToken = "1|n1|pending"
	if !m.Follow() {
		t.Fatal("note did not refresh the cockpit")
	}
	if len(m.State.Comments) != 1 || m.State.Comments[0].Body != "agent note" {
		t.Fatalf("comments = %+v, want the agent note", m.State.Comments)
	}
}

// A live refresh must keep the reviewer where they were: same file, same line.
func TestRefreshScopeKeepsFileAndLine(t *testing.T) {
	svc, m := fixture(t)
	m.State.FileCursor = 0
	m.LoadSelection()
	m.State.LineCursor = 1

	next := svc.view
	next.Refs = wire.Refs{From: "fromref2", To: "toref2"}
	next.Files = []wire.FileDiff{{Path: "a.txt", Status: "modified"}}
	svc.view = next

	m.refreshScope()
	if m.State.Scope != review.ScopeTurn {
		t.Fatalf("scope = %q, want turn", m.State.Scope)
	}
	if m.State.File.Path != "a.txt" {
		t.Fatalf("file = %q, want a.txt", m.State.File.Path)
	}
	if m.State.LineCursor != 1 {
		t.Fatalf("line = %d, want 1", m.State.LineCursor)
	}
}
