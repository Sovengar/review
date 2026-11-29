package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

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
