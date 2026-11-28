package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const coverageTaskText = `GOAL
Link a visit to its vet.

ACCEPTANCE CRITERIA
- Every visit shows its vet in the details screen.
- Clearing the vet field persists as empty.
- Export the whole ledger as CSV.
`

func coverageRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	writeFile(t, dir, "pkg/visit.go", "package pkg\n\nfunc Vet() string { return \"\" }\n")
	writeFile(t, dir, "pkg/visit_test.go", `package pkg

import "testing"

func TestVisitDetailsShowVet(t *testing.T) {
	if renderVisitDetails(visit).Vet == "" {
		t.Fatal("visit details do not show the vet")
	}
}

func TestClearVetPersistsEmpty(t *testing.T) {
	if clearVet(visit).Vet != "" {
		t.Fatal("cleared vet did not persist as empty")
	}
}
`)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	writeFile(t, dir, "pkg/visit.go", "package pkg\n\nfunc Vet() string { return \"dr\" }\n\nfunc RenderVisitDetails() string { return Vet() }\n")
	return dir
}

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCoverageCommandEmitsOneMatrixRowPerBullet(t *testing.T) {
	dir := coverageRepo(t)
	t.Chdir(dir)
	taskPath := filepath.Join(t.TempDir(), "task.md")
	if err := os.WriteFile(taskPath, []byte(coverageTaskText), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := Run([]string{"coverage", "--text-file", taskPath, "--scope", "workingtree"}, &out, &errb); code != 0 {
		t.Fatalf("exit=%d stderr=%s stdout=%s", code, errb.String(), out.String())
	}
	doc := decodeOneJSON(t, out.Bytes())
	rows, _ := doc["rows"].([]any)
	if len(rows) != 3 {
		t.Fatalf("rows=%d: %s", len(rows), out.String())
	}
	summary := doc["summary"].(map[string]any)
	if summary["total"].(float64) != 3 {
		t.Fatalf("summary=%v", summary)
	}
	verdicts := map[string]int{}
	for _, r := range rows {
		row := r.(map[string]any)
		verdicts[row["verdict"].(string)]++
		if row["evidence"] == nil {
			t.Fatalf("row lacks evidence: %v", row)
		}
	}
	if verdicts["covered"] == 0 || verdicts["missing"] == 0 {
		t.Fatalf("expected covered and missing rows, got %v: %s", verdicts, out.String())
	}
}

func TestCoverageCommandMarkdownAndNoCriteria(t *testing.T) {
	dir := coverageRepo(t)
	t.Chdir(dir)
	taskPath := filepath.Join(t.TempDir(), "task.md")
	if err := os.WriteFile(taskPath, []byte(coverageTaskText), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := Run([]string{"coverage", "--text-file", taskPath, "--scope", "workingtree", "--markdown"}, &out, &errb); code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errb.String())
	}
	if !strings.Contains(out.String(), "Requirement coverage") {
		t.Fatalf("markdown missing: %s", out.String())
	}

	empty := filepath.Join(t.TempDir(), "empty.md")
	if err := os.WriteFile(empty, []byte("GOAL\nNothing.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errb.Reset()
	code := Run([]string{"coverage", "--text-file", empty, "--scope", "workingtree"}, &out, &errb)
	if code == 0 {
		t.Fatalf("a task without acceptance criteria passed: %s", out.String())
	}
	if !strings.Contains(out.String(), "no acceptance criteria") {
		t.Fatalf("unclear message: %s", out.String())
	}
}

func TestCoverageCommandUsageErrors(t *testing.T) {
	dir := coverageRepo(t)
	t.Chdir(dir)
	var out, errb bytes.Buffer
	if code := Run([]string{"coverage"}, &out, &errb); code != 2 {
		t.Fatalf("no source accepted: exit=%d %s", code, out.String())
	}
	if code := Run([]string{"coverage", "--task", "1", "--issue", "gh:2"}, &out, &errb); code != 2 {
		t.Fatalf("two sources accepted: exit=%d %s", code, out.String())
	}
	if code := Run([]string{"coverage", "--issue", "nonsense"}, &out, &errb); code != 1 {
		t.Fatalf("bad issue ref: exit=%d %s", code, out.String())
	}
}

func TestCoverageCommandAcceptsSweWorkflowSpec(t *testing.T) {
	dir := coverageRepo(t)
	t.Chdir(dir)
	specDir := filepath.Join(t.TempDir(), "0001-feature-visit")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	feature := `Feature: Link visit with vet

  Scenario: Details show the vet
    Given a stored visit with a vet
    When the details screen renders
    Then the vet is shown

  Scenario: Export the ledger as CSV
    When the user exports the ledger
    Then a CSV file is written
`
	if err := os.WriteFile(filepath.Join(specDir, "behavior.feature"), []byte(feature), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := Run([]string{"coverage", "--spec", specDir, "--scope", "workingtree"}, &out, &errb); code != 0 {
		t.Fatalf("exit=%d stderr=%s stdout=%s", code, errb.String(), out.String())
	}
	doc := decodeOneJSON(t, out.Bytes())
	rows, _ := doc["rows"].([]any)
	if len(rows) != 2 {
		t.Fatalf("rows=%d: %s", len(rows), out.String())
	}
	if rows[0].(map[string]any)["detail"] == nil {
		t.Fatalf("scenario steps lost: %v", rows[0])
	}
	if doc["taskTitle"] != "behavior.feature" {
		t.Fatalf("title=%v", doc["taskTitle"])
	}
}

func TestCoverageCommandAcceptsExplicitRange(t *testing.T) {
	dir := coverageRepo(t)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "change")
	t.Chdir(dir)
	taskPath := filepath.Join(t.TempDir(), "task.md")
	if err := os.WriteFile(taskPath, []byte(coverageTaskText), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	code := Run([]string{"coverage", "--spec", taskPath, "--from", "HEAD~1", "--to", "HEAD", "--markdown"}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errb.String())
	}
	if !strings.Contains(out.String(), "Requirement coverage") {
		t.Fatalf("markdown missing: %s", out.String())
	}
	out.Reset()
	if code := Run([]string{"coverage", "--task", "1", "--from", "HEAD~1", "--to", "HEAD"}, &out, &errb); code != 2 {
		t.Fatalf("--from without --spec should be a usage error, exit=%d %s", code, out.String())
	}
	out.Reset()
	if code := Run([]string{"coverage", "--spec", taskPath, "--from", "HEAD~1"}, &out, &errb); code != 2 {
		t.Fatalf("--from without --to should be a usage error, exit=%d %s", code, out.String())
	}
}
