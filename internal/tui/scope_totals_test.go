package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"reviewcli.dev/review/internal/wire"
)

// The title bar must state the size of the whole scope, not just one file, and
// it must do that for turn, session and workingtree alike.
func TestTitleBarShowsScopeTotals(t *testing.T) {
	files := []wire.FileDiff{
		{Path: "a.go", Status: "modified", Additions: 4, Deletions: 1},
		{Path: "b.go", Status: "added", Additions: 9},
		{Path: "gone.go", Status: "deleted", Deletions: 3},
	}
	for _, scope := range []string{"turn", "session", "workingtree"} {
		t.Run(scope, func(t *testing.T) {
			st := State{
				Scope:  scope,
				Width:  120,
				Height: 24,
				View:   wire.View{Scope: scope, Files: files},
			}
			first := strings.Split(ansi.Strip(Render(st)), "\n")[0]
			if !strings.Contains(first, "+13 -4") {
				t.Fatalf("title = %q, want totals +13 -4", first)
			}
		})
	}
}

// An empty scope keeps the header clean: no "+0 -0" noise.
func TestTitleBarHidesZeroTotals(t *testing.T) {
	st := State{Scope: "turn", Width: 100, Height: 20, Message: "turn scope empty · showing working tree"}
	first := strings.Split(ansi.Strip(Render(st)), "\n")[0]
	if strings.Contains(first, "+0 -0") {
		t.Fatalf("title = %q, want no zero totals", first)
	}
}
