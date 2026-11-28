package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func apiState(contracts []wire.APIContract, path string) State {
	view := wire.View{
		Scope:        "turn",
		Refs:         wire.Refs{From: "a", To: "b"},
		Files:        []wire.FileDiff{{Path: path, Status: "modified", Additions: 1, Deletions: 1}},
		APIContracts: contracts,
	}
	return State{
		Scope:  "turn",
		View:   view,
		Tree:   wire.Tree{Entries: []wire.TreeEntry{{Path: path, Kind: "file"}}},
		File:   wire.File{Path: path, Lines: []wire.FileLine{{N: 1, Text: "openapi: 3.0.3"}}},
		Width:  120,
		Height: 30,
		Color:  false,
		// The queue overlay covers the body when visible; these tests assert
		// on the panes underneath.
		HiddenQueue: true,
	}
}

func breakingContract(path string) wire.APIContract {
	return wire.APIContract{
		Path: path,
		Breaking: []wire.APIChange{
			{Kind: wire.APIKindBreaking, ID: "api-path-removed", Text: "path removed", Path: "/widgets/{id}", Method: "get", Pointer: "/paths/~1widgets~1{id}/get"},
			{Kind: wire.APIKindBreaking, ID: "color became required", Text: "color became required", Pointer: "/components/schemas/NewWidget"},
		},
		NonBreaking: []wire.APIChange{
			{Kind: wire.APIKindNonBreaking, ID: "api-path-added", Text: "path added"},
		},
	}
}

func TestExplorerShowsAPIBreakingBadge(t *testing.T) {
	s := apiState([]wire.APIContract{breakingContract("api/openapi.yaml")}, "api/openapi.yaml")
	frame := Render(s)
	checkFrame(t, frame, s.Width, s.Height)
	if !strings.Contains(frame, "[!2]") {
		t.Fatalf("breaking badge missing:\n%s", frame)
	}
}

func TestExplorerShowsAdditiveBadge(t *testing.T) {
	c := wire.APIContract{Path: "api/openapi.yaml", NonBreaking: []wire.APIChange{{ID: "api-path-added", Text: "added"}}}
	frame := Render(apiState([]wire.APIContract{c}, "api/openapi.yaml"))
	if !strings.Contains(frame, "[+1]") {
		t.Fatalf("additive badge missing:\n%s", frame)
	}
	if strings.Contains(frame, "[!") {
		t.Fatalf("additive change must not look breaking:\n%s", frame)
	}
}

func TestContentPaneListsBreakingEntriesWithPointer(t *testing.T) {
	s := apiState([]wire.APIContract{breakingContract("api/openapi.yaml")}, "api/openapi.yaml")
	frame := Render(s)
	for _, want := range []string{
		"API contract  2 breaking · 1 non-breaking",
		"/paths/~1widgets~1{id}/get",
		"path removed",
		"color became required",
	} {
		if !strings.Contains(frame, want) {
			t.Fatalf("content pane misses %q:\n%s", want, frame)
		}
	}
	// One detail block, not a modal: the frame still owns every row.
	checkFrame(t, frame, s.Width, s.Height)
}

func TestAPIErrorRendersAsOneActionableLine(t *testing.T) {
	c := wire.APIContract{Path: "api/openapi.yaml", Err: "cannot parse api/openapi.yaml at the new ref: bad yaml"}
	s := apiState([]wire.APIContract{c}, "api/openapi.yaml")
	frame := Render(s)
	if !strings.Contains(frame, "cannot parse api/openapi.yaml at the new ref") {
		t.Fatalf("error line missing:\n%s", frame)
	}
	if !strings.Contains(frame, "[?]") {
		t.Fatalf("error badge missing:\n%s", frame)
	}
	checkFrame(t, frame, s.Width, s.Height)
}

func TestNoSpecMeansNoAPINoise(t *testing.T) {
	frame := Render(apiState(nil, "api/openapi.yaml"))
	if strings.Contains(frame, "API contract") || strings.Contains(frame, "[!") && strings.Contains(frame, "[+") {
		t.Fatalf("no contract must render no API text:\n%s", frame)
	}
}

func TestAPIBlockAppearsOnlyForTheAffectedFile(t *testing.T) {
	s := apiState([]wire.APIContract{breakingContract("api/openapi.yaml")}, "src/main.go")
	s.View.Files = append(s.View.Files, wire.FileDiff{Path: "api/openapi.yaml", Status: "modified"})
	frame := Render(s)
	if strings.Contains(frame, "API contract  2 breaking") {
		t.Fatalf("detail block leaked onto an unrelated file:\n%s", frame)
	}
	if !strings.Contains(frame, "[!2]") {
		t.Fatalf("badge belongs to the spec file and must stay:\n%s", frame)
	}
}

func TestAPIDetailCapsLongBreakingLists(t *testing.T) {
	c := wire.APIContract{Path: "api/openapi.yaml"}
	for i := 0; i < 10; i++ {
		c.Breaking = append(c.Breaking, wire.APIChange{ID: "rule", Text: "entry", Pointer: "/paths/x"})
	}
	s := apiState([]wire.APIContract{c}, "api/openapi.yaml")
	frame := Render(s)
	if !strings.Contains(frame, "… 4 more breaking") {
		t.Fatalf("long lists must cap with a remainder line:\n%s", frame)
	}
	checkFrame(t, frame, s.Width, s.Height)
}
