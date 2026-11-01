package tui

import (
	"fmt"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func benchmarkNavigationState(lines int) State {
	file := make([]wire.FileLine, 0, lines)
	hunks := make([]wire.Hunk, 0, 4)
	for i := 1; i <= lines; i++ {
		file = append(file, wire.FileLine{N: i, Text: fmt.Sprintf("func line%d() { return %d }", i, i)})
	}
	for h := 0; h < 4; h++ {
		start := 1 + h*lines/4
		hunks = append(hunks, wire.Hunk{
			Header: fmt.Sprintf("@@ -%d,2 +%d,3 @@", start, start), OldStart: start, NewStart: start,
			Fingerprint: fmt.Sprintf("h%d", h),
			Lines: []wire.DiffLine{
				{Kind: "context", OldLine: start, NewLine: start, Text: fmt.Sprintf("func line%d() { return %d }", start, start)},
				{Kind: "add", NewLine: start + 1, Text: "added"},
				{Kind: "context", OldLine: start + 1, NewLine: start + 2, Text: "context"},
			},
		})
	}
	return State{
		Scope: "turn", Color: true, Width: 160, Height: 50, Focus: PaneContent,
		View: wire.View{Files: []wire.FileDiff{{Path: "a.go", Status: "modified", Hunks: hunks}}},
		File: wire.File{Path: "a.go", Language: "Go", Lines: file},
	}
}

func BenchmarkRenderNavigation500Lines(b *testing.B) {
	s := benchmarkNavigationState(500)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s.LineCursor = i % 500
		_ = Render(s)
	}
}
