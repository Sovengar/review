package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/review"
	"reviewcli.dev/review/internal/wire"
)

type fakeService struct {
	view     wire.View
	tree     wire.Tree
	files    map[string]wire.File
	added    []review.CommentInput
	deleted  []string
	calls    []fileCall
	coverage wire.CoverageReport
}

type fileCall struct {
	ref, path, side string
}

func (f *fakeService) OpenScope(scope string) (wire.View, error) { return f.view, nil }
func (f *fakeService) ListTree(ref string) (wire.Tree, error)    { return f.tree, nil }
func (f *fakeService) OpenFile(ref, path, side string) (wire.File, error) {
	f.calls = append(f.calls, fileCall{ref: ref, path: path, side: side})
	fc := f.files[path]
	if fc.Path == "" {
		fc.Path = path
	}
	fc.Ref = ref
	fc.Side = side
	return fc, nil
}
func (f *fakeService) AddComment(in review.CommentInput) (wire.Comment, error) {
	f.added = append(f.added, in)
	c := wire.Comment{ID: "c", Path: in.Path, Side: in.Side, Scope: in.Scope, StartLine: in.StartLine, EndLine: in.EndLine, Body: in.Body, State: wire.StatePending}
	f.view.Comments = append(f.view.Comments, c)
	return c, nil
}
func (f *fakeService) DeleteComment(id string) error { f.deleted = append(f.deleted, id); return nil }
func (f *fakeService) MarkSent(ids []string) error   { return nil }
func (f *fakeService) Coverage(scope, task string) (wire.CoverageReport, error) {
	rep := f.coverage
	if rep.TaskID == "" {
		rep.TaskID = task
	}
	return rep, nil
}

func fixture(t *testing.T) (*fakeService, *Model) {
	view := wire.View{
		Scope: "turn", Refs: wire.Refs{From: "fromref", To: "toref"},
		Files: []wire.FileDiff{
			{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{Header: "@@ -1 +1 @@", Lines: []wire.DiffLine{{Kind: "add", Text: "new"}}}}},
			{Path: "bin.dat", Status: "modified", Binary: true},
			{Path: "big.txt", Status: "modified", TooLarge: true},
		},
		Comments: []wire.Comment{{ID: "c1", Path: "a.txt", StartLine: 1, EndLine: 1, Body: "queued note", State: wire.StatePending}},
	}
	svc := &fakeService{
		view: view,
		tree: wire.Tree{Ref: "toref", Entries: []wire.TreeEntry{{Path: "a.txt", Kind: "file"}, {Path: "bin.dat", Kind: "binary"}, {Path: "big.txt", Kind: "tooLarge"}}},
		files: map[string]wire.File{
			"a.txt":   {Path: "a.txt", Ref: "toref", Lines: []wire.FileLine{{N: 1, Text: "one"}, {N: 2, Text: "two"}}},
			"bin.dat": {Path: "bin.dat", Ref: "toref", Binary: true},
			"big.txt": {Path: "big.txt", Ref: "toref", TooLarge: true},
		},
	}
	m, err := NewModel(svc, "s", "turn", "handoff.json", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.HiddenQueue = false
	return svc, m
}

func TestRenderIsPureProjectionWithAlwaysVisibleQueue(t *testing.T) {
	_, m := fixture(t)
	out := Render(m.State)
	for _, want := range []string{"TURN", "Explorer", "Comments 1", "queued note"} {
		if !strings.Contains(out, want) {
			t.Fatalf("render missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "fromref") || strings.Contains(out, "toref") {
		t.Fatalf("refs should be hidden until the info line is toggled:\n%s", out)
	}
	m.Update(KeyMsg{Key: "i"})
	out = Render(m.State)
	for _, want := range []string{"fromref", "toref"} {
		if !strings.Contains(out, want) {
			t.Fatalf("info line missing %q:\n%s", want, out)
		}
	}
}

func TestBinaryAndOversizedFilesShowMessageAndCannotComment(t *testing.T) {
	svc, m := fixture(t)
	m.State.FileCursor = 2
	m.Update(KeyMsg{Key: "enter"})
	if !strings.Contains(Render(m.State), "binary file") {
		t.Fatal("binary message missing")
	}
	if err := m.beginComment(wire.ScopeLine); err == nil {
		t.Fatal("binary comment allowed")
	}
	m.Update(KeyMsg{Key: "e"})
	m.State.FileCursor = 1
	m.Update(KeyMsg{Key: "enter"})
	if !strings.Contains(Render(m.State), "1 MiB") {
		t.Fatal("oversize message missing")
	}
	if err := m.beginComment(wire.ScopeLine); err == nil {
		t.Fatal("oversized comment allowed")
	}
	if len(svc.added) != 0 {
		t.Fatal("unexpected comment")
	}
}

func TestCommentEditorUsesReviewService(t *testing.T) {
	svc, m := fixture(t)
	m.State.FileCursor = 0
	m.Update(KeyMsg{Key: "enter"})
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "c"})
	for _, r := range "hello" {
		m.Update(KeyMsg{Key: string(r)})
	}
	m.Update(KeyMsg{Key: "enter"})
	if len(svc.added) != 1 || svc.added[0].Body != "hello" || svc.added[0].SnapshotRef != "toref" {
		t.Fatalf("added=%+v", svc.added)
	}
}

func TestKeepOpenSendKeepsCockpitRunning(t *testing.T) {
	svc, _ := fixture(t)
	m, err := NewModel(svc, "s", "turn", "handoff.json", wire.DeliverySend, WithKeepOpen())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	m.Finish = func(action string, _ review.Scope) error { got = append(got, action); return nil }
	if m.Update(KeyMsg{Key: "s"}) {
		t.Fatal("send closed the cockpit under keep-open")
	}
	if len(got) != 1 || got[0] != wire.ActionSend {
		t.Fatalf("finish calls=%v", got)
	}
	if !strings.Contains(m.State.Message, "stays open") {
		t.Fatalf("message=%q", m.State.Message)
	}
	// The same cockpit can send again: the poller consumed the first handoff.
	if m.Update(KeyMsg{Key: "s"}) {
		t.Fatal("second send closed the cockpit")
	}
	if len(got) != 2 {
		t.Fatalf("finish calls=%v", got)
	}
	// Quitting after a send writes nothing, so the poller reports no cancel.
	if !m.Update(KeyMsg{Key: "q"}) {
		t.Fatal("quit stayed in the cockpit")
	}
	if len(got) != 2 {
		t.Fatalf("quit wrote a handoff: %v", got)
	}
}

func TestKeepOpenCancelStillWritesHandoff(t *testing.T) {
	svc, _ := fixture(t)
	m, err := NewModel(svc, "s", "turn", "handoff.json", wire.DeliverySend, WithKeepOpen())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	m.Finish = func(action string, _ review.Scope) error { got = append(got, action); return nil }
	if !m.Update(KeyMsg{Key: "q"}) {
		t.Fatal("quit stayed in the cockpit")
	}
	if len(got) != 1 || got[0] != wire.ActionCancel {
		t.Fatalf("finish calls=%v", got)
	}
}

func TestSendAndCancelCallFinish(t *testing.T) {
	_, m := fixture(t)
	var got []string
	m.Finish = func(action string, _ review.Scope) error { got = append(got, action); return nil }
	m.Update(KeyMsg{Key: "s"})
	m.Update(KeyMsg{Key: "q"})
	if len(got) != 2 || got[0] != wire.ActionSend || got[1] != wire.ActionCancel {
		t.Fatalf("finish calls=%v", got)
	}
}
