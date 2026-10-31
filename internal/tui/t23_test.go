package tui

import (
	"strings"
	"testing"
)

func TestKeybindBarKeepsPrimaryContentKeysVisibleAt120And200(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneContent
	for _, cols := range []int{100, 120, 200} {
		m.State.Width, m.State.Height = cols, 40
		frame := Render(m.State)
		checkFrame(t, frame, cols, 40)
		lines := strings.Split(frame, "\n")
		bar := stripANSIForLog(strings.Join(lines[len(lines)-3:], "\n"))
		truncated := strings.Index(bar, "…")
		for _, want := range []string{"J/K", " c ", " C ", "[", "]", " p ", " O ", " x "} {
			pos := strings.Index(bar, want)
			if pos < 0 {
				t.Fatalf("%d cols: keybinds bar missing %q:\n%s", cols, want, bar)
			}
			if truncated >= 0 && pos > truncated {
				t.Fatalf("%d cols: %q rendered after the truncation point:\n%s", cols, want, bar)
			}
		}
		if cols >= 120 && !strings.Contains(bar, "J/K ctrl-↑ ctrl-↓ hunk") {
			t.Fatalf("%d cols: hunk navigation keys not fully visible:\n%s", cols, bar)
		}
	}
}
