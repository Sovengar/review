package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/review"
	"reviewcli.dev/review/internal/wire"
)

type svcAdapter struct{}

func (svcAdapter) OpenScope(string) (wire.View, error) {
	return wire.View{Refs: wire.Refs{From: "a", To: "b"}}, nil
}
func (svcAdapter) ListTree(string) (wire.Tree, error) {
	return wire.Tree{Entries: []wire.TreeEntry{{Path: "f.go", Kind: "file"}}}, nil
}
func (svcAdapter) OpenFile(ref, path, side string) (wire.File, error) {
	return wire.File{Path: path, Lines: []wire.FileLine{{N: 1, Text: "x"}}}, nil
}
func (svcAdapter) AddComment(in review.CommentInput) (wire.Comment, error) {
	return wire.Comment{}, nil
}
func (svcAdapter) DeleteComment(string) error { return nil }
func (svcAdapter) MarkSent([]string) error    { return nil }
func (svcAdapter) Coverage(string, string) (wire.CoverageReport, error) {
	return wire.CoverageReport{}, nil
}

func TestModelKeysRenderedFrames(t *testing.T) {
	m, err := NewModel(svcAdapter{}, "s", "turn", "", "send")
	if err != nil {
		t.Fatal(err)
	}
	m.Finish = func(string, review.Scope) error { return nil }
	for _, k := range []string{"tab", "j", "k", "enter", "c", "x", "s"} {
		frame := m.View()
		if !strings.Contains(frame, "replies") || !strings.Contains(frame, "Visuals") {
			t.Fatalf("missing title bar segments in frame")
		}
		m.Update(KeyMsg{Key: k})
	}
	_ = m.View()
}

func TestRunLineModeEOF(t *testing.T) {
	m, _ := NewModel(svcAdapter{}, "s", "turn", "", "send")
	m.Finish = func(string, review.Scope) error { return nil }
	var sb strings.Builder
	if err := runLineMode(m, strings.NewReader(""), &sb); err != nil {
		t.Fatal(err)
	}
}
