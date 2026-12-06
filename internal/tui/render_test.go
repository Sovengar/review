package tui

import (
	"bufio"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"reviewcli.dev/review/internal/wire"
)

func checkFrame(t *testing.T, frame string, cols, rows int) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	if len(lines) != rows {
		t.Fatalf("frame lines=%d want %d", len(lines), rows)
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > cols {
			t.Fatalf("line %d width=%d cols=%d %q", i, w, cols, line)
		}
	}
}

func richState() State {
	view := wire.View{
		Scope: "workingtree",
		Refs:  wire.Refs{From: "refs/review/demo/session-with-a-very-long-name/t000001", To: "refs/review/demo/w000002"},
		Files: []wire.FileDiff{
			{
				Path: "src/main.go", Status: "modified", Additions: 2, Deletions: 1,
				Hunks: []wire.Hunk{{
					Header: "@@ -1,3 +1,4 @@", OldStart: 1, NewStart: 1,
					Lines: []wire.DiffLine{
						{Kind: "context", OldLine: 1, NewLine: 1, Text: "package main"},
						{Kind: "del", OldLine: 2, Text: "\tprintln(\"old\")"},
						{Kind: "add", NewLine: 2, Text: "\tprintln(\"new\")"},
						{Kind: "add", NewLine: 3, Text: "\t// very long added comment line that must be truncated with a marker in the gutter"},
					},
				}},
			},
			{Path: "added.txt", Status: "added", Additions: 3},
			{Path: "deleted.txt", Status: "deleted", Deletions: 2},
			{Path: "renamed.txt", Status: "renamed"},
			{Path: "untracked.txt", Status: "untracked"},
		},
		Comments: []wire.Comment{
			{ID: "1", Path: "src/main.go", StartLine: 2, EndLine: 2, Body: "pending body", State: wire.StatePending},
			{ID: "2", Path: "added.txt", StartLine: 1, EndLine: 1, Body: "stale body", State: wire.StateStale},
			{ID: "3", Path: "deleted.txt", StartLine: 2, EndLine: 2, Body: "sent body", State: wire.StateSent},
			{ID: "4", Path: "renamed.txt", StartLine: 3, EndLine: 3, Body: "resolved body", State: wire.StateResolved},
		},
	}
	tree := wire.Tree{Entries: []wire.TreeEntry{
		{Path: "src/main.go", Kind: "file"},
		{Path: "src/nested/deep.go", Kind: "file"},
		{Path: "docs/readme.md", Kind: "file"},
		{Path: "bin.dat", Kind: "binary"},
		{Path: "big.txt", Kind: "tooLarge"},
		{Path: "plain.txt", Kind: "file"},
		{Path: "added.txt", Kind: "file"},
		{Path: "deleted.txt", Kind: "file"},
		{Path: "renamed.txt", Kind: "file"},
		{Path: "untracked.txt", Kind: "file"},
	}}
	return State{
		Scope: "workingtree", Session: "demo", View: view, Tree: tree,
		File: wire.File{Path: "src/main.go", Ref: "refs/review/demo/w000002", Language: "Go", Lines: []wire.FileLine{
			{N: 1, Text: "package main"},
			{N: 2, Text: "\tprintln(\"new\")"},
			{N: 3, Text: "\t// short"},
		}},
		Comments: view.Comments, Focus: PaneContent, LineCursor: 1, QueueCursor: 1,
		Width: 120, Height: 40, Color: true,
	}
}

func TestRenderColoredRichFrameCoversAllPanesAndSyntax(t *testing.T) {
	setColorProfile(true)
	t.Cleanup(func() { setColorProfile(false) })
	s := richState()
	for _, focus := range []Pane{PaneScopes, PaneFiles, PaneContent, PaneQueue} {
		s.Focus = focus
		frame := Render(s)
		checkFrame(t, frame, 120, 40)
		if !strings.Contains(frame, "\x1b[38;") {
			t.Fatalf("focus %v lost colour", focus)
		}
		for _, want := range []string{"Explorer", "src/main.go", "Comments 4", "[pending]", "[stale]", "[sent]", "[resolved]"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("focus %v missing %q\n%s", focus, want, frame)
			}
		}
		if plain := ansi.Strip(frame); !strings.Contains(plain, "+2 -1") {
			t.Fatalf("focus %v missing stat pair %q\n%s", focus, "+2 -1", frame)
		}
	}

	s.Editor = true
	s.EditorText = "multi line comment\nwith a second line that is deliberately far too long to fit in the editor without wrapping"
	s.Message = "write failed"
	frame := Render(s)
	checkFrame(t, frame, 120, 40)
	if !strings.Contains(frame, "comment  src/main.go:2") || !strings.Contains(frame, "▏") || !strings.Contains(frame, "write failed") {
		t.Fatalf("editor or inline error missing:\n%s", frame)
	}
}

func TestRenderSmallEmptyBinaryAndOversizedFrames(t *testing.T) {
	setColorProfile(false)
	cases := []State{
		{Width: 20, Height: 6},
		{Width: 1, Height: 1},
		{Width: 0, Height: 0},
		{Width: 80, Height: 12, Editor: true, EditorText: "\n\n"},
		{Width: 80, Height: 24, File: wire.File{Path: "bin.dat", Binary: true}},
		{Width: 80, Height: 24, File: wire.File{Path: "big.txt", TooLarge: true}},
		{Width: 80, Height: 24, File: wire.File{Path: "empty.txt"}},
		{Width: 80, Height: 24, Message: "boom"},
	}
	for i, s := range cases {
		frame := Render(s)
		cols, rows := s.Width, s.Height
		if cols <= 0 {
			cols = 120
		}
		if rows <= 0 {
			rows = 40
		}
		if cols < 10 {
			cols = 10
		}
		if rows < 5 {
			rows = 5
		}
		checkFrame(t, frame, cols, rows)
		if strings.Contains(frame, "\x1b[38;") {
			t.Fatalf("case %d emitted colour while disabled", i)
		}
	}
}

func TestRenderScrollsFilesContentQueueAndDiffWithoutHunks(t *testing.T) {
	s := richState()
	s.Color = false
	s.View.Files = s.View.Files[:5]
	for i := 0; i < 80; i++ {
		s.View.Files = append(s.View.Files, wire.FileDiff{Path: "many/file-" + strings.Repeat("x", i%7) + string(rune('a'+i%26)) + ".txt", Status: "modified"})
	}
	s.FileCursor = 70
	s.QueueCursor = 3
	s.LineCursor = 2
	s.View.Files[0].Hunks = nil
	s.File.Lines = append(s.File.Lines, wire.FileLine{N: 4, Text: "four"}, wire.FileLine{N: 5, Text: "five"})
	frame := Render(s)
	checkFrame(t, frame, 120, 40)
	if !strings.Contains(frame, "file-") || !strings.Contains(frame, "src/main.go") {
		t.Fatalf("scrolled tree or file content missing:\n%s", frame)
	}

	s.File.Path = "src/main.go"
	s.File.Lines = nil
	s.View.Files[0].Hunks = []wire.Hunk{{Header: "@@ -1 +1 @@", OldStart: 1, NewStart: 1, Lines: []wire.DiffLine{{Kind: "add", Text: "x"}}}}
	frame = Render(s)
	if !strings.Contains(frame, "@@ -1 +1 @@") {
		t.Fatalf("diff without explicit line numbers missing:\n%s", frame)
	}
}

func TestTreeOrderingSelectionAndKeyHelpers(t *testing.T) {
	entries := []wire.TreeEntry{
		{Path: "z.txt", Kind: "file"},
		{Path: "a/b/c.txt", Kind: "file"},
		{Path: "a/a.txt", Kind: "file"},
		{Path: "a/b/d.txt", Kind: "file"},
	}
	rows := flattenTree(buildTree(entries))
	if len(rows) != 6 {
		t.Fatalf("rows=%d: %+v", len(rows), rows)
	}
	if !rows[0].dir || rows[0].label != "a/" || !rows[1].dir || rows[1].label != "b/" {
		t.Fatalf("unexpected tree order: %+v", rows)
	}
	files := make([]wire.FileDiff, 0, len(entries))
	for _, e := range entries {
		files = append(files, wire.FileDiff{Path: e.Path, Status: "modified"})
	}
	s := State{Tree: wire.Tree{Entries: entries}, View: wire.View{Files: files}, FileCursor: 1}
	_, selected := treeDisplay(s)
	if selected < 0 {
		t.Fatal("selected file row not found")
	}

	for _, tc := range []struct {
		b      byte
		editor bool
		want   string
	}{
		{3, false, "ctrl-c"},
		{9, false, "tab"},
		{10, true, "newline"},
		{10, false, "enter"},
		{13, true, "enter"},
		{127, false, "backspace"},
		{'x', false, "x"},
		{1, false, ""},
	} {
		if got := keyForByte(tc.b, tc.editor); got != tc.want {
			t.Fatalf("keyForByte(%d,%v)=%q want %q", tc.b, tc.editor, got, tc.want)
		}
	}

	t.Setenv("NO_COLOR", "1")
	if colorEnabled() {
		t.Fatal("NO_COLOR should disable colour")
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "DUMB")
	if colorEnabled() {
		t.Fatal("TERM=dumb should disable colour")
	}
	t.Setenv("TERM", "xterm-256color")
	if !colorEnabled() {
		t.Fatal("real TERM should enable colour")
	}
	setColorProfile(true)
	setColorProfile(false)
}

func TestReadInputAndEditorNewline(t *testing.T) {
	ch := make(chan inputEvent, 4)
	readInput(bufio.NewReader(strings.NewReader("ab")), ch)
	got := []inputEvent{<-ch, <-ch, <-ch}
	if got[0].b != 'a' || got[1].b != 'b' || got[2].err == nil {
		t.Fatalf("events=%+v", got)
	}

	_, m := fixture(t)
	m.State.Editor = true
	m.Update(KeyMsg{Key: "newline"})
	m.Update(KeyMsg{Key: "ctrl-j"})
	m.Update(KeyMsg{Key: "x"})
	if m.State.EditorText != "\n\nx" {
		t.Fatalf("editor text=%q", m.State.EditorText)
	}
	if minInt(1, 2) != 1 || minInt(2, 1) != 1 {
		t.Fatal("minInt")
	}
}
