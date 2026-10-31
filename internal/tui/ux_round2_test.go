package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestFilesPaneListsOnlyChangedFiles(t *testing.T) {
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "src/main.go", Status: "modified", Additions: 4, Deletions: 1},
			{Path: "src/deep/nested.go", Status: "added", Additions: 9},
			{Path: "gone.txt", Status: "deleted", Deletions: 3},
			{Path: "bin.dat", Status: "modified", Binary: true},
			{Path: "big.txt", Status: "modified", TooLarge: true},
		},
	}
	svc := &fakeService{view: view, files: map[string]wire.File{}}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	frame := Render(m.State)
	for _, want := range []string{"src/", "deep/", "main.go", "nested.go", "gone.txt", "bin.dat", "big.txt", "+4 -1", "[bin]", "[large]"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("files pane missing %q:\n%s", want, frame)
		}
	}
	if strings.Contains(frame, "unchanged.txt") || strings.Contains(frame, "docs/") {
		t.Fatalf("files pane leaked the full repository tree:\n%s", frame)
	}

	empty := State{View: wire.View{}, Width: 100, Height: 30}
	if !strings.Contains(Render(empty), "(no changes)") {
		t.Fatal("empty change set must be stated explicitly")
	}
}

func TestDeletedFileOpensOldSideWithDeletedBody(t *testing.T) {
	view := wire.View{
		Refs: wire.Refs{From: "base", To: "head"},
		Files: []wire.FileDiff{
			{Path: "a.txt", Status: "modified"},
			{Path: "gone.txt", Status: "deleted", Deletions: 2},
		},
	}
	svc := &fakeService{
		view: view,
		files: map[string]wire.File{
			"gone.txt": {Path: "gone.txt", Lines: []wire.FileLine{{N: 1, Text: "old one"}, {N: 2, Text: "old two"}}},
		},
	}
	m, err := NewModel(svc, "s", "turn", "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	m.State.FileCursor = 1
	if err := m.openPath("gone.txt"); err != nil {
		t.Fatal(err)
	}
	if len(svc.calls) == 0 {
		t.Fatal("deleted file was not loaded")
	}
	last := svc.calls[len(svc.calls)-1]
	if last.ref != "base" || last.side != wire.SideOld {
		t.Fatalf("deleted file opened ref=%q side=%q, want old side at base", last.ref, last.side)
	}
	frame := Render(m.State)
	if !strings.Contains(frame, "deleted") || !strings.Contains(frame, "old one") || !strings.Contains(frame, "old side") {
		t.Fatalf("deleted body missing:\n%s", frame)
	}
}
