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
	for _, want := range []string{"src/main.go", "M", "+2 -1"} {
		if !strings.Contains(border, want) {
			t.Fatalf("content border missing %q: %q", want, border)
		}
	}
	footer := lines[len(lines)-1]
	if !strings.Contains(footer, "Total comments 4 · this file 1") {
		t.Fatalf("comment summary missing from bottom border: %q", footer)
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
	s := State{View: view, File: wire.File{Path: "a.txt", Lines: lines}, Scope: "turn", Width: 120, Height: 40, Focus: PaneContent, HiddenQueue: true}
	frame := Render(s)
	for _, want := range []string{"@@ -1,1 +1,1 @@", "@@ -10,1 +10,1 @@", "line-e", "line-i", "line-l"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("expanded diff missing %q:\n%s", want, frame)
		}
	}
}

func TestCommentsPaneHiddenByDefault(t *testing.T) {
	view := wire.View{Refs: wire.Refs{From: "a", To: "b"}, Files: []wire.FileDiff{{Path: "a.txt", Status: "modified"}}}
	svc := &fakeService{view: view, files: map[string]wire.File{"a.txt": {Path: "a.txt", Lines: []wire.FileLine{{N: 1, Text: "x"}}}}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	if !m.State.HiddenQueue {
		t.Fatal("comments pane should start hidden")
	}
	m.Update(KeyMsg{Key: "C"})
	m.State.Width, m.State.Height = 120, 30
	if !strings.Contains(Render(m.State), "Comments") {
		t.Fatalf("comments pane did not open:\n%s", Render(m.State))
	}
}

func TestCommentsPaneTitleIsInBorderAndSaysComments(t *testing.T) {
	_, m := fixture(t)
	m.State.HiddenQueue = false
	m.State.Width, m.State.Height = 120, 30
	plain := stripANSIForLog(Render(m.State))
	if !strings.Contains(plain, "╭─ Comments 1") {
		t.Fatalf("comments pane title is not embedded in its border:\n%s", plain)
	}
	if strings.Contains(plain, "queue (") || strings.Contains(plain, "queue 1") {
		t.Fatalf("legacy queue title still rendered:\n%s", plain)
	}
}

func TestEditorKeyIsVisibleFromEveryPane(t *testing.T) {
	_, m := fixture(t)
	m.State.Width, m.State.Height = 200, 40
	for _, focus := range []Pane{PaneFiles, PaneQueue, PaneContent} {
		m.State.Focus = focus
		if text := keybindText(m.State); !strings.Contains(text, "E edit") {
			t.Fatalf("focus %v: keybind bar missing \"E edit\": %q", focus, text)
		}
	}
}

func TestEveryBoundKeyIsNamedInTheBarOrTheHelp(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneContent
	m.State.Width, m.State.Height = 200, 40
	if text := keybindText(m.State); !strings.Contains(text, "pgup/pgdn 10 lines") {
		t.Fatalf("keybind bar missing \"pgup/pgdn 10 lines\": %q", text)
	}
}

func TestKeybindsNameExplorerContentAndCommentsSeparately(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneContent
	m.State.Width, m.State.Height = 200, 40
	text := stripANSIForLog(Render(m.State))
	for _, want := range []string{"e explorer", "E edit", "C comments"} {
		if !strings.Contains(text, want) {
			t.Fatalf("keybinds missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "e/E/Q") || strings.Contains(text, "panes") {
		t.Fatalf("merged pane keybind still rendered:\n%s", text)
	}
}
