package anchor

import (
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestReanchorTable(t *testing.T) {
	c := func(sel, before, after string) wire.Comment {
		return wire.Comment{SelectedText: sel, ContextBefore: before, ContextAfter: after}
	}
	tests := []struct {
		name    string
		comment wire.Comment
		content string
		start   int
		end     int
		ok      bool
	}{
		{"exact", c("two", "one", "three"), "one\ntwo\nthree\n", 2, 2, true},
		{"moved by insertion", c("two", "one", "three"), "zero\none\ntwo\nthree\n", 3, 3, true},
		{"edited region uses context", c("two", "one", "three"), "one\nTWO\nthree\n", 2, 2, true},
		{"deleted region", c("two", "one", "three"), "one\nthree\n", 0, 0, false},
		{"ambiguous selection", c("target", "", ""), "target\ntarget\n", 0, 0, false},
		{"ambiguous context", c("changed", "same", "tail"), "same\nchanged\ntail\nsame\nchanged\ntail\n", 0, 0, false},
		{"file level exact", c("unchanged 2", "unchanged 1", ""), "unchanged 1\nunchanged 2\n", 2, 2, true},
		{"empty selection", c("", "a", "b"), "a\nb\n", 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, e, ok := Reanchor(tt.comment, tt.content)
			if ok != tt.ok || s != tt.start || e != tt.end {
				t.Fatalf("got %d-%d ok=%v want %d-%d ok=%v", s, e, ok, tt.start, tt.end, tt.ok)
			}
		})
	}
}
