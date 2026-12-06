package tui

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/review"
	"reviewcli.dev/review/internal/wire"
)

type errService struct {
	*fakeService
	scopeErr error
	treeErr  error
	fileErr  error
}

func (e *errService) OpenScope(scope string) (wire.View, error) {
	if e.scopeErr != nil {
		return wire.View{}, e.scopeErr
	}
	return e.fakeService.OpenScope(scope)
}
func (e *errService) ListTree(ref string) (wire.Tree, error) {
	if e.treeErr != nil {
		return wire.Tree{}, e.treeErr
	}
	return e.fakeService.ListTree(ref)
}
func (e *errService) OpenFile(ref, path, side string) (wire.File, error) {
	if e.fileErr != nil {
		return wire.File{}, e.fileErr
	}
	return e.fakeService.OpenFile(ref, path, side)
}

func TestUpdateNavigationEditorAndQueueDelete(t *testing.T) {
	svc, m := fixture(t)
	m.Update(KeyMsg{Key: "enter"})
	if m.State.Focus != PaneContent || !m.State.HiddenFiles {
		t.Fatalf("enter should collapse explorer and focus diff: focus=%v hidden=%v", m.State.Focus, m.State.HiddenFiles)
	}
	m.Update(KeyMsg{Key: "j"})
	m.Update(KeyMsg{Key: "down"})
	m.Update(KeyMsg{Key: "k"})
	m.Update(KeyMsg{Key: "up"})
	m.State.HiddenQueue = true
	m.Update(KeyMsg{Key: "C"})
	if m.State.Focus != PaneQueue {
		t.Fatalf("focus=%v", m.State.Focus)
	}
	m.Update(KeyMsg{Key: "j"})
	m.Update(KeyMsg{Key: "k"})
	m.Update(KeyMsg{Key: "x"})
	if len(svc.deleted) != 1 || svc.deleted[0] != "c1" {
		t.Fatalf("deleted=%v", svc.deleted)
	}
	m.Update(KeyMsg{Key: "C"})
	if m.State.Focus != PaneContent {
		t.Fatalf("focus=%v", m.State.Focus)
	}
	m.Update(KeyMsg{Key: "j"})
	m.Update(KeyMsg{Key: "k"})
	m.Update(KeyMsg{Key: "k"})

	m.State.FileCursor = 0
	m.Update(KeyMsg{Key: "enter"})
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "a"})
	m.Update(KeyMsg{Key: "b"})
	m.Update(KeyMsg{Key: "backspace"})
	m.Update(KeyMsg{Key: "esc"})
	if m.State.Editor || m.State.EditorText != "" {
		t.Fatalf("editor=%v text=%q", m.State.Editor, m.State.EditorText)
	}
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "o"})
	m.Update(KeyMsg{Key: "k"})
	m.Update(KeyMsg{Key: "enter"})
	if len(svc.added) != 1 || svc.added[0].Body != "ok" {
		t.Fatalf("added=%+v", svc.added)
	}
}

func TestNoFilesAndErrorBranches(t *testing.T) {
	svc := &fakeService{
		view:  wire.View{Refs: wire.Refs{From: "a", To: "b"}},
		tree:  wire.Tree{Ref: "b"},
		files: map[string]wire.File{},
	}
	m, err := NewModel(svc, "s", "turn", "h", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	if m.selectedPath() != "" {
		t.Fatal("selected a path without entries")
	}
	m.move(1)
	m.move(-1)
	if err := m.beginComment(wire.ScopeLine); err == nil {
		t.Fatal("comment with no file should fail")
	}
	m.State.HiddenQueue = false
	out := Render(m.State)
	if !strings.Contains(out, "(no changes)") || !strings.Contains(out, "select a file") || !strings.Contains(out, "(no comments)") {
		t.Fatalf("empty render:\n%s", out)
	}

	base, _ := fixture(t)
	es := &errService{fakeService: base, scopeErr: errors.New("scope failed")}
	if _, err := NewModel(es, "s", "turn", "h", wire.DeliverySend); err == nil {
		t.Fatal("NewModel should surface OpenScope errors")
	}
	if err := Run(es, "s", review.ScopeOf("turn"), "h", wire.DeliverySend, nil); err == nil {
		t.Fatal("Run should surface NewModel errors")
	}
	es.scopeErr = nil
	es.treeErr = errors.New("tree failed")
	if _, err := NewModel(es, "s", "turn", "h", wire.DeliverySend); err == nil {
		t.Fatal("NewModel should surface ListTree errors")
	}
	es.treeErr = nil
	es.fileErr = errors.New("file failed")
	m2, err := NewModel(es, "s", "turn", "h", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	if err := m2.openPath("a.txt"); err == nil {
		t.Fatal("openPath should return the service error")
	}
}

func TestLineModeAndRunFallback(t *testing.T) {
	_, m := fixture(t)
	var out bytes.Buffer
	if err := runLineMode(m, strings.NewReader("q\n"), &out); err != nil {
		t.Fatal(err)
	}
	_, sendModel := fixture(t)
	var sendOut bytes.Buffer
	if err := runLineMode(sendModel, strings.NewReader("s\n"), &sendOut); err != nil {
		t.Fatal(err)
	}

	oldIn, oldOut, oldErr := os.Stdin, os.Stdout, os.Stderr
	in, _ := os.CreateTemp(t.TempDir(), "stdin")
	defer in.Close()
	stdout, _ := os.CreateTemp(t.TempDir(), "stdout")
	defer stdout.Close()
	stderr, _ := os.CreateTemp(t.TempDir(), "stderr")
	defer stderr.Close()
	os.Stdin, os.Stdout, os.Stderr = in, stdout, stderr
	svc, _ := fixture(t)
	called := false
	err := Run(svc, "s", review.ScopeOf("turn"), "h", wire.DeliverySend, func(action string, _ review.Scope) error {
		called = true
		return nil
	})
	os.Stdin, os.Stdout, os.Stderr = oldIn, oldOut, oldErr
	if err != nil {
		t.Fatalf("Run EOF should cancel cleanly: %v", err)
	}
	if called {
		t.Fatal("EOF should not finish an action")
	}
	data, _ := os.ReadFile(stderr.Name())
	if !strings.Contains(string(data), "input closed") {
		t.Fatalf("stderr diagnostic=%q", string(data))
	}
}

func TestReloadCommentsErrorAndEmptyComment(t *testing.T) {
	base, m := fixture(t)
	es := &errService{fakeService: base}
	m.Service = es
	es.scopeErr = errors.New("reload failed")
	m.reloadComments()
	if m.State.Message != "reload failed" {
		t.Fatalf("message=%q", m.State.Message)
	}
	es.scopeErr = nil
	if _, err := base.AddComment(review.CommentInput{Path: "a.txt", SnapshotRef: "b", StartLine: 1, EndLine: 1, Body: "x"}); err != nil {
		t.Fatal(err)
	}
}
