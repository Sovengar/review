package tui

import (
	"testing"

	"reviewcli.dev/review/internal/wire"
)

// A directory chain that only leads to another directory collapses into one
// row, so "internal" + indented "ui/" becomes "internal/ui".
func TestTreeCollapsesSingleChildDirectoryChain(t *testing.T) {
	rows := flattenTree(buildTree([]wire.TreeEntry{{Path: "internal/ui/x.go", Kind: "file"}}))
	if len(rows) != 2 {
		t.Fatalf("rows=%d: %+v", len(rows), rows)
	}
	if !rows[0].dir || rows[0].label != "internal/ui/" || rows[0].depth != 0 {
		t.Fatalf("unexpected collapsed dir row: %+v", rows[0])
	}
	if rows[1].label != "x.go" || rows[1].depth != 1 {
		t.Fatalf("unexpected file row: %+v", rows[1])
	}
}

// A branch with a sibling keeps both directory rows.
func TestTreeKeepsBranchingDirectories(t *testing.T) {
	rows := flattenTree(buildTree([]wire.TreeEntry{
		{Path: "internal/ui/x.go", Kind: "file"},
		{Path: "internal/cli/y.go", Kind: "file"},
	}))
	if len(rows) != 5 || rows[0].label != "internal/" || rows[1].label != "cli/" || rows[2].label != "y.go" {
		t.Fatalf("unexpected rows: %+v", rows)
	}
}

// Arrow keys follow the tree order, so a file whose git path sorts first but
// renders last (README.md next to directories) is reachable by moving down.
func TestFilesNavigationFollowsTreeOrder(t *testing.T) {
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "README.md", Status: "modified"},
			{Path: "internal/ui/x.go", Status: "modified"},
		},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.View = view
	m.State.Focus = PaneFiles
	m.State.FileCursor = 0

	m.Update(KeyMsg{Key: "up"})
	if m.State.FileCursor != 1 {
		t.Fatalf("up did not move to the top tree row: cursor=%d", m.State.FileCursor)
	}
	m.Update(KeyMsg{Key: "down"})
	if m.State.FileCursor != 0 {
		t.Fatalf("down did not reach the bottom tree row: cursor=%d", m.State.FileCursor)
	}
}
