package tui

import (
	"strings"
	"testing"
)

func TestKeybindBarKeepsPrimaryContentKeysVisibleAt100AndUp(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneContent
	for _, cols := range []int{100, 120, 200} {
		m.State.Width, m.State.Height = cols, 40
		frame := Render(m.State)
		checkFrame(t, frame, cols, 40)
		lines := strings.Split(frame, "\n")
		bar := stripANSIForLog(strings.Join(footerLines(lines), "\n"))
		for _, want := range []string{"J/K", "c comment line/hunk", "C comment file", "[/] note", "p view", "E edit", "x del"} {
			if !strings.Contains(bar, want) {
				t.Fatalf("%d cols: keybinds bar missing %q:\n%s", cols, want, bar)
			}
		}
		if cols >= 120 && !strings.Contains(bar, "J/K ctrl-↑ ctrl-↓ hunk") {
			t.Fatalf("%d cols: hunk navigation keys not fully visible:\n%s", cols, bar)
		}
	}
}
