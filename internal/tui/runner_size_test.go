package tui

import "testing"

func TestPickSizeKeepsTheSmallestTTY(t *testing.T) {
	cases := []struct {
		name  string
		sizes [][2]int
		w, h  int
	}{
		{"one tty", [][2]int{{120, 40}}, 120, 40},
		{"wrapper reports a bigger surface", [][2]int{{240, 80}, {105, 40}}, 105, 40},
		{"order does not matter", [][2]int{{105, 40}, {240, 80}}, 105, 40},
		{"unreadable fd is skipped", [][2]int{{0, 0}, {0, 40}, {120, 40}}, 120, 40},
		{"nothing to report", nil, 0, 0},
	}
	for _, c := range cases {
		w, h := pickSize(c.sizes)
		if w != c.w || h != c.h {
			t.Errorf("%s: got %dx%d want %dx%d", c.name, w, h, c.w, c.h)
		}
	}
}
