package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestRepoRelativePathIsConsistentAcrossHeadersQueueAndTree(t *testing.T) {
	view := wire.View{
		Scope: "turn", Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{{
			Path: "pkg/b.go", Status: "modified", Additions: 1, Deletions: 1,
			Hunks: []wire.Hunk{{
				Header: "@@ -1,5 +1,5 @@", OldStart: 1, NewStart: 1, Fingerprint: "b1",
				Lines: []wire.DiffLine{{Kind: "context", OldLine: 1, NewLine: 1, Text: "package pkg"}},
			}},
		}},
		Comments: []wire.Comment{{ID: "c1", Path: "pkg/b.go", Scope: wire.ScopeLine, StartLine: 2, EndLine: 2, Body: "note", State: wire.StatePending}},
	}
	s := State{
		Scope: "turn", Session: "s", View: view,
		Tree:     wire.Tree{Ref: "head", Entries: []wire.TreeEntry{{Path: "pkg/b.go", Kind: "file"}}},
		File:     wire.File{Path: "pkg/b.go", Lines: []wire.FileLine{{N: 1, Text: "package pkg"}}},
		Comments: view.Comments, Focus: PaneContent,
		Width: 120, Height: 40,
	}
	frame := Render(s)
	checkFrame(t, frame, 120, 40)
	var contentHeader, queueRow string
	for _, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, "╭─") && strings.Contains(line, "pkg/b.go") {
			contentHeader = line
		}
		if strings.Contains(line, "pkg/b.go:2") {
			queueRow = line
		}
	}
	if !strings.Contains(contentHeader, "pkg/b.go") {
		t.Fatalf("content header does not use the repo-relative path:\n%s", frame)
	}
	if !strings.Contains(queueRow, "pkg/b.go") {
		t.Fatalf("queue row does not use the repo-relative path:\n%s", frame)
	}
	// The tree shows the directory chain in its own rows, so the file row
	// carries only the base name instead of repeating the whole path.
	filesW, _ := paneWidths(120, true, true)
	foundBase, foundFull := false, false
	for _, line := range strings.Split(frame, "\n") {
		if len(line) <= filesW {
			continue
		}
		if strings.Contains(line[:filesW], "b.go") {
			foundBase = true
		}
		if strings.Contains(line[:filesW], "pkg/b.go") {
			foundFull = true
		}
	}
	if !foundBase {
		t.Fatalf("file tree does not show the file base name:\n%s", frame)
	}
	if foundFull {
		t.Fatalf("file tree repeats the directory path in the file row:\n%s", frame)
	}
}
