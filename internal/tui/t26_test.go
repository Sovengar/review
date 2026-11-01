package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// T26 (superseded by UX round 4): the bar wraps below instead of truncating all
// contextual keys away, with at most seven entries per row.
func TestKeybindBarWrapsAtSevenEntriesPerRow(t *testing.T) {
	for _, focus := range []Pane{PaneFiles, PaneContent, PaneQueue} {
		_, m := fixture(t)
		m.State.Focus = focus
		for _, cols := range []int{80, 120, 200} {
			m.State.Width, m.State.Height = cols, 40
			frame := Render(m.State)
			checkFrame(t, frame, cols, 40)
			lines := strings.Split(frame, "\n")
			bar := footerLines(lines)
			if len(bar) < 3 {
				t.Fatalf("focus %v %d cols: keybinds bar too short:\n%s", focus, cols, strings.Join(bar, "\n"))
			}
			for _, row := range bar[1 : len(bar)-1] {
				if w := lipgloss.Width(row); w > cols {
					t.Fatalf("focus %v %d cols: bar row width=%d want <=%d", focus, cols, w, cols)
				}
				if n := strings.Count(row, " · ") + 1; n > maxKeybindsPerRow {
					t.Fatalf("focus %v %d cols: %d entries in one row (max %d):\n%s", focus, cols, n, maxKeybindsPerRow, row)
				}
			}
			plain := stripANSIForLog(strings.Join(bar, "\n"))
			if !strings.Contains(plain, "s send") || !strings.Contains(plain, "q quit") {
				t.Fatalf("focus %v %d cols: global actions missing:\n%s", focus, cols, plain)
			}
		}
	}
}

func TestKeybindBarColoursKeysNotDescriptions(t *testing.T) {
	setColorProfile(true)
	t.Cleanup(func() { setColorProfile(false) })
	_, m := fixture(t)
	m.State.Focus = PaneContent
	m.State.Color = true
	m.State.Width, m.State.Height = 200, 40
	frame := Render(m.State)
	if !strings.Contains(frame, "\x1b[1;38;5;"+cActive+"mj/k") {
		t.Fatalf("key is not painted with the theme accent colour:\n%q", frame)
	}
	if !strings.Contains(frame, "\x1b[38;5;"+cDim+"mline") {
		t.Fatalf("description is not painted with the dim theme colour:\n%q", frame)
	}
}

func footerLines(lines []string) []string {
	start := -1
	for i, line := range lines {
		if strings.Contains(line, "╭─ Keys") {
			start = i
		}
	}
	if start < 0 {
		return nil
	}
	return lines[start:]
}
