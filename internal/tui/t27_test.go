package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestExplorerPaneTitleReplacesFilesCount(t *testing.T) {
	s := richState()
	s.Color = false
	frame := Render(s)
	if !strings.Contains(frame, "╭─ Explorer") {
		t.Fatalf("explorer pane title missing:\n%s", frame)
	}
	if strings.Contains(frame, "files (") {
		t.Fatalf("legacy files count still rendered:\n%s", frame)
	}
}

func TestDiffPaneBorderShowsFileStatsAndFooterShowsComments(t *testing.T) {
	s := richState()
	s.Color = false
	lines := renderContentPane(s, 80, 20, theme{})
	border := strings.Join(lines[:1], "")
	for _, want := range []string{"diff  src/main.go", "M", "+2 -1"} {
		if !strings.Contains(border, want) {
			t.Fatalf("content border missing %q: %q", want, border)
		}
	}
	footer := lines[len(lines)-2]
	if !strings.Contains(footer, "Total comments 4 · this file 1") {
		t.Fatalf("comment summary missing from footer: %q", footer)
	}
	if idx := strings.Index(footer, "Total comments"); idx < 50 {
		t.Fatalf("comment summary is not right-aligned: %q", footer)
	}
}

func TestExpandedDiffShowsUnchangedLinesBetweenHunks(t *testing.T) {
	lines := make([]wire.FileLine, 0, 12)
	for i := 1; i <= 12; i++ {
		lines = append(lines, wire.FileLine{N: i, Text: "line-" + string(rune('a'+i-1))})
	}
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{
			{Header: "@@ -1,1 +1,1 @@", OldStart: 1, NewStart: 1, Fingerprint: "a", Lines: []wire.DiffLine{
				{Kind: "context", OldLine: 1, NewLine: 1, Text: "line-a"},
			}},
			{Header: "@@ -10,1 +10,1 @@", OldStart: 10, NewStart: 10, Fingerprint: "b", Lines: []wire.DiffLine{
				{Kind: "add", NewLine: 10, Text: "line-j"},
			}},
		}}},
	}
	s := State{View: view, File: wire.File{Path: "a.txt", Lines: lines}, Scope: "turn", Width: 120, Height: 40, Focus: PaneContent}
	frame := Render(s)
	for _, want := range []string{"@@ -1,1 +1,1 @@", "@@ -10,1 +10,1 @@", "line-e", "line-i", "line-l"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("expanded diff missing %q:\n%s", want, frame)
		}
	}
}
