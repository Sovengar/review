package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// T26: the global actions own a right zone that is measured before the
// contextual keys and is never the part that gets truncated.
func TestKeybindBarPinsGlobalActionsAtRightEdge(t *testing.T) {
	for _, focus := range []Pane{PaneFiles, PaneContent} {
		_, m := fixture(t)
		m.State.Focus = focus
		for _, cols := range []int{80, 120, 200} {
			m.State.Width, m.State.Height = cols, 40
			frame := Render(m.State)
			checkFrame(t, frame, cols, 40)
			lines := strings.Split(frame, "\n")
			bar := stripANSIForLog(lines[len(lines)-2])
			if w := lipgloss.Width(lines[len(lines)-2]); w != cols {
				t.Fatalf("focus %v %d cols: bar width=%d want %d:\n%s", focus, cols, w, cols, bar)
			}
			if !strings.Contains(bar, "s send · q quit") {
				t.Fatalf("focus %v %d cols: global actions missing or split:\n%s", focus, cols, bar)
			}
			if !strings.HasSuffix(bar, "q quit│") {
				t.Fatalf("focus %v %d cols: global actions are not pinned to the right edge:\n%s", focus, cols, bar)
			}
			contextual := "j/k move"
			if focus == PaneContent {
				contextual = "j/k"
			}
			if !strings.Contains(bar, contextual) {
				t.Fatalf("focus %v %d cols: contextual keys missing:\n%s", focus, cols, bar)
			}
			if cols == 80 {
				if !strings.Contains(bar, "…") {
					t.Fatalf("focus %v 80 cols: contextual zone did not truncate:\n%s", focus, bar)
				}
				if strings.Index(bar, "…") > strings.Index(bar, "s send") {
					t.Fatalf("focus %v 80 cols: truncated past the global zone:\n%s", focus, bar)
				}
			}
		}
	}
}

func TestKeybindBarCollapsesToGlobalActionsWhenTooNarrow(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneContent
	m.State.Width, m.State.Height = 40, 40
	frame := Render(m.State)
	checkFrame(t, frame, 40, 40)
	lines := strings.Split(frame, "\n")
	bar := stripANSIForLog(lines[len(lines)-2])
	if !strings.Contains(bar, "s send · q quit") {
		t.Fatalf("40 cols: collapsed bar missing global actions:\n%s", bar)
	}
	if strings.Contains(bar, "j/k") || strings.Contains(bar, "hunk") {
		t.Fatalf("40 cols: contextual zone should collapse away:\n%s", bar)
	}
}
