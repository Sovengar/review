package tui

import (
	"fmt"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func hunkFixture(t *testing.T) (*fakeService, *Model) {
	t.Helper()
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{
				{Header: "@@ -1 +1 @@", OldStart: 1, NewStart: 1, Fingerprint: "a1"},
				{Header: "@@ -10 +10 @@", OldStart: 10, NewStart: 10, Fingerprint: "a2"},
			}},
			{Path: "b.txt", Status: "modified", Hunks: []wire.Hunk{
				{Header: "@@ -3 +3 @@", OldStart: 3, NewStart: 3, Fingerprint: "b1"},
				{Header: "@@ -30 +30 @@", OldStart: 30, NewStart: 30, Fingerprint: "b2"},
			}},
			{Path: "c.txt", Status: "modified", Hunks: []wire.Hunk{
				{Header: "@@ -5 +5 @@", OldStart: 5, NewStart: 5, Fingerprint: "c1"},
			}},
		},
	}
	files := map[string]wire.File{}
	for _, f := range view.Files {
		files[f.Path] = wire.File{Path: f.Path, Lines: make([]wire.FileLine, 40)}
	}
	svc := &fakeService{view: view, files: files}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	return svc, m
}

func visitedHunk(m *Model) string {
	return fmt.Sprintf("%s#%d", m.State.File.Path, m.State.HunkCursor)
}

func TestHunkNavigationTraversesEveryHunkExactlyOnceAndWraps(t *testing.T) {
	_, m := hunkFixture(t)
	want := []string{"a.txt#1", "b.txt#0", "b.txt#1", "c.txt#0", "a.txt#0"}
	for i, key := range []string{"J", "J", "J", "J", "J"} {
		m.Update(KeyMsg{Key: key})
		if got := visitedHunk(m); got != want[i] {
			t.Fatalf("J press %d visited %s, want %s", i+1, got, want[i])
		}
	}
	back := []string{"c.txt#0", "b.txt#1", "b.txt#0", "a.txt#1", "a.txt#0"}
	for i, key := range []string{"K", "K", "K", "K", "K"} {
		m.Update(KeyMsg{Key: key})
		if got := visitedHunk(m); got != back[i] {
			t.Fatalf("K press %d visited %s, want %s", i+1, got, back[i])
		}
	}
}

func TestCtrlArrowHunksTraverseExactlyOnePerKey(t *testing.T) {
	_, m := hunkFixture(t)
	want := []string{"a.txt#1", "b.txt#0", "b.txt#1", "c.txt#0"}
	for i, key := range []string{"ctrl-down", "ctrl-down", "ctrl-down", "ctrl-down"} {
		m.Update(KeyMsg{Key: key})
		if got := visitedHunk(m); got != want[i] {
			t.Fatalf("ctrl-down press %d visited %s, want %s", i+1, got, want[i])
		}
	}
	back := []string{"b.txt#1", "b.txt#0", "a.txt#1", "a.txt#0"}
	for i, key := range []string{"ctrl-up", "ctrl-up", "ctrl-up", "ctrl-up"} {
		m.Update(KeyMsg{Key: key})
		if got := visitedHunk(m); got != back[i] {
			t.Fatalf("ctrl-up press %d visited %s, want %s", i+1, got, back[i])
		}
	}
}

func TestHunkHeaderBecomesVisibleAfterNavigation(t *testing.T) {
	_, m := hunkFixture(t)
	m.State.Height = 20
	m.State.Width = 100
	m.Update(KeyMsg{Key: "J"})
	frame := Render(m.State)
	if !strings.Contains(frame, "@@ -10 +10 @@") {
		t.Fatalf("second hunk header not visible after J:\n%s", frame)
	}
}

func TestSingleChangedFileFileNavigationIsVisible(t *testing.T) {
	svc := &fakeService{
		view: wire.View{Refs: wire.Refs{From: "a", To: "b"}, Files: []wire.FileDiff{{Path: "only.txt", Status: "modified"}}},
		files: map[string]wire.File{"only.txt": {Path: "only.txt", Lines: []wire.FileLine{{N: 1, Text: "x"}}}},
	}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.Update(KeyMsg{Key: "}"})
	if m.State.Message != "only one changed file" {
		t.Fatalf("single-file no-op message=%q", m.State.Message)
	}
	if !strings.Contains(Render(m.State), "only one changed file") {
		t.Fatal("no-op not visible in the footer")
	}
}

func TestPaneTogglesReLayoutAndFrameStaysExact(t *testing.T) {
	svc, m := fixture(t)
	_ = svc
	m.State.Width, m.State.Height = 100, 30
	for _, key := range []string{"e", "e", "E", "E", "Q", "Q"} {
		m.Update(KeyMsg{Key: key})
		checkFrame(t, Render(m.State), 100, 30)
	}
	for _, cols := range []int{40, 80, 120, 200} {
		for _, hidden := range [][3]bool{
			{false, false, false},
			{true, false, false},
			{false, true, false},
			{false, false, true},
			{true, false, true},
		} {
			m.State.Width, m.State.Height = cols, 20
			m.State.HiddenFiles, m.State.HiddenContent, m.State.HiddenQueue = hidden[0], hidden[1], hidden[2]
			checkFrame(t, Render(m.State), cols, 20)
		}
	}
}

func TestCannotHideEveryPaneAndFocusFollowsVisibility(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneFiles
	m.Update(KeyMsg{Key: "e"})
	if m.State.Focus != PaneContent {
		t.Fatalf("focus stayed on hidden files pane: %v", m.State.Focus)
	}
	m.Update(KeyMsg{Key: "Q"})
	m.Update(KeyMsg{Key: "E"})
	if m.State.HiddenContent {
		t.Fatal("hiding the last pane left every pane hidden")
	}
	if m.State.Message != "content pane re-shown: at least one pane stays visible" {
		t.Fatalf("message=%q", m.State.Message)
	}
	if !strings.Contains(Render(m.State), "content pane re-shown") {
		t.Fatal("reason not visible in the footer")
	}
}

func TestEditorHandoffUsesOAndETogglesFiles(t *testing.T) {
	_, m := fixture(t)
	m.Update(KeyMsg{Key: "e"})
	if !m.State.HiddenFiles || m.State.Editor {
		t.Fatalf("e should hide files, not open the editor: hidden=%v editor=%v", m.State.HiddenFiles, m.State.Editor)
	}
	m.State.HiddenFiles = false
	m.State.Focus = PaneContent
	m.State.LineCursor = 1
	path, line, err := m.EditorTarget()
	if err != nil || path != "a.txt" || line != 2 {
		t.Fatalf("editor target=%q,%d,%v", path, line, err)
	}
}

func TestEveryHandledKeyAppearsInItsKeybindBar(t *testing.T) {
	contexts := []struct {
		name  string
		setup func(*Model)
		keys  []string
	}{
		{"files", func(m *Model) { m.State.Focus = PaneFiles }, []string{"j", "k", "{", "}", "enter", "e", "E", "Q", "i", "tab", "s", "q"}},
		{"content", func(m *Model) { m.State.Focus = PaneContent }, []string{"j", "k", "J", "K", "ctrl-down", "ctrl-up", "{", "}", "g", "G", "c", "C", "O", "e", "E", "Q", "i", "tab", "s", "q"}},
		{"queue", func(m *Model) { m.State.Focus = PaneQueue }, []string{"j", "k", "enter", "x", "Q", "e", "E", "i", "tab", "s", "q"}},
	}
	tokens := map[string]string{
		"ctrl-down": "ctrl-↓", "ctrl-up": "ctrl-↑", "{": "{", "}": "}",
	}
	for _, ctx := range contexts {
		_, m := fixture(t)
		ctx.setup(m)
		text := keybindText(m.State)
		for _, key := range ctx.keys {
			token := tokens[key]
			if token == "" {
				token = key
			}
			if !strings.Contains(text, token) {
				t.Fatalf("%s bar missing handled key %q: %q", ctx.name, key, text)
			}
		}
	}
	_, m := fixture(t)
	m.State.Editor = true
	for _, key := range []string{"enter", "esc", "ctrl-j"} {
		if !strings.Contains(keybindText(m.State), key) {
			t.Fatalf("editor bar missing %q: %q", key, keybindText(m.State))
		}
	}
}

func TestKeybindsBarUsesRoundedBorderAndTruncatesOneLine(t *testing.T) {
	_, m := fixture(t)
	for _, size := range []struct{ w, h int }{{120, 40}, {80, 30}, {30, 12}, {12, 8}} {
		m.State.Width, m.State.Height = size.w, size.h
		frame := Render(m.State)
		checkFrame(t, frame, size.w, size.h)
		lines := strings.Split(frame, "\n")
		if size.h >= 12 {
			bar := strings.Join(lines[len(lines)-3:], "\n")
			if !strings.Contains(bar, "╭") || !strings.Contains(bar, "╰") || !strings.Contains(bar, "keys") {
				t.Fatalf("%dx%d keybinds bar lacks a rounded border/title:\n%s", size.w, size.h, bar)
			}
		}
	}
}

func TestTitleBarHasNoFilesCountOrRefNoiseByDefault(t *testing.T) {
	_, m := fixture(t)
	m.State.Width, m.State.Height = 100, 30
	m.State.Scope = "turn"
	m.State.Session = "session-with-a-long-id"
	frame := Render(m.State)
	if !strings.Contains(frame, "review") || !strings.Contains(frame, "TURN") {
		t.Fatalf("title missing review/scope:\n%s", frame)
	}
	if !strings.Contains(frame, "session-") || strings.Count(frame, "session-") > 1 {
		t.Fatalf("short session id missing or not shortened:\n%s", frame)
	}
	titleLine := strings.Split(frame, "\n")[0]
	for _, noise := range []string{"files 3", "files ", "fromref", "toref", "scope="} {
		if strings.Contains(titleLine, noise) {
			t.Fatalf("title leaked %q:\n%s", noise, frame)
		}
	}
	m.Update(KeyMsg{Key: "i"})
	frame = Render(m.State)
	if !strings.Contains(frame, "→") || !strings.Contains(frame, "fromref") || !strings.Contains(frame, "toref") {
		t.Fatalf("info line did not reveal refs:\n%s", frame)
	}
}

func TestTitleBarTruncatesInsteadOfWrapping(t *testing.T) {
	_, m := fixture(t)
	m.State.Scope = "workspace"
	m.State.Session = "abcdefghijklmnop"
	m.State.InfoLine = true
	for _, cols := range []int{20, 40, 80} {
		m.State.Width, m.State.Height = cols, 20
		checkFrame(t, Render(m.State), cols, 20)
	}
}

func TestContentBorderTitleCountsAllAndThisFile(t *testing.T) {
	svc, m := fixture(t)
	svc.view.Comments = append(svc.view.Comments,
		wire.Comment{ID: "x", Path: "a.txt", Scope: wire.ScopeLine, StartLine: 1, Body: "other a"},
		wire.Comment{ID: "y", Path: "bin.dat", Scope: wire.ScopeFile, Body: "binary file note"},
	)
	m.State.Comments = svc.view.Comments
	m.State.Width, m.State.Height = 120, 30
	frame := Render(m.State)
	if !strings.Contains(frame, "Total comments 3 · this file 2") {
		t.Fatalf("content border count title missing:\n%s", frame)
	}
	if !strings.Contains(frame, "queue (3)") {
		t.Fatalf("queue title count missing:\n%s", frame)
	}
	m.State.Comments = m.State.Comments[:1]
	if !strings.Contains(Render(m.State), "Total comments 1 · this file 1") {
		t.Fatalf("counts did not update after a delete:\n%s", Render(m.State))
	}
}

func TestCommentAddAndDeleteRefreshCountsImmediately(t *testing.T) {
	svc, m := fixture(t)
	svc.view.Comments = nil
	m.State.Comments = nil
	m.State.Focus = PaneContent
	m.State.LineCursor = 1
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "z"})
	m.Update(KeyMsg{Key: "enter"})
	if len(svc.added) != 1 {
		t.Fatalf("comment not added: %+v", svc.added)
	}
	if !strings.Contains(Render(m.State), "Total comments 1 · this file 1") {
		t.Fatalf("add did not refresh the border title:\n%s", Render(m.State))
	}
}
