package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

// The c key opens a menu, it never starts a comment on its own.
func TestSubmenuListsCommentScopesAndStartsNoEditor(t *testing.T) {
	_, m := fixture(t)
	m.State.Width, m.State.Height = 100, 30
	m.State.Focus = PaneContent
	m.Update(KeyMsg{Key: "c"})
	if !m.State.SubmenuOpen || m.State.Editor {
		t.Fatalf("c should open the menu only: submenu=%v editor=%v", m.State.SubmenuOpen, m.State.Editor)
	}
	frame := stripANSIForLog(Render(m.State))
	for _, want := range []string{"Comment", "c comment line/hunk", "f comment file", "x expand comment", "esc close"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("menu missing %q:\n%s", want, frame)
		}
	}
	if text := keybindText(m.State); !strings.Contains(text, "f comment file") {
		t.Fatalf("footer does not follow the menu: %q", text)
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

func TestSubmenuClosesOnUnknownKeyAndEsc(t *testing.T) {
	svc, m := fixture(t)
	m.State.Focus = PaneContent
	for _, k := range []string{"z", "esc"} {
		m.Update(KeyMsg{Key: "c"})
		m.Update(KeyMsg{Key: k})
		if m.State.SubmenuOpen || m.State.Editor {
			t.Fatalf("%q should only close the menu: submenu=%v editor=%v", k, m.State.SubmenuOpen, m.State.Editor)
		}
	}
	if len(svc.added) != 0 {
		t.Fatalf("menu keys started a comment: %+v", svc.added)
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
