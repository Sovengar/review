package tui

import (
	"fmt"
	"strings"
	"testing"
)

func currentHunkHeaderLine(frame string) string {
	for _, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, "▸ @@") {
			return line
		}
	}
	return ""
}

func TestHunkHeaderNumbersEveryScopeHunkGloballyAndWraps(t *testing.T) {
	_, m := hunkFixture(t)
	m.State.Width, m.State.Height = 120, 40
	m.State.CursorHeader = true
	total := 0
	for _, f := range m.State.View.Files {
		total += len(f.Hunks)
	}
	if total != 5 {
		t.Fatalf("fixture total=%d want 5", total)
	}
	for i := 1; i <= total; i++ {
		header := currentHunkHeaderLine(Render(m.State))
		want := fmt.Sprintf("(hunk %d/%d)", i, total)
		if !strings.Contains(header, want) {
			t.Fatalf("hunk %d header=%q want %q", i, header, want)
		}
		m.Update(KeyMsg{Key: "J"})
	}
	header := currentHunkHeaderLine(Render(m.State))
	if !strings.Contains(header, fmt.Sprintf("(hunk 1/%d)", total)) {
		t.Fatalf("wrapped header=%q want (hunk 1/%d)", header, total)
	}
}
