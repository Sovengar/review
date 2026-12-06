package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

// contentFooter returns the bottom border of the diff pane, where the file
// comment badge and its position live.
func contentFooter(t *testing.T, s State) string {
	t.Helper()
	for _, line := range strings.Split(stripANSIForLog(Render(s)), "\n") {
		if strings.Contains(line, "Total comments") {
			return line
		}
	}
	t.Fatal("content pane footer not found")
	return ""
}

// footerBox returns the keybinds section of a frame, one string per row.
func footerBox(t *testing.T, s State) string {
	t.Helper()
	lines := strings.Split(Render(s), "\n")
	return stripANSIForLog(strings.Join(footerLines(lines), "\n"))
}

// The c menu lives inside the keybinds section; it never covers the diff.
func TestSubmenuRendersInsideKeybindsSection(t *testing.T) {
	_, m := fixture(t)
	m.State.Width, m.State.Height = 120, 30
	m.State.Focus = PaneContent
	before := strings.Split(Render(m.State), "\n")
	m.Update(KeyMsg{Key: "c"})
	if !m.State.SubmenuOpen || m.State.Editor {
		t.Fatalf("c should only arm the menu: submenu=%v editor=%v", m.State.SubmenuOpen, m.State.Editor)
	}
	after := strings.Split(Render(m.State), "\n")
	if len(before) != len(after) {
		t.Fatalf("the menu changed the frame height: %d -> %d", len(before), len(after))
	}
	// The top of the body is the same: nothing is drawn over the diff.
	for i := 1; i < 10; i++ {
		if before[i] != after[i] {
			t.Fatalf("the menu changed body row %d:\n%s", i, after[i])
		}
	}
	bar := footerBox(t, m.State)
	for _, want := range []string{"Keys · Comment menu", "c line/hunk", "f file", "x expand", "esc cancel"} {
		if !strings.Contains(bar, want) {
			t.Fatalf("keybinds section missing %q:\n%s", want, bar)
		}
	}
}

// From the explorer c means one thing: comment the whole file.
func TestExplorerCTakesAFileCommentWithoutMenu(t *testing.T) {
	svc, m := fixture(t)
	m.State.Focus = PaneFiles
	m.Update(KeyMsg{Key: "c"})
	if m.State.SubmenuOpen || !m.State.Editor {
		t.Fatalf("explorer c should open the editor at once: submenu=%v editor=%v", m.State.SubmenuOpen, m.State.Editor)
	}
	for _, r := range "whole" {
		m.Update(KeyMsg{Key: string(r)})
	}
	m.Update(KeyMsg{Key: "enter"})
	if len(svc.added) != 1 || svc.added[0].Scope != wire.ScopeFile {
		t.Fatalf("explorer c should take a file comment: %+v", svc.added)
	}
}

func TestSubmenuKeysPickTheCommentScope(t *testing.T) {
	svc, m := fixture(t)
	m.State.Focus = PaneContent
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "c"})
	if !m.State.Editor || m.State.SubmenuOpen {
		t.Fatalf("c then c should open the line editor: editor=%v submenu=%v", m.State.Editor, m.State.SubmenuOpen)
	}
	m.Update(KeyMsg{Key: "esc"})

	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "f"})
	for _, r := range "whole" {
		m.Update(KeyMsg{Key: string(r)})
	}
	m.Update(KeyMsg{Key: "enter"})
	if len(svc.added) != 1 || svc.added[0].Scope != wire.ScopeFile {
		t.Fatalf("f should take a file comment: %+v", svc.added)
	}
}

// esc cancels the menu; any other key cancels it and keeps its own meaning.
func TestSubmenuCancelKeepsTheNextKeyWorking(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneContent
	m.State.LineCursor = 0
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "esc"})
	if m.State.SubmenuOpen || m.State.Editor {
		t.Fatalf("esc should only cancel: submenu=%v editor=%v", m.State.SubmenuOpen, m.State.Editor)
	}

	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "j"})
	if m.State.SubmenuOpen {
		t.Fatal("a key outside the menu should cancel it")
	}
	if m.State.LineCursor != 1 {
		t.Fatalf("the cancelling key did not run its own action: line=%d", m.State.LineCursor)
	}

	m.Update(KeyMsg{Key: "c"})
	if !m.Update(KeyMsg{Key: "q"}) {
		t.Fatal("q should still quit after cancelling the menu")
	}
}

// x in the menu opens the full body of the comment under the cursor.
func TestSubmenuExpandsCommentBodyAndEscClosesIt(t *testing.T) {
	svc, m := fixture(t)
	m.State.Width, m.State.Height = 100, 30
	m.State.Focus = PaneContent
	m.State.LineCursor = 0
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "x"})
	if m.State.Expanded == nil || m.State.Expanded.ID != "c1" {
		t.Fatalf("x did not expand the comment at the cursor: %+v", m.State.Expanded)
	}
	frame := stripANSIForLog(Render(m.State))
	for _, want := range []string{"[pending]", "queued note", "a.txt:1"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("expanded view missing %q:\n%s", want, frame)
		}
	}
	if len(svc.added) != 0 {
		t.Fatalf("expand started a comment: %+v", svc.added)
	}
	checkFrame(t, Render(m.State), 100, 30)
	m.Update(KeyMsg{Key: "esc"})
	if m.State.Expanded != nil {
		t.Fatal("esc should close the expanded view")
	}
}

func TestExpandWithoutCommentReportsInFooter(t *testing.T) {
	svc, m := fixture(t)
	svc.view.Comments = nil
	m.State.Comments = nil
	m.State.Focus = PaneContent
	// c starts a file comment from the explorer, so the expand key only
	// reaches the menu from the diff.
	m.State.Focus = PaneContent
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "x"})
	if m.State.Expanded != nil {
		t.Fatalf("expanded without a comment: %+v", m.State.Expanded)
	}
	if !strings.Contains(m.State.Message, "no comment") {
		t.Fatalf("message=%q", m.State.Message)
	}
}

// C toggles the comments overlay; Q no longer does anything.
func TestCIsTheCommentsOverlayAndQIsUnbound(t *testing.T) {
	_, m := fixture(t)
	m.State.HiddenQueue = true
	m.Update(KeyMsg{Key: "Q"})
	if !m.State.HiddenQueue {
		t.Fatal("Q should no longer open the comments overlay")
	}
	m.Update(KeyMsg{Key: "C"})
	if m.State.HiddenQueue || m.State.Focus != PaneQueue {
		t.Fatalf("C should open the overlay: hidden=%v focus=%v", m.State.HiddenQueue, m.State.Focus)
	}
	m.Update(KeyMsg{Key: "C"})
	if !m.State.HiddenQueue {
		t.Fatal("C should close the overlay again")
	}
}

// The explorer and the queue both answer to c, so both bars must say so.
func TestCommentKeyAppearsInEveryPaneBar(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneFiles
	if text := keybindText(m.State); !strings.Contains(text, "c comment file") {
		t.Fatalf("explorer bar missing c: %q", text)
	}
	m.State.Focus = PaneQueue
	if text := keybindText(m.State); !strings.Contains(text, "c comment") {
		t.Fatalf("queue bar missing c: %q", text)
	}
}

// Several file-level comments: one overlay lists them all and folds each.
func TestExpandedOverlayListsEveryFileComment(t *testing.T) {
	view := wire.View{
		Scope: "turn", Refs: wire.Refs{From: "fromref", To: "toref"},
		Files: []wire.FileDiff{{Path: "a.txt", Status: "modified", Hunks: []wire.Hunk{{Header: "@@ -1 +1 @@", Lines: []wire.DiffLine{{Kind: "add", Text: "new"}}}}}},
		Comments: []wire.Comment{
			{ID: "f1", Path: "a.txt", Scope: wire.ScopeFile, Body: "first note", State: wire.StatePending},
			{ID: "f2", Path: "a.txt", Scope: wire.ScopeFile, Body: "second note", State: wire.StatePending},
			{ID: "f3", Path: "a.txt", Scope: wire.ScopeFile, Body: "third note", State: wire.StatePending},
		},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{
		"a.txt": {Path: "a.txt", Ref: "toref", Lines: []wire.FileLine{{N: 1, Text: "one"}}},
	}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.Width, m.State.Height = 120, 34
	m.State.Focus = PaneContent

	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "x"})
	if m.State.Expanded == nil || len(m.State.ExpandedGroup) != 3 {
		t.Fatalf("x should open the whole file-comment list: %+v", m.State.ExpandedGroup)
	}
	frame := stripANSIForLog(Render(m.State))
	for _, want := range []string{"Comments · 3", "first note", "second note", "third note"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("overlay missing %q:\n%s", want, frame)
		}
	}
	if !strings.Contains(contentFooter(t, m.State), "1/3") {
		t.Fatalf("footer lost the position:\n%s", contentFooter(t, m.State))
	}

	// j/k move the overlay cursor, which the footer follows.
	m.Update(KeyMsg{Key: "j"})
	m.Update(KeyMsg{Key: "j"})
	if m.State.ExpandedCursor != 2 {
		t.Fatalf("cursor=%d", m.State.ExpandedCursor)
	}
	if !strings.Contains(contentFooter(t, m.State), "3/3") {
		t.Fatalf("footer does not follow the overlay cursor:\n%s", contentFooter(t, m.State))
	}

	// space unfolds the entry under the cursor; the folded one is still listed.
	m.Update(KeyMsg{Key: " "})
	if !m.State.ExpandedOpen["f3"] {
		t.Fatalf("space did not unfold the entry under the cursor: %v", m.State.ExpandedOpen)
	}
	frame = stripANSIForLog(Render(m.State))
	if !strings.Contains(frame, "third note") || !strings.Contains(frame, "first note") {
		t.Fatalf("fold lost an entry:\n%s", frame)
	}
	m.Update(KeyMsg{Key: " "})
	if m.State.ExpandedOpen["f3"] {
		t.Fatal("a second space should fold the entry again")
	}
}

// A key outside the overlay closes it and keeps its own meaning.
func TestOverlayCancelKeepsTheNextKeyWorking(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneContent
	m.State.LineCursor = 0
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "x"})
	if m.State.Expanded == nil {
		t.Fatal("x did not open the overlay")
	}
	m.Update(KeyMsg{Key: "G"})
	if m.State.Expanded != nil {
		t.Fatal("a key outside the overlay should close it")
	}
	if m.State.LineCursor != 1 {
		t.Fatalf("the closing key did not run its own action: line=%d", m.State.LineCursor)
	}
}

// v opens the view menu: it lists the layout and the reply visibility instead
// of guessing which one the reviewer wants.
func TestViewSubmenuListsLayoutAndReplies(t *testing.T) {
	_, m := fixture(t)
	m.State.Width, m.State.Height = 120, 30
	m.State.Focus = PaneContent
	before := strings.Split(Render(m.State), "\n")
	m.Update(KeyMsg{Key: "v"})
	if !m.State.SubmenuOpen || m.State.SubmenuKind != SubmenuView || m.State.Editor {
		t.Fatalf("v should only arm the view menu: submenu=%v kind=%q", m.State.SubmenuOpen, m.State.SubmenuKind)
	}
	if m.State.Layout != "" {
		t.Fatalf("v alone changed the layout: %q", m.State.Layout)
	}
	after := strings.Split(Render(m.State), "\n")
	if len(before) != len(after) {
		t.Fatalf("the menu changed the frame height: %d -> %d", len(before), len(after))
	}
	bar := footerBox(t, m.State)
	for _, want := range []string{"Keys · Visuals", "v layout config", "r reply visibility", "esc cancel"} {
		if !strings.Contains(bar, want) {
			t.Fatalf("keybinds section missing %q:\n%s", want, bar)
		}
	}
}

// vv cycles the layout and vr toggles the agent replies; neither is bound to a
// bare key any more.
func TestViewSubmenuKeysRunLayoutAndReplies(t *testing.T) {
	svc, m := repliesFixture(t, false)
	m.State.Focus = PaneContent
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "v"})
	if m.State.SubmenuOpen || m.State.Layout != LayoutSplit {
		t.Fatalf("vv should cycle the layout: submenu=%v layout=%q", m.State.SubmenuOpen, m.State.Layout)
	}
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "r"})
	if m.State.SubmenuOpen || !m.State.AgentReplies || !svc.on {
		t.Fatalf("vr should show and save the agent replies: submenu=%v replies=%v saved=%v", m.State.SubmenuOpen, m.State.AgentReplies, svc.saved)
	}
	// A key outside the menu cancels it and keeps its own meaning.
	m.Update(KeyMsg{Key: "v"})
	m.Update(KeyMsg{Key: "j"})
	if m.State.SubmenuOpen {
		t.Fatal("a key outside the view menu should cancel it")
	}
	if m.State.Layout != LayoutSplit {
		t.Fatalf("the cancelling key changed the layout: %q", m.State.Layout)
	}
	// a is no longer bound.
	replies := m.State.AgentReplies
	m.Update(KeyMsg{Key: "a"})
	if m.State.AgentReplies != replies || m.State.SubmenuOpen {
		t.Fatalf("a should no longer toggle the replies: replies=%v submenu=%v", m.State.AgentReplies, m.State.SubmenuOpen)
	}
}
