package tui

import (
	"errors"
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
		view:  wire.View{Refs: wire.Refs{From: "a", To: "b"}, Files: []wire.FileDiff{{Path: "only.txt", Status: "modified"}}},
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
	for _, key := range []string{"e", "e", "E", "E", "C", "C"} {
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

func TestExplorerToggleKeepsFocusAndLayoutConsistent(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneFiles
	m.Update(KeyMsg{Key: "e"})
	if m.State.Focus != PaneContent || !m.State.HiddenFiles {
		t.Fatalf("e should collapse the explorer and focus the diff: focus=%v hidden=%v", m.State.Focus, m.State.HiddenFiles)
	}
	m.State.HiddenQueue = true
	m.Update(KeyMsg{Key: "C"})
	if m.State.Focus != PaneQueue {
		t.Fatalf("C should focus the comments overlay: %v", m.State.Focus)
	}
	m.Update(KeyMsg{Key: "e"})
	if m.State.Focus != PaneFiles || m.State.HiddenFiles {
		t.Fatalf("e from comments should expand the explorer: focus=%v hidden=%v", m.State.Focus, m.State.HiddenFiles)
	}
	m.Update(KeyMsg{Key: "e"})
	if m.State.Focus != PaneContent || !m.State.HiddenFiles {
		t.Fatalf("e from explorer should collapse it again: focus=%v hidden=%v", m.State.Focus, m.State.HiddenFiles)
	}
}

func TestEditorHandoffUsesEExactLineAndOIsNoOp(t *testing.T) {
	_, m := fixture(t)
	m.State.HiddenFiles = true
	m.State.Focus = PaneContent
	m.State.LineCursor = 1
	before := m.State
	m.Update(KeyMsg{Key: "O"})
	if m.State.Focus != before.Focus || m.State.LineCursor != before.LineCursor || m.State.HiddenContent != before.HiddenContent || m.State.Editor != before.Editor {
		t.Fatalf("O should do nothing: before=%+v after=%+v", before, m.State)
	}
	m.Update(KeyMsg{Key: "E"})
	if m.State.HiddenContent || m.State.Editor {
		t.Fatalf("E must not toggle content or open the inline editor: hidden=%v editor=%v", m.State.HiddenContent, m.State.Editor)
	}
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
		{"files", func(m *Model) { m.State.Focus = PaneFiles }, []string{"j", "k", "{", "}", "enter", "e", "C", "i", "/", "n", "N", "v", "a", "tab", "s", "q"}},
		{"content", func(m *Model) { m.State.Focus = PaneContent }, []string{"j", "k", "J", "K", "ctrl-down", "ctrl-up", "{", "}", "g", "G", "c", "C", "[", "]", "E", "e", "i", "/", "n", "N", "v", "a", "tab", "s", "q"}},
		{"queue", func(m *Model) { m.State.Focus = PaneQueue }, []string{"j", "k", "enter", "x", "C", "e", "i", "/", "n", "N", "v", "a", "tab", "s", "q"}},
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

func TestKeybindsBarUsesRoundedBorderAndWraps(t *testing.T) {
	_, m := fixture(t)
	for _, size := range []struct{ w, h int }{{120, 40}, {80, 30}, {30, 12}, {12, 8}} {
		m.State.Width, m.State.Height = size.w, size.h
		frame := Render(m.State)
		checkFrame(t, frame, size.w, size.h)
		lines := strings.Split(frame, "\n")
		if size.h >= 12 {
			bar := strings.Join(footerLines(lines), "\n")
			if !strings.Contains(bar, "╭") || !strings.Contains(bar, "╰") || !strings.Contains(bar, "Keys") {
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
	if !strings.Contains(frame, "[TURN]") {
		t.Fatalf("title missing the scope chip:\n%s", frame)
	}
	if strings.Contains(strings.Split(frame, "\n")[0], "review") {
		t.Fatalf("title still carries the old review prefix:\n%s", frame)
	}
	if !strings.Contains(frame, "session-") || strings.Count(frame, "session-") > 1 {
		t.Fatalf("short session id missing or not shortened:\n%s", frame)
	}
	titleLine := strings.Split(frame, "\n")[0]
	if !strings.HasSuffix(strings.TrimRight(titleLine, " "), "session-") {
		t.Fatalf("session id is not pinned to the right edge: %q", titleLine)
	}
	for _, noise := range []string{"files 3", "files ", "fromref", "toref", "scope="} {
		if strings.Contains(titleLine, noise) {
			t.Fatalf("title leaked %q:\n%s", noise, frame)
		}
	}
}

func TestTitleBarTruncatesInsteadOfWrapping(t *testing.T) {
	_, m := fixture(t)
	m.State.Scope = "workingtree"
	m.State.Session = "abcdefghijklmnop"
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
	if !strings.Contains(frame, "Comments 3") {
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

type scopeFake struct {
	*fakeService
	views map[string]wire.View
	errs  map[string]error
}

func (f *scopeFake) OpenScope(scope string) (wire.View, error) {
	if err := f.errs[scope]; err != nil {
		return wire.View{}, err
	}
	if v, ok := f.views[scope]; ok {
		return v, nil
	}
	return f.fakeService.OpenScope(scope)
}

func scopeFixture(t *testing.T) (*scopeFake, *Model) {
	t.Helper()
	base, _ := fixture(t)
	views := map[string]wire.View{
		"turn": {Scope: "turn", Refs: wire.Refs{From: "t0", To: "t1"}, Files: []wire.FileDiff{
			{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{Header: "@@ -1 +1 @@", NewStart: 1, Fingerprint: "a"}}},
		}, Comments: []wire.Comment{{ID: "turn-c", Path: "a.txt", StartLine: 1, Body: "turn note", State: wire.StatePending}}},
		"session": {Scope: "session", Refs: wire.Refs{From: "s0", To: "s1"}, Files: []wire.FileDiff{
			{Path: "b.txt", Status: "modified", Hunks: []wire.Hunk{{Header: "@@ -2 +2 @@", NewStart: 2, Fingerprint: "b"}}},
		}, Comments: []wire.Comment{{ID: "session-c", Path: "b.txt", StartLine: 2, Body: "session note", State: wire.StatePending}}},
		"workingtree": {Scope: "workingtree", Refs: wire.Refs{From: "w0", To: "w1"}, Files: []wire.FileDiff{
			{Path: "c.txt", Status: "modified"},
		}, Comments: nil},
	}
	svc := &scopeFake{fakeService: base, views: views, errs: map[string]error{}}
	for path := range map[string]bool{"a.txt": true, "b.txt": true, "c.txt": true} {
		base.files[path] = wire.File{Path: path, Lines: []wire.FileLine{{N: 1, Text: "one"}, {N: 2, Text: "two"}}}
	}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	return svc, m
}

func TestScopeSwitchResetsSelectionAndComments(t *testing.T) {
	svc, m := scopeFixture(t)
	m.State.Focus = PaneContent
	m.State.LineCursor = 1
	m.State.HunkCursor = 1
	m.State.QueueCursor = 1
	m.Update(KeyMsg{Key: "2"})
	if m.State.Scope != "turn" || m.State.File.Path != "a.txt" {
		t.Fatalf("number keys must not switch scope: scope=%q file=%q", m.State.Scope, m.State.File.Path)
	}
	m.Update(KeyMsg{Key: "tab"})
	if m.State.Scope != "session" || m.State.File.Path != "b.txt" || m.State.FileCursor != 0 {
		t.Fatalf("session switch: scope=%q file=%q cursor=%d", m.State.Scope, m.State.File.Path, m.State.FileCursor)
	}
	if m.State.LineCursor != 0 || m.State.HunkCursor != 0 || m.State.QueueCursor != 0 {
		t.Fatalf("selection not reset: line=%d hunk=%d queue=%d", m.State.LineCursor, m.State.HunkCursor, m.State.QueueCursor)
	}
	if len(m.State.Comments) != 1 || m.State.Comments[0].ID != "session-c" {
		t.Fatalf("comments did not switch: %+v", m.State.Comments)
	}
	m.Update(KeyMsg{Key: "tab"})
	if m.State.Scope != "workingtree" || m.State.File.Path != "c.txt" {
		t.Fatalf("workingtree switch: scope=%q file=%q", m.State.Scope, m.State.File.Path)
	}
	if len(m.State.Comments) != 0 {
		t.Fatalf("workingtree leaked comments: %+v", m.State.Comments)
	}
	m.Update(KeyMsg{Key: "tab"})
	if m.State.Scope != "turn" || m.State.File.Path != "a.txt" {
		t.Fatalf("turn switch: scope=%q file=%q", m.State.Scope, m.State.File.Path)
	}
	_ = svc
}

func TestScopeSwitchFailureStaysPutAndExplains(t *testing.T) {
	svc, m := scopeFixture(t)
	svc.errs["session"] = errors.New("no session snapshots")
	m.Update(KeyMsg{Key: "tab"})
	if m.State.Scope != "turn" {
		t.Fatalf("failed switch moved scope to %q", m.State.Scope)
	}
	if !strings.Contains(m.State.Message, "no session snapshots") || !strings.Contains(Render(m.State), "no session snapshots") {
		t.Fatalf("failure reason missing: %q", m.State.Message)
	}
}

func TestScopeIsVisibleInTitleAndKeybindBar(t *testing.T) {
	_, m := scopeFixture(t)
	m.State.Width, m.State.Height = 160, 30
	for _, tc := range []struct {
		scope, title string
	}{{"session", "SESSION"}, {"workingtree", "WORKING TREE"}, {"turn", "TURN"}} {
		m.Update(KeyMsg{Key: "tab"})
		frame := Render(m.State)
		if m.State.Scope != tc.scope {
			t.Fatalf("tab reached scope %q, want %q", m.State.Scope, tc.scope)
		}
		if !strings.Contains(strings.Split(frame, "\n")[0], tc.title) {
			t.Fatalf("%s missing from title:\n%s", tc.title, frame)
		}
	}
	text := keybindText(m.State)
	if !strings.Contains(text, "tab scope") {
		t.Fatalf("keybind bar does not advertise tab scope: %q", text)
	}
	for _, stale := range []string{"1/2/3 scope", "tab focus"} {
		if strings.Contains(text, stale) {
			t.Fatalf("stale keybind %q remains: %q", stale, text)
		}
	}
}

func commentFixture(t *testing.T) (*fakeService, *Model) {
	t.Helper()
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{Header: "@@ -1 +1 @@", NewStart: 1, Fingerprint: "fa"}}},
			{Path: "b.txt", Status: "modified", Hunks: []wire.Hunk{
				{Header: "@@ -1 +1 @@", NewStart: 1, Fingerprint: "fb1"},
				{Header: "@@ -8 +8 @@", NewStart: 8, Fingerprint: "fb2"},
			}},
		},
		Comments: []wire.Comment{
			{ID: "1", Path: "a.txt", Scope: wire.ScopeLine, StartLine: 2, EndLine: 2, Body: "line a", State: wire.StatePending},
			{ID: "2", Path: "b.txt", Scope: wire.ScopeHunk, HunkFingerprint: "fb2", StartLine: 8, EndLine: 9, Body: "hunk b", State: wire.StatePending},
			{ID: "3", Path: "b.txt", Scope: wire.ScopeFile, Body: "file b", State: wire.StatePending},
		},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{
		"a.txt": {Path: "a.txt", Lines: []wire.FileLine{{N: 1, Text: "one"}, {N: 2, Text: "two"}, {N: 3, Text: "three"}}},
		"b.txt": {Path: "b.txt", Lines: make([]wire.FileLine, 12)},
	}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	return svc, m
}

func TestCommentNavigationJumpsAcrossFilesAndWraps(t *testing.T) {
	_, m := commentFixture(t)
	m.Update(KeyMsg{Key: "]"})
	if m.State.File.Path != "a.txt" || m.State.LineCursor != 1 || !strings.Contains(m.State.Message, "1/3") {
		t.Fatalf("first ]: file=%q line=%d msg=%q", m.State.File.Path, m.State.LineCursor, m.State.Message)
	}
	m.Update(KeyMsg{Key: "]"})
	if m.State.File.Path != "b.txt" || m.State.HunkCursor != 1 || m.State.LineCursor != 7 || !m.State.CursorHeader {
		t.Fatalf("hunk comment jump: file=%q hunk=%d line=%d header=%v", m.State.File.Path, m.State.HunkCursor, m.State.LineCursor, m.State.CursorHeader)
	}
	m.Update(KeyMsg{Key: "]"})
	if m.State.File.Path != "b.txt" || m.State.LineCursor != 0 || m.State.CursorHeader {
		t.Fatalf("file comment jump: file=%q line=%d header=%v", m.State.File.Path, m.State.LineCursor, m.State.CursorHeader)
	}
	m.Update(KeyMsg{Key: "]"})
	if m.State.File.Path != "a.txt" || m.State.LineCursor != 1 || !strings.Contains(m.State.Message, "1/3") {
		t.Fatalf("wrapping ]: file=%q line=%d msg=%q", m.State.File.Path, m.State.LineCursor, m.State.Message)
	}
	m.Update(KeyMsg{Key: "["})
	if m.State.File.Path != "b.txt" || m.State.LineCursor != 0 || !strings.Contains(m.State.Message, "3/3") {
		t.Fatalf("wrapping [: file=%q line=%d msg=%q", m.State.File.Path, m.State.LineCursor, m.State.Message)
	}
}

func TestCommentNavigationShowsIndexAndScrollsTargetIntoView(t *testing.T) {
	_, m := commentFixture(t)
	m.State.Width, m.State.Height = 100, 20
	m.Update(KeyMsg{Key: "]"})
	m.Update(KeyMsg{Key: "]"})
	frame := Render(m.State)
	if !strings.Contains(frame, "comment 2/3") {
		t.Fatalf("comment index missing from footer:\n%s", frame)
	}
	plain := stripANSIForLog(frame)
	found := false
	for _, line := range strings.Split(plain, "\n") {
		if strings.Contains(line, "@@ -8 +8 @@") && strings.Contains(line, "▸") {
			found = true
		}
	}
	if !found {
		t.Fatalf("target hunk header/cursor not visible after jump:\n%s", plain)
	}
}

func searchFixture(t *testing.T) (*fakeService, *Model) {
	t.Helper()
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{
				{Header: "@@ -1 +1 @@", NewStart: 1, Fingerprint: "a1", Lines: []wire.DiffLine{{Kind: "context", OldLine: 1, NewLine: 1, Text: "ordinary line"}}},
				{Header: "@@ -10 +10 @@", NewStart: 10, Fingerprint: "a2", Lines: []wire.DiffLine{{Kind: "add", NewLine: 10, Text: "first needle here"}}},
			}},
			{Path: "b.txt", Status: "modified", Hunks: []wire.Hunk{
				{Header: "@@ -3 +3 @@", NewStart: 3, Fingerprint: "b1", Lines: []wire.DiffLine{{Kind: "context", OldLine: 3, NewLine: 3, Text: "second needle here"}}},
			}},
		},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{
		"a.txt": {Path: "a.txt", Lines: make([]wire.FileLine, 20)},
		"b.txt": {Path: "b.txt", Lines: make([]wire.FileLine, 20)},
	}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	return svc, m
}

func typeSearch(m *Model, pattern string) {
	m.Update(KeyMsg{Key: "/"})
	for _, r := range pattern {
		m.Update(KeyMsg{Key: string(r)})
	}
	m.Update(KeyMsg{Key: "enter"})
}

func TestSearchJumpsFirstMatchAcrossAllHunks(t *testing.T) {
	_, m := searchFixture(t)
	m.State.Width, m.State.Height = 100, 24
	typeSearch(m, "needle")
	if m.State.File.Path != "a.txt" || m.State.HunkCursor != 1 || m.State.LineCursor != 9 || m.State.CursorHeader {
		t.Fatalf("first match: file=%q hunk=%d line=%d header=%v", m.State.File.Path, m.State.HunkCursor, m.State.LineCursor, m.State.CursorHeader)
	}
	if !strings.Contains(m.State.Message, "match 1/2") {
		t.Fatalf("match index=%q", m.State.Message)
	}
	if !strings.Contains(Render(m.State), "@@ -10 +10 @@") {
		t.Fatal("second hunk not scrolled into view")
	}
}

func TestSearchNextAndPreviousCrossFilesAndWrap(t *testing.T) {
	_, m := searchFixture(t)
	typeSearch(m, "needle")
	m.Update(KeyMsg{Key: "n"})
	if m.State.File.Path != "b.txt" || m.State.LineCursor != 2 || !strings.Contains(m.State.Message, "2/2") {
		t.Fatalf("n across file: file=%q line=%d msg=%q", m.State.File.Path, m.State.LineCursor, m.State.Message)
	}
	m.Update(KeyMsg{Key: "n"})
	if m.State.File.Path != "a.txt" || m.State.HunkCursor != 1 || !strings.Contains(m.State.Message, "1/2") {
		t.Fatalf("n wrap: file=%q hunk=%d msg=%q", m.State.File.Path, m.State.HunkCursor, m.State.Message)
	}
	m.Update(KeyMsg{Key: "N"})
	if m.State.File.Path != "b.txt" || !strings.Contains(m.State.Message, "2/2") {
		t.Fatalf("N wrap back: file=%q msg=%q", m.State.File.Path, m.State.Message)
	}
}

func TestSearchInvalidRegexFallsBackToLiteralWithHint(t *testing.T) {
	svc, m := searchFixture(t)
	svc.view.Files[0].Hunks[1].Lines[0].Text = "func(needle"
	m.State.View = svc.view
	typeSearch(m, "func(")
	if !m.State.SearchActive || !strings.Contains(m.State.Message, "invalid regex") || !strings.Contains(m.State.Message, "1/1") {
		t.Fatalf("invalid regex fallback: active=%v msg=%q", m.State.SearchActive, m.State.Message)
	}
	if !strings.Contains(Render(m.State), "invalid regex") {
		t.Fatal("literal fallback hint missing from footer")
	}
}

func TestSearchEmptyResultAndEscapeRestoreCursor(t *testing.T) {
	_, m := searchFixture(t)
	m.State.File.Path = "b.txt"
	m.State.FileCursor = 1
	m.State.LineCursor = 5
	m.State.HunkCursor = 0
	typeSearch(m, "does-not-exist")
	if m.State.FileCursor != 1 || m.State.LineCursor != 5 || !strings.Contains(m.State.Message, "no match") {
		t.Fatalf("empty search moved cursor: file=%d line=%d msg=%q", m.State.FileCursor, m.State.LineCursor, m.State.Message)
	}
	typeSearch(m, "needle")
	if m.State.File.Path != "a.txt" {
		t.Fatal("search did not move")
	}
	m.Update(KeyMsg{Key: "esc"})
	if m.State.SearchActive || m.State.SearchQuery != "" || m.State.File.Path != "b.txt" || m.State.LineCursor != 5 {
		t.Fatalf("esc did not clear/restore: active=%v q=%q file=%q line=%d", m.State.SearchActive, m.State.SearchQuery, m.State.File.Path, m.State.LineCursor)
	}
}

func TestSearchHighlightsAllAndCurrentMatchesWithTwoTones(t *testing.T) {
	setColorProfile(true)
	t.Cleanup(func() { setColorProfile(false) })
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{
			Header: "@@ -1 +1 @@", NewStart: 1, Fingerprint: "a", Lines: []wire.DiffLine{
				{Kind: "add", NewLine: 1, Text: "needle one"},
				{Kind: "add", NewLine: 2, Text: "needle two"},
			},
		}}}},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{"a.txt": {Path: "a.txt", Lines: make([]wire.FileLine, 5)}}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.Width, m.State.Height = 120, 30
	m.State.Color = true
	typeSearch(m, "needle")
	frame := Render(m.State)
	if !strings.Contains(frame, "48;5;58m") || !strings.Contains(frame, "48;5;214m") {
		t.Fatalf("two match tones missing:\n%q", frame)
	}
}

func presentationFixture(t *testing.T) (*fakeService, *Model) {
	t.Helper()
	lines := make([]wire.FileLine, 0, 6)
	for i, text := range []string{"one", "two", "three", "four", "five", "six"} {
		lines = append(lines, wire.FileLine{N: i + 1, Text: text})
	}
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{
			Header: "@@ -1,3 +1,3 @@", OldStart: 1, NewStart: 1, Fingerprint: "a", Lines: []wire.DiffLine{
				{Kind: "context", OldLine: 1, NewLine: 1, Text: "one"},
				{Kind: "add", NewLine: 2, Text: "two"},
				{Kind: "context", OldLine: 2, NewLine: 3, Text: "three"},
			},
		}}}},
		Comments: []wire.Comment{{ID: "c", Path: "a.txt", Scope: wire.ScopeLine, Side: wire.SideNew, StartLine: 2, EndLine: 2, Body: "keep marker", State: wire.StatePending}},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{"a.txt": {Path: "a.txt", Lines: lines}}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.Width, m.State.Height = 100, 30
	return svc, m
}

func TestLayoutNoneShowsWholeFileAndKeepsCursorAndComments(t *testing.T) {
	_, m := presentationFixture(t)
	m.State.Focus = PaneContent
	m.State.LineCursor = 1
	diffFrame := Render(m.State)
	if !strings.Contains(diffFrame, "five") || !strings.Contains(diffFrame, "four") {
		t.Fatalf("stacked layout missing unchanged lines:\n%s", diffFrame)
	}
	if !strings.Contains(diffFrame, "keep marker") {
		t.Fatal("comment marker missing in the stacked layout")
	}
	m.State.Layout = LayoutNone
	if effectiveLayout(m.State) != LayoutNone || m.State.LineCursor != 1 {
		t.Fatalf("none layout: effective=%q cursor=%d", effectiveLayout(m.State), m.State.LineCursor)
	}
	fileFrame := Render(m.State)
	if !strings.Contains(fileFrame, "five") || !strings.Contains(fileFrame, "four") {
		t.Fatalf("whole-file layout missing unchanged lines:\n%s", fileFrame)
	}
	if !strings.Contains(fileFrame, "keep marker") {
		t.Fatal("comment marker did not survive the layout switch")
	}
	if strings.Contains(fileFrame, "(hunk 1/1)") {
		t.Fatal("whole-file layout still renders hunk headers")
	}
	m.State.Layout = LayoutStacked
	if !strings.Contains(Render(m.State), "(hunk 1/1)") {
		t.Fatal("stacked layout lost the hunk header")
	}
}

func TestLayoutNoneFallsBackToTheDiffForDeletedFiles(t *testing.T) {
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{{Path: "gone.txt", Status: "deleted", Hunks: []wire.Hunk{{
			Header: "@@ -1,2 +0,0 @@", OldStart: 1, NewStart: 0, Fingerprint: "a", Lines: []wire.DiffLine{
				{Kind: "del", OldLine: 1, Text: "bye one"},
				{Kind: "del", OldLine: 2, Text: "bye two"},
			},
		}}}},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{
		"gone.txt": {Path: "gone.txt", Lines: []wire.FileLine{{N: 1, Text: "bye one"}, {N: 2, Text: "bye two"}}},
	}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.Width, m.State.Height = 100, 30
	m.State.Layout = LayoutNone
	m.State.Focus = PaneContent
	frame := Render(m.State)
	if !strings.Contains(frame, "showing the old side") {
		t.Fatalf("deleted file did not fall back to the diff:\n%s", frame)
	}
	if !strings.Contains(frame, "bye two") {
		t.Fatalf("deleted file lost its old-side lines:\n%s", frame)
	}
}

func TestHunkNavigationInNoneLayoutLandsOnHunkFirstLine(t *testing.T) {
	lines := make([]wire.FileLine, 0, 20)
	for i := 1; i <= 20; i++ {
		lines = append(lines, wire.FileLine{N: i, Text: fmt.Sprintf("source-%02d", i)})
	}
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{
			{Header: "@@ -1 +1 @@", NewStart: 1, Fingerprint: "a"},
			{Header: "@@ -10 +10 @@", NewStart: 10, Fingerprint: "b"},
		}}},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{"a.txt": {Path: "a.txt", Lines: lines}}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.Layout = LayoutNone
	m.Update(KeyMsg{Key: "J"})
	if effectiveLayout(m.State) != LayoutNone || m.State.HunkCursor != 1 || m.State.LineCursor != 9 {
		t.Fatalf("hunk nav in none layout: effective=%q hunk=%d line=%d", effectiveLayout(m.State), m.State.HunkCursor, m.State.LineCursor)
	}
	m.State.Width, m.State.Height = 100, 20
	frame := Render(m.State)
	if !strings.Contains(frame, "source-10") {
		t.Fatalf("hunk first line not visible in the whole file:\n%s", frame)
	}
}

func layoutFixture(t *testing.T) (*fakeService, *Model) {
	t.Helper()
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{
			Header: "@@ -1,4 +1,5 @@", OldStart: 1, NewStart: 1, Fingerprint: "a", Lines: []wire.DiffLine{
				{Kind: "context", OldLine: 1, NewLine: 1, Text: "shared context"},
				{Kind: "del", OldLine: 2, Text: "old only"},
				{Kind: "add", NewLine: 2, Text: "new only"},
				{Kind: "add", NewLine: 3, Text: "new second"},
				{Kind: "context", OldLine: 3, NewLine: 4, Text: "trailing context"},
			},
		}}}},
	}
	lines := make([]wire.FileLine, 0, 10)
	for i := 1; i <= 10; i++ {
		lines = append(lines, wire.FileLine{N: i, Text: fmt.Sprintf("line-%d", i)})
	}
	svc := &fakeService{view: view, files: map[string]wire.File{"a.txt": {Path: "a.txt", Lines: lines}}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.Width, m.State.Height = 200, 40
	return svc, m
}

func TestLayoutCyclesStackedSplitNoneAutoAndIsShown(t *testing.T) {
	_, m := layoutFixture(t)
	if effectiveLayout(m.State) != LayoutStacked {
		t.Fatal("default layout is not stacked")
	}
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "v"})
	if m.State.Layout != LayoutSplit || effectiveLayout(m.State) != LayoutSplit {
		t.Fatalf("first v: %q", m.State.Layout)
	}
	if !strings.Contains(Render(m.State), "Split view") {
		t.Fatal("split not shown in the title bar")
	}
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "v"})
	if m.State.Layout != LayoutNone || effectiveLayout(m.State) != LayoutNone {
		t.Fatalf("second v: %q", m.State.Layout)
	}
	if frame := Render(m.State); !strings.Contains(frame, "File view") || strings.Contains(frame, "(hunk 1/1)") {
		t.Fatalf("none layout is not a whole-file view:\n%s", frame)
	}
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "v"})
	if m.State.Layout != LayoutAuto || effectiveLayout(m.State) != LayoutSplit {
		t.Fatalf("auto at 200 cols should choose split: %q/%q", m.State.Layout, effectiveLayout(m.State))
	}
	if !strings.Contains(Render(m.State), "Auto view") {
		t.Fatal("auto layout choice missing from the title bar")
	}
	m.State.Width = 100
	if effectiveLayout(m.State) != LayoutStacked {
		t.Fatal("auto did not re-evaluate to stacked at 100 cols")
	}
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "v"})
	if m.State.Layout != LayoutStacked || effectiveLayout(m.State) != LayoutStacked {
		t.Fatalf("fourth v: %q", m.State.Layout)
	}
}

func TestSplitRendersOldAndNewColumnsWithSeparator(t *testing.T) {
	_, m := layoutFixture(t)
	m.State.Layout = "split"
	d, _ := findDiff(m.State.View, "a.txt")
	rows := splitLines(m.State, d, theme{}, 100)
	var paired, second bool
	for _, r := range rows {
		if strings.Contains(r.text, "old only") && strings.Contains(r.text, "new only") && strings.Contains(r.text, "│") {
			paired = true
		}
		if strings.Contains(r.text, "new second") && strings.Contains(r.text, "│") {
			second = true
		}
	}
	if !paired || !second {
		t.Fatalf("split did not align old/new sides with a separator:\n%+v", rows)
	}
	frame := Render(m.State)
	if !strings.Contains(frame, "│") {
		t.Fatal("split separator missing from the frame")
	}
}

func TestSplitRowMappingMarksTheCorrectSourceLine(t *testing.T) {
	_, m := layoutFixture(t)
	m.State.Layout = "split"
	m.State.LineCursor = 2 // new line 3
	d, _ := findDiff(m.State.View, "a.txt")
	rows := splitLines(m.State, d, theme{}, 100)
	found := false
	for _, r := range rows {
		if r.current {
			if !strings.Contains(r.text, "new second") {
				t.Fatalf("wrong split row marked current: %q", r.text)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("current split row not marked")
	}
	m.State.LineCursor = 1 // old line 2 deletion
	rows = splitLines(m.State, d, theme{}, 100)
	found = false
	for _, r := range rows {
		if r.current && strings.Contains(r.text, "old only") {
			found = true
		}
	}
	if !found {
		t.Fatal("old-side split row not marked for a deletion")
	}
}

func TestCommentNavigationInSplitLandsOnTheRightLine(t *testing.T) {
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{Header: "@@ -1 +1 @@", NewStart: 1, Fingerprint: "a", Lines: []wire.DiffLine{{Kind: "context", OldLine: 1, NewLine: 1, Text: "alpha line"}}}}},
			{Path: "b.txt", Status: "modified", Hunks: []wire.Hunk{
				{Header: "@@ -1 +1 @@", NewStart: 1, Fingerprint: "b1", Lines: []wire.DiffLine{{Kind: "context", OldLine: 1, NewLine: 1, Text: "beta line"}}},
				{Header: "@@ -8 +8 @@", NewStart: 8, Fingerprint: "b2", Lines: []wire.DiffLine{{Kind: "context", OldLine: 8, NewLine: 8, Text: "target split line"}}},
			}},
		},
		Comments: []wire.Comment{
			{ID: "1", Path: "a.txt", Scope: wire.ScopeLine, StartLine: 1, EndLine: 1, Body: "alpha", State: wire.StatePending},
			{ID: "2", Path: "b.txt", Scope: wire.ScopeLine, StartLine: 8, EndLine: 8, Body: "target", State: wire.StatePending},
		},
	}
	lines := make([]wire.FileLine, 0, 12)
	for i := 1; i <= 12; i++ {
		lines = append(lines, wire.FileLine{N: i, Text: fmt.Sprintf("b-%d", i)})
	}
	svc := &fakeService{view: view, files: map[string]wire.File{
		"a.txt": {Path: "a.txt", Lines: []wire.FileLine{{N: 1, Text: "alpha line"}}},
		"b.txt": {Path: "b.txt", Lines: lines},
	}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.Layout = "split"
	m.State.Width, m.State.Height = 200, 40
	m.Update(KeyMsg{Key: "]"})
	m.Update(KeyMsg{Key: "]"})
	if m.State.File.Path != "b.txt" || m.State.LineCursor != 7 {
		t.Fatalf("comment jump in split: file=%q line=%d", m.State.File.Path, m.State.LineCursor)
	}
	frame := stripANSIForLog(Render(m.State))
	found := false
	for _, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, "target split line") && strings.Contains(line, "▸") {
			found = true
		}
	}
	if !found {
		t.Fatalf("split did not mark the comment's source line:\n%s", frame)
	}
}

func TestLayoutSurvivesScopeSwitchWithinTheRun(t *testing.T) {
	_, m := scopeFixture(t)
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "v"})
	if m.State.Layout != "split" {
		t.Fatal("layout not set")
	}
	m.Update(KeyMsg{Key: "tab"})
	m.Update(KeyMsg{Key: "tab"})
	if m.State.Scope != "workingtree" || m.State.Layout != "split" || effectiveLayout(m.State) != "split" {
		t.Fatalf("layout did not survive scope switch: scope=%q layout=%q", m.State.Scope, m.State.Layout)
	}
}

func agentRepliesFixture(t *testing.T) (*fakeService, *Model) {
	t.Helper()
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{
			Header: "@@ -1,4 +1,4 @@", NewStart: 1, Fingerprint: "a", Lines: []wire.DiffLine{
				{Kind: "context", OldLine: 1, NewLine: 1, Text: "one"},
				{Kind: "context", OldLine: 2, NewLine: 2, Text: "two"},
				{Kind: "context", OldLine: 3, NewLine: 3, Text: "three"},
			},
		}}}},
		Comments: []wire.Comment{
			{ID: "u", Path: "a.txt", Scope: wire.ScopeLine, Side: wire.SideNew, StartLine: 1, EndLine: 1, Body: "user-root", Author: wire.AuthorUser, State: wire.StatePending},
			{ID: "r", Path: "a.txt", Scope: wire.ScopeLine, Side: wire.SideNew, StartLine: 1, EndLine: 1, Body: "user-reply", Author: wire.AuthorUser, ParentID: "u", State: wire.StatePending},
			{ID: "ar", Path: "a.txt", Scope: wire.ScopeLine, Side: wire.SideNew, StartLine: 1, EndLine: 1, Body: "agent-reply", Author: wire.AuthorAgent, ParentID: "u", State: wire.StatePending},
			{ID: "a", Path: "a.txt", Scope: wire.ScopeLine, Side: wire.SideNew, StartLine: 2, EndLine: 2, Body: "agent-note", Author: wire.AuthorAgent, State: wire.StatePending},
		},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{"a.txt": {Path: "a.txt", Lines: []wire.FileLine{
		{N: 1, Text: "one"}, {N: 2, Text: "two"}, {N: 3, Text: "three"}, {N: 4, Text: "four"},
	}}}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.Width, m.State.Height = 140, 32
	m.State.HiddenQueue = false
	m.State.Focus = PaneQueue
	return svc, m
}

// An agent comment is a comment like any other: the toggle only decides
// whether the diff and the overlay list it, never whether it exists.
func TestAgentCommentsHiddenByDefaultAndToggledWithViewMenu(t *testing.T) {
	_, m := agentRepliesFixture(t)
	frame := stripANSIForLog(Render(m.State))
	if strings.Contains(frame, "agent-note") {
		t.Fatalf("agent comment visible by default:\n%s", frame)
	}
	if !strings.Contains(frame, "user-root") {
		t.Fatalf("user comment missing:\n%s", frame)
	}
	if !strings.Contains(frame, "Comments 4 · agent 2") {
		t.Fatalf("queue author counts missing:\n%s", frame)
	}
	if !strings.Contains(frame, "\uf070") {
		t.Fatalf("title does not show the closed eye for hidden agent replies:\n%s", frame)
	}
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "r"})
	frame = stripANSIForLog(Render(m.State))
	if !strings.Contains(frame, "agent-note") || !strings.Contains(frame, "\uf06e") {
		t.Fatalf("agent comment not shown after a:\n%s", frame)
	}
	if !strings.Contains(frame, "◆ agent") {
		t.Fatalf("agent marker missing:\n%s", frame)
	}
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "r"})
	if strings.Contains(stripANSIForLog(Render(m.State)), "agent-note") {
		t.Fatal("agent comment still visible after hiding again")
	}
}

// A reply is never a navigation stop: the thread shows how many it holds and
// space opens the conversation, the agent reply included even while hidden.
func TestThreadRepliesOpenWithSpace(t *testing.T) {
	_, m := agentRepliesFixture(t)
	frame := stripANSIForLog(Render(m.State))
	for _, hidden := range []string{"user-reply", "agent-reply"} {
		if strings.Contains(frame, hidden) {
			t.Fatalf("collapsed thread leaked %q:\n%s", hidden, frame)
		}
	}
	if !strings.Contains(frame, "↳ 2 replies · space") {
		t.Fatalf("collapsed thread does not count its replies:\n%s", frame)
	}
	m.Update(KeyMsg{Key: "space"})
	frame = stripANSIForLog(Render(m.State))
	iRoot := strings.Index(frame, "user-root")
	iUser := strings.Index(frame, "user-reply")
	iAgent := strings.Index(frame, "agent-reply")
	if !(iRoot >= 0 && iRoot < iUser && iUser < iAgent) {
		t.Fatalf("thread not grouped root -> replies:\n%s", frame)
	}
	for _, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, "user-reply") && !strings.Contains(line, "↳") {
			t.Fatalf("reply is not indented under its root: %q", line)
		}
	}
	m.Update(KeyMsg{Key: "space"})
	if strings.Contains(stripANSIForLog(Render(m.State)), "user-reply") {
		t.Fatal("space did not collapse the thread again")
	}
}

// Comment navigation walks threads. A reply never takes a stop of his own, and
// a hidden agent comment is not a stop either.
func TestCommentNavigationWalksThreadsOnly(t *testing.T) {
	_, m := agentRepliesFixture(t)
	m.Update(KeyMsg{Key: "]"})
	if m.State.QueueCursor != 0 || !strings.Contains(m.State.Message, "1/1") {
		t.Fatalf("first thread: cursor=%d msg=%q", m.State.QueueCursor, m.State.Message)
	}
	m.Update(KeyMsg{Key: "]"})
	if m.State.QueueCursor != 0 || !strings.Contains(m.State.Message, "1/1") {
		t.Fatalf("navigation left the only visible thread: cursor=%d msg=%q", m.State.QueueCursor, m.State.Message)
	}
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "r"})
	m.Update(KeyMsg{Key: "]"})
	if m.State.QueueCursor != 1 || !strings.Contains(m.State.Message, "2/2") {
		t.Fatalf("shown agent comment is not a thread stop: cursor=%d msg=%q", m.State.QueueCursor, m.State.Message)
	}
}

// Expanding a comment shows the whole conversation, replies included.
func TestExpandedCommentShowsWholeThread(t *testing.T) {
	_, m := agentRepliesFixture(t)
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "x"})
	if m.State.Expanded == nil {
		t.Fatal("x did not open the comment overlay")
	}
	frame := stripANSIForLog(Render(m.State))
	for _, want := range []string{"user-root", "user-reply", "↳ agent reply"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("thread overlay missing %q:\n%s", want, frame)
		}
	}
}
