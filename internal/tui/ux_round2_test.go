package tui

import (
	"errors"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestFilesPaneListsOnlyChangedFiles(t *testing.T) {
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "src/main.go", Status: "modified", Additions: 4, Deletions: 1},
			{Path: "src/deep/nested.go", Status: "added", Additions: 9},
			{Path: "gone.txt", Status: "deleted", Deletions: 3},
			{Path: "bin.dat", Status: "modified", Binary: true},
			{Path: "big.txt", Status: "modified", TooLarge: true},
		},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	frame := Render(m.State)
	for _, want := range []string{"src/", "deep/", "main.go", "nested.go", "gone.txt", "bin.dat", "big.txt", "+4 -1", "[bin]", "[large]"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("files pane missing %q:\n%s", want, frame)
		}
	}
	if strings.Contains(frame, "unchanged.txt") || strings.Contains(frame, "docs/") {
		t.Fatalf("files pane leaked the full repository tree:\n%s", frame)
	}

	empty := State{View: wire.View{}, Width: 100, Height: 30}
	if !strings.Contains(Render(empty), "(no changes)") {
		t.Fatal("empty change set must be stated explicitly")
	}
}

func TestDeletedFileOpensOldSideWithDeletedBody(t *testing.T) {
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "a.txt", Status: "modified"},
			{Path: "gone.txt", Status: "deleted", Deletions: 2},
		},
	}
	svc := &fakeService{
		view: view,
		files: map[string]wire.File{
			"gone.txt": {Path: "gone.txt", Lines: []wire.FileLine{{N: 1, Text: "old one"}, {N: 2, Text: "old two"}}},
		},
	}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.FileCursor = 1
	if err := m.openPath("gone.txt"); err != nil {
		t.Fatal(err)
	}
	if len(svc.calls) == 0 {
		t.Fatal("deleted file was not loaded")
	}
	last := svc.calls[len(svc.calls)-1]
	if last.ref != "base" || last.side != wire.SideOld {
		t.Fatalf("deleted file opened ref=%q side=%q, want old side at base", last.ref, last.side)
	}
	frame := Render(m.State)
	if !strings.Contains(frame, "deleted") || !strings.Contains(frame, "old one") || !strings.Contains(frame, "old side") {
		t.Fatalf("deleted body missing:\n%s", frame)
	}
}

func TestSelectionLoadsWithoutEnterAndDebounces(t *testing.T) {
	svc, m := fixture(t)
	initial := len(svc.calls)
	if initial != 1 || m.State.File.Path != "a.txt" {
		t.Fatalf("initial load: calls=%d file=%q", initial, m.State.File.Path)
	}
	for i := 0; i < 5; i++ {
		m.Update(KeyMsg{Key: "j"})
	}
	if len(svc.calls) != initial {
		t.Fatalf("rapid scrolling issued %d loads for 5 keystrokes", len(svc.calls)-initial)
	}
	if !m.SelectionPending() {
		t.Fatal("selection should be pending until the debounce fires")
	}
	m.LoadSelection()
	if len(svc.calls) != initial+1 {
		t.Fatalf("debounced load issued %d requests, want 1", len(svc.calls)-initial)
	}
	if m.State.File.Path != m.selectedPath() {
		t.Fatalf("content file=%q selection=%q", m.State.File.Path, m.selectedPath())
	}
	// Moving back to an already loaded file must be served from the cache.
	before := len(svc.calls)
	m.Update(KeyMsg{Key: "j"})
	m.Update(KeyMsg{Key: "j"})
	m.Update(KeyMsg{Key: "k"})
	m.Update(KeyMsg{Key: "k"})
	m.LoadSelection()
	if len(svc.calls) != before {
		t.Fatalf("cached file issued another request: %d -> %d", before, len(svc.calls))
	}
	if m.State.File.Path != m.selectedPath() {
		t.Fatalf("cached content file=%q selection=%q", m.State.File.Path, m.selectedPath())
	}
}

func TestSelectionLoadErrorRendersInsideContentPane(t *testing.T) {
	base, m := fixture(t)
	es := &errService{fakeService: base, fileErr: errors.New("boom")}
	m.Service = es
	m.Update(KeyMsg{Key: "j"})
	m.LoadSelection()
	frame := Render(m.State)
	if !strings.Contains(frame, "could not load") || !strings.Contains(frame, "boom") {
		t.Fatalf("load error not rendered in content pane:\n%s", frame)
	}
}

func TestInlineCommentMarkerOnCommentedLine(t *testing.T) {
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{
			Header: "@@ -1,2 +1,3 @@", OldStart: 1, NewStart: 1, Fingerprint: "fp1",
			Lines: []wire.DiffLine{
				{Kind: "context", OldLine: 1, NewLine: 1, Text: "one"},
				{Kind: "add", NewLine: 2, Text: "two"},
				{Kind: "context", OldLine: 2, NewLine: 3, Text: "three"},
			},
		}}}},
		Comments: []wire.Comment{
			{ID: "1", Path: "a.txt", Side: wire.SideNew, Scope: wire.ScopeLine, StartLine: 2, EndLine: 2, Body: "inline body", State: wire.StatePending},
			{ID: "2", Path: "a.txt", Side: wire.SideNew, Scope: wire.ScopeHunk, HunkFingerprint: "fp1", StartLine: 1, EndLine: 3, Body: "hunk body", State: wire.StatePending},
			{ID: "3", Path: "a.txt", Side: wire.SideNew, Scope: wire.ScopeFile, Body: "file body", State: wire.StatePending},
		},
	}
	s := State{View: view, File: wire.File{Path: "a.txt", Language: "text"}, Comments: view.Comments,
		Scope: "turn", Session: "s", Width: 120, Height: 40, Focus: PaneContent, HiddenQueue: true}
	frame := Render(s)
	var line2 string
	for _, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, " two") && strings.Contains(line, "inline body") {
			line2 = line
		}
	}
	if line2 == "" || !strings.Contains(line2, "▐") {
		t.Fatalf("inline marker/body missing on its line:\n%s", frame)
	}
	for _, want := range []string{"hunk body", "file body"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("%q missing from content pane:\n%s", want, frame)
		}
	}

	// Stale comments keep a distinct marker and are never hidden.
	s.Comments = []wire.Comment{{ID: "4", Path: "a.txt", Side: wire.SideNew, Scope: wire.ScopeLine, StartLine: 2, EndLine: 2, Body: "stale body", State: wire.StateStale}}
	frame = Render(s)
	if !strings.Contains(frame, "⚠") || !strings.Contains(frame, "stale body") {
		t.Fatalf("stale marker missing:\n%s", frame)
	}

	// While the editor is open for that line, the inline marker is replaced.
	s.Comments = view.Comments
	s.Editor = true
	s.LineCursor = 1
	s.HiddenQueue = false
	frame = Render(s)
	if strings.Count(frame, "inline body") != 1 {
		t.Fatalf("editor did not replace the inline marker (body should remain only in the queue):\n%s", frame)
	}
}

func TestHunkAndFileNavigationWraps(t *testing.T) {
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{
				{Header: "@@ -1,2 +1,2 @@", OldStart: 1, NewStart: 1},
				{Header: "@@ -20,2 +20,2 @@", OldStart: 20, NewStart: 20},
			}},
			{Path: "b.txt", Status: "modified", Hunks: []wire.Hunk{
				{Header: "@@ -3,2 +3,2 @@", OldStart: 3, NewStart: 3},
			}},
		},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{
		"a.txt": {Path: "a.txt", Lines: make([]wire.FileLine, 30)},
		"b.txt": {Path: "b.txt", Lines: make([]wire.FileLine, 10)},
	}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	if m.State.File.Path != "a.txt" {
		t.Fatalf("initial file=%q", m.State.File.Path)
	}
	m.Update(KeyMsg{Key: "J"})
	if m.State.HunkCursor != 1 || m.State.LineCursor != 19 {
		t.Fatalf("first J: hunk=%d line=%d", m.State.HunkCursor, m.State.LineCursor)
	}
	m.Update(KeyMsg{Key: "J"})
	if m.State.File.Path != "b.txt" || m.State.HunkCursor != 0 || m.State.LineCursor != 2 {
		t.Fatalf("cross-file J: file=%q hunk=%d line=%d", m.State.File.Path, m.State.HunkCursor, m.State.LineCursor)
	}
	m.Update(KeyMsg{Key: "J"})
	if m.State.File.Path != "a.txt" || m.State.HunkCursor != 0 {
		t.Fatalf("wrapping J: file=%q hunk=%d", m.State.File.Path, m.State.HunkCursor)
	}
	m.Update(KeyMsg{Key: "K"})
	if m.State.File.Path != "b.txt" || m.State.HunkCursor != 0 {
		t.Fatalf("wrapping K: file=%q hunk=%d", m.State.File.Path, m.State.HunkCursor)
	}
	m.Update(KeyMsg{Key: "}"})
	if m.State.File.Path != "a.txt" {
		t.Fatalf("} wrapped to %q", m.State.File.Path)
	}
	m.Update(KeyMsg{Key: "{"})
	if m.State.File.Path != "b.txt" {
		t.Fatalf("{ wrapped to %q", m.State.File.Path)
	}
	m.Update(KeyMsg{Key: "g"})
	if m.State.LineCursor != 0 {
		t.Fatalf("g line=%d", m.State.LineCursor)
	}
	m.Update(KeyMsg{Key: "G"})
	if m.State.LineCursor != 9 {
		t.Fatalf("G line=%d", m.State.LineCursor)
	}
}

func TestContextSensitiveCommentScopes(t *testing.T) {
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{
			Header: "@@ -1,2 +1,3 @@", OldStart: 1, NewStart: 1, Fingerprint: "fp-x",
		}}}},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{
		"a.txt": {Path: "a.txt", Lines: []wire.FileLine{{N: 1, Text: "one"}, {N: 2, Text: "two"}}},
	}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.Focus = PaneContent
	m.State.LineCursor = 1
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "c"})
	for _, r := range "line" {
		m.Update(KeyMsg{Key: string(r)})
	}
	m.Update(KeyMsg{Key: "enter"})
	if len(svc.added) != 1 || svc.added[0].Scope != wire.ScopeLine || svc.added[0].StartLine != 2 {
		t.Fatalf("line comment input=%+v", svc.added)
	}

	m.Update(KeyMsg{Key: "J"})
	if !m.State.CursorHeader {
		t.Fatal("J did not put the cursor on the hunk header")
	}
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "c"})
	for _, r := range "hunk" {
		m.Update(KeyMsg{Key: string(r)})
	}
	m.Update(KeyMsg{Key: "enter"})
	if len(svc.added) != 2 || svc.added[1].Scope != wire.ScopeHunk || svc.added[1].HunkFingerprint != "fp-x" {
		t.Fatalf("hunk comment input=%+v", svc.added)
	}

	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "f"})
	for _, r := range "file" {
		m.Update(KeyMsg{Key: string(r)})
	}
	m.Update(KeyMsg{Key: "enter"})
	if len(svc.added) != 3 || svc.added[2].Scope != wire.ScopeFile || svc.added[2].StartLine != 0 || svc.added[2].EndLine != 0 {
		t.Fatalf("file comment input=%+v", svc.added)
	}
}

func TestEditorTargetRejectsDeletedBinaryAndOversizedFiles(t *testing.T) {
	view := wire.View{Refs: wire.Refs{From: "base", To: "head"}, Files: []wire.FileDiff{
		{Path: "ok.txt", Status: "modified"},
		{Path: "gone.txt", Status: "deleted"},
		{Path: "bin.dat", Status: "modified", Binary: true},
		{Path: "big.txt", Status: "modified", TooLarge: true},
	}}
	svc := &fakeService{view: view, files: map[string]wire.File{
		"ok.txt":   {Path: "ok.txt", Lines: []wire.FileLine{{N: 1, Text: "x"}, {N: 2, Text: "y"}}},
		"gone.txt": {Path: "gone.txt", Lines: []wire.FileLine{{N: 1, Text: "x"}}},
		"bin.dat":  {Path: "bin.dat", Binary: true},
		"big.txt":  {Path: "big.txt", TooLarge: true},
	}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.openPath("ok.txt"); err != nil {
		t.Fatal(err)
	}
	m.State.LineCursor = 1
	if path, line, err := m.EditorTarget(); err != nil || path != "ok.txt" || line != 2 {
		t.Fatalf("ok target=%q,%d,%v", path, line, err)
	}
	cases := []struct{ path, want string }{
		{"gone.txt", "deleted"},
		{"bin.dat", "binary"},
		{"big.txt", "1 MiB"},
	}
	for _, tc := range cases {
		m.State.File = svc.files[tc.path]
		m.State.File.Path = tc.path
		if _, _, err := m.EditorTarget(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s editor target err=%v", tc.path, err)
		}
	}
}

func TestDiffPresentationFileHeaderHunkNumbersAndDeclarations(t *testing.T) {
	lines := make([]wire.FileLine, 0, 40)
	for i := 1; i <= 40; i++ {
		lines = append(lines, wire.FileLine{N: i, Text: "line"})
	}
	lines[4] = wire.FileLine{N: 5, Text: "func main() {"}
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "a.txt", Status: "modified", Additions: 2, Deletions: 1, Hunks: []wire.Hunk{
				{Header: "@@ -1,2 +1,2 @@", OldStart: 1, NewStart: 1},
				{Header: "@@ -18,2 +18,2 @@", OldStart: 18, NewStart: 20},
			}},
			{Path: "b.txt", Status: "added", Additions: 4, Hunks: []wire.Hunk{
				{Header: "@@ -0,0 +1,4 @@", OldStart: 0, NewStart: 1},
			}},
		},
		Comments: []wire.Comment{{ID: "f", Path: "a.txt", Scope: wire.ScopeFile, Body: "whole file", State: wire.StatePending}},
	}
	s := State{View: view, File: wire.File{Path: "a.txt", Lines: lines}, Comments: view.Comments,
		Scope: "turn", Session: "s", Width: 140, Height: 40, Focus: PaneContent, HiddenQueue: true}
	frame := Render(s)
	for _, want := range []string{"a.txt", "+2 -1", "hunk 1/3", "hunk 2/3", "func main() {", "whole file", "─"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
	rows := diffLines(s, view.Files[0], theme{})
	blank := false
	for _, r := range rows {
		if r.text == "" {
			blank = true
		}
	}
	if !blank {
		t.Fatal("no blank separator between hunks")
	}
}
