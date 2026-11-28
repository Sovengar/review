package coverage

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

const fixtureTask = `GOAL
Link a visit to its vet.

ACCEPTANCE CRITERIA
- Every visit shows its vet in the details screen.
- Clearing the vet field persists as empty.
- Export the whole appointment ledger as CSV.
- Retry the network call three times on timeout.

VERIFICATION
- go test ./...
`

func TestParseRequirementsKeepsEveryBulletAndStableIDs(t *testing.T) {
	goal, rows := ParseRequirements(fixtureTask)
	if goal != "Link a visit to its vet." {
		t.Fatalf("goal=%q", goal)
	}
	if len(rows) != 4 {
		t.Fatalf("rows=%d %+v", len(rows), rows)
	}
	_, again := ParseRequirements(fixtureTask)
	for i := range rows {
		if rows[i].ID != again[i].ID {
			t.Fatalf("id %d changed: %q vs %q", i, rows[i].ID, again[i].ID)
		}
		if !strings.HasPrefix(rows[i].ID, "r") {
			t.Fatalf("id %q lacks prefix", rows[i].ID)
		}
	}
}

func TestParseRequirementsWithoutSectionIsEmpty(t *testing.T) {
	if _, rows := ParseRequirements("GOAL\nDo a thing.\n"); len(rows) != 0 {
		t.Fatalf("rows=%+v", rows)
	}
}

func TestFixtureTwoCoveredTwoMissing(t *testing.T) {
	_, rows := ParseRequirements(fixtureTask)
	tests := []Test{
		{
			Name: "TestVisitDetailsShowVet",
			Path: "internal/visit/visit_test.go",
			Kind: "unit",
			Body: `func TestVisitDetailsShowVet(t *testing.T) {
	details := renderVisitDetails(visit)
	if details.Vet == "" {
		t.Fatal("visit details do not show the vet")
	}
}`,
		},
		{
			Name: "TestClearVetPersistsEmpty",
			Path: "internal/visit/edit_test.go",
			Kind: "unit",
			Body: `func TestClearVetPersistsEmpty(t *testing.T) {
	visit := Visit{Vet: "dr-who"}
	clearVet(&visit)
	if got := reload(visit).Vet; got != "" {
		t.Fatalf("cleared vet persisted as %q", got)
	}
}`,
		},
		{
			Name: "TestOwnerNameRenders",
			Path: "internal/owner/owner_test.go",
			Kind: "unit",
			Body: `func TestOwnerNameRenders(t *testing.T) {
	if got := renderOwner(owner); !strings.Contains(got, "Ada") {
		t.Fatal("owner name missing")
	}
}`,
		},
	}
	got := Match(rows, tests, nil)
	var covered, missing, partial int
	for _, row := range got {
		switch row.Verdict {
		case wire.VerdictCovered:
			covered++
		case wire.VerdictMissing:
			missing++
		case wire.VerdictPartial:
			partial++
		}
	}
	if covered != 2 || missing != 2 || partial != 0 {
		t.Fatalf("covered=%d partial=%d missing=%d rows=%+v", covered, partial, missing, got)
	}
	if len(got[0].Tests) == 0 || got[0].Tests[0].Name != "TestVisitDetailsShowVet" {
		t.Fatalf("row 0 lacks its covering test: %+v", got[0])
	}
	if got[0].Evidence == nil || len(got[0].Evidence) == 0 {
		t.Fatalf("row 0 lacks evidence: %+v", got[0])
	}
	for _, row := range got {
		if row.Verdict == wire.VerdictMissing && row.Gap == "" {
			t.Fatalf("missing row lacks a reason: %+v", row)
		}
	}
}

func TestMatchIsDeterministic(t *testing.T) {
	_, rows := ParseRequirements(fixtureTask)
	tests := []Test{{Name: "TestVisitDetailsShowVet", Path: "a_test.go", Body: "func TestVisitDetailsShowVet(t *testing.T) { details := renderVisitDetails(visit) }"}}
	first := Match(rows, tests, nil)
	second := Match(rows, tests, nil)
	for i := range first {
		if first[i].Verdict != second[i].Verdict || len(first[i].Tests) != len(second[i].Tests) {
			t.Fatalf("unstable at %d: %+v vs %+v", i, first[i], second[i])
		}
	}
}

func TestCoverageOfProfile(t *testing.T) {
	profile := "mode: set\na.go:1.1,2.2 3 1\nb.go:1.1,2.2 7 0\n"
	if got := CoverageOfProfile([]byte(profile)); got != "30.0% of statements" {
		t.Fatalf("got %q", got)
	}
	if got := CoverageOfProfile(nil); got != "" {
		t.Fatalf("empty profile returned %q", got)
	}
}

func TestMarkdownListsEveryRequirement(t *testing.T) {
	_, rows := ParseRequirements(fixtureTask)
	for i := range rows {
		rows[i].Verdict = wire.VerdictMissing
		rows[i].Gap = "no test"
	}
	md := Markdown(wire.CoverageReport{TaskID: "142", Rows: rows, Summary: wire.CoverageSummary{Total: 4, Missing: 4}})
	for _, row := range rows {
		if !strings.Contains(md, row.Text) {
			t.Fatalf("markdown misses %q:\n%s", row.Text, md)
		}
	}
	if !strings.Contains(md, "4 missing") {
		t.Fatalf("summary missing:\n%s", md)
	}
}

func TestParseRequirementsMarkdownHeadingAndChecklist(t *testing.T) {
	desc := `## Acceptance criteria
- [ ] The vet is optional when booking.
- [x] Editing a visit can clear the vet.
`
	_, rows := ParseRequirements(desc)
	if len(rows) != 2 {
		t.Fatalf("rows=%+v", rows)
	}
	if rows[0].Text != "The vet is optional when booking." {
		t.Fatalf("checkbox not stripped: %q", rows[0].Text)
	}
}

const fixtureFeature = `Feature: Link visit with vet
  The visit displays its vet everywhere.

  Background:
    Given a repository

  Scenario: Booking lets you choose the vet
    Given a booking form
    When the user submits without a vet
    Then the visit is stored with no vet

  Scenario Outline: Editing can clear the vet
    Given a visit with a vet
    When the user clears the field
    Then the visit is stored empty
`

func TestParseSpecReadsGherkinScenarios(t *testing.T) {
	goal, rows := ParseSpec(fixtureFeature)
	if goal != "Link visit with vet" {
		t.Fatalf("goal=%q", goal)
	}
	if len(rows) != 2 {
		t.Fatalf("rows=%+v", rows)
	}
	if rows[0].Text != "Booking lets you choose the vet" {
		t.Fatalf("scenario 0=%q", rows[0].Text)
	}
	if !strings.Contains(rows[0].Detail, "Then the visit is stored with no vet") {
		t.Fatalf("steps lost: %q", rows[0].Detail)
	}
	if rows[1].Text != "Editing can clear the vet" {
		t.Fatalf("scenario outline lost: %+v", rows[1])
	}
}

func TestParseSpecPrefersGherkinOverMarkdown(t *testing.T) {
	_, rows := ParseSpec(fixtureFeature)
	again := Match(rows, []Test{{
		Name: "TestBookingAllowsOptionalVet",
		Path: "internal/visit/visit_test.go",
		Body: "func TestBookingAllowsOptionalVet(t *testing.T) {\n\tif stored.Vet != nil {\n\t\tt.Fatal(\"visit stored with a vet\")\n\t}\n}",
	}}, nil)
	if again[0].Verdict != wire.VerdictCovered && again[0].Verdict != wire.VerdictPartial {
		t.Fatalf("scenario not matched: %+v", again[0])
	}
	if len(again[0].Evidence) == 0 {
		t.Fatalf("scenario matched without evidence: %+v", again[0])
	}
}

func TestParseSpecMarkdownFallsBackToAnyBullet(t *testing.T) {
	_, rows := ParseSpec("# Plan\n\n- Wire the pane\n- Wire the CLI\n")
	if len(rows) != 2 {
		t.Fatalf("rows=%+v", rows)
	}
}
