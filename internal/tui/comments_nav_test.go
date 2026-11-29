package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

// TestEnterOnCommentsQueueJumpsToTheComment covers the enter action of the
// comments pane: it must take the cursor to the comment under the queue cursor,
// close the overlay and give the diff the focus back.
func TestEnterOnCommentsQueueJumpsToTheComment(t *testing.T) {
	svc, m := fixture(t)
	svc.view.Comments = append(svc.view.Comments, wire.Comment{
		ID: "c2", Path: "a.txt", StartLine: 2, EndLine: 2, Body: "second", State: wire.StatePending,
	})
	m.State.Comments = svc.view.Comments
	m.State.HiddenQueue = false
	m.State.Focus = PaneQueue
	m.State.QueueCursor = 1

	if quit := m.Update(KeyMsg{Key: "enter"}); quit {
		t.Fatal("enter on the queue must not quit")
	}
	if !m.State.HiddenQueue {
		t.Fatal("enter should close the comments overlay")
	}
	if m.State.Focus != PaneContent {
		t.Fatalf("enter should focus the diff, focus=%v", m.State.Focus)
	}
	if m.State.File.Path != "a.txt" {
		t.Fatalf("enter loaded %q, want a.txt", m.State.File.Path)
	}
	if m.State.LineCursor != 1 {
		t.Fatalf("line cursor=%d, want 1 (second comment)", m.State.LineCursor)
	}
	if !strings.Contains(m.State.Message, "comment 2/2") {
		t.Fatalf("message=%q, want comment 2/2", m.State.Message)
	}
}

// TestEnterOnEmptyCommentsQueueReportsAndKeepsFocus keeps enter harmless when
// no comment is visible.
func TestEnterOnEmptyCommentsQueueReportsAndKeepsFocus(t *testing.T) {
	svc, m := fixture(t)
	svc.view.Comments = nil
	m.State.Comments = nil
	m.State.HiddenQueue = false
	m.State.Focus = PaneQueue

	if quit := m.Update(KeyMsg{Key: "enter"}); quit {
		t.Fatal("enter on an empty queue must not quit")
	}
	if m.State.Focus != PaneQueue || m.State.HiddenQueue {
		t.Fatalf("empty queue should stay open and focused: focus=%v hidden=%v", m.State.Focus, m.State.HiddenQueue)
	}
	if !strings.Contains(m.State.Message, "no comments") {
		t.Fatalf("message=%q, want a no-comments note", m.State.Message)
	}
}

// TestEscapeAbortsNeverQuits pins the esc contract: esc closes or steps back
// and only q ends the cockpit.
func TestEscapeAbortsNeverQuits(t *testing.T) {
	cases := []struct {
		name  string
		setup func(m *Model)
		check func(t *testing.T, m *Model)
	}{
		{
			name: "comments overlay",
			setup: func(m *Model) {
				m.State.HiddenQueue = false
				m.State.Focus = PaneQueue
			},
			check: func(t *testing.T, m *Model) {
				if !m.State.HiddenQueue {
					t.Fatal("esc should close the comments overlay")
				}
				if m.State.Focus == PaneQueue {
					t.Fatal("esc should leave the hidden queue alone")
				}
			},
		},
		{
			name:  "explorer focus",
			setup: func(m *Model) { m.State.HiddenFiles = false; m.State.Focus = PaneFiles },
			check: func(t *testing.T, m *Model) {
				if !m.State.HiddenFiles || m.State.Focus != PaneContent {
					t.Fatalf("esc should collapse the explorer: hidden=%v focus=%v", m.State.HiddenFiles, m.State.Focus)
				}
			},
		},
		{
			name:  "coverage overlay",
			setup: func(m *Model) { m.State.ShowCoverage = true },
			check: func(t *testing.T, m *Model) {
				if m.State.ShowCoverage {
					t.Fatal("esc should close the coverage overlay")
				}
			},
		},
		{
			name:  "nothing open",
			setup: func(m *Model) { m.State.HiddenQueue = true; m.State.Focus = PaneContent },
			check: func(t *testing.T, m *Model) {
				if !strings.Contains(m.State.Message, "q quits") {
					t.Fatalf("message=%q, want a q-quits hint", m.State.Message)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, m := fixture(t)
			m.State.HiddenQueue = true
			m.State.Focus = PaneContent
			tc.setup(m)
			if quit := m.Update(KeyMsg{Key: "esc"}); quit {
				t.Fatal("esc must never quit the cockpit")
			}
			tc.check(t, m)
		})
	}
}

// TestOnlyQQuits pins which key ends the cockpit: ctrl-c opens the commit
// picker now, so q is the only quit key.
func TestOnlyQQuits(t *testing.T) {
	_, m := fixture(t)
	if quit := m.Update(KeyMsg{Key: "q"}); !quit {
		t.Fatal("q should quit")
	}
	_, m = fixture(t)
	if quit := m.Update(KeyMsg{Key: "ctrl-c"}); quit {
		t.Fatal("ctrl-c must open the commit picker, not quit")
	}
}
