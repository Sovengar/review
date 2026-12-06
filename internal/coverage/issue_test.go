package coverage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeBinary(t *testing.T, dir, name, script string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestLoadIssueGitHubThroughGH(t *testing.T) {
	dir := t.TempDir()
	fakeBinary(t, dir, "gh", `printf '%s\n' '{"title":"Link visit with vet","body":"ACCEPTANCE CRITERIA\n- The vet is optional."}'`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	iss, err := LoadIssue("gh:37")
	if err != nil {
		t.Fatal(err)
	}
	if iss.Title != "Link visit with vet" || !strings.Contains(iss.Body, "The vet is optional") {
		t.Fatalf("issue=%+v", iss)
	}
	if iss.Source != "github:37" {
		t.Fatalf("source=%q", iss.Source)
	}
}

func TestLoadIssueGitHubPassesRepository(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "args.txt")
	fakeBinary(t, dir, "gh", `printf '%s' "$*" > `+out+`
echo '{"title":"t","body":"b"}'`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if _, err := LoadIssue("gh:acme/web#9"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "9") || !strings.Contains(string(got), "-R acme/web") {
		t.Fatalf("gh args=%q", got)
	}
}

func TestLoadIssueURLs(t *testing.T) {
	cases := []struct{ ref, provider, number, repo string }{
		{"https://github.com/acme/web/issues/12", "github", "12", "acme/web"},
		{"https://gitlab.com/acme/web/-/issues/8", "gitlab", "8", "acme/web"},
	}
	for _, tc := range cases {
		provider, number, repo, err := parseIssueRef(tc.ref)
		if err != nil {
			t.Fatalf("%s: %v", tc.ref, err)
		}
		if provider != tc.provider || number != tc.number || repo != tc.repo {
			t.Fatalf("%s -> %s %s %s", tc.ref, provider, number, repo)
		}
	}
}

func TestLoadIssueGitLabThroughGlab(t *testing.T) {
	dir := t.TempDir()
	fakeBinary(t, dir, "glab", `printf '%s\n' '{"title":"Vet","description":"ACCEPTANCE CRITERIA\n- x"}'`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	iss, err := LoadIssue("glab:4")
	if err != nil {
		t.Fatal(err)
	}
	if iss.Title != "Vet" || !strings.Contains(iss.Body, "ACCEPTANCE") {
		t.Fatalf("issue=%+v", iss)
	}
}

func TestLoadIssueCommandCoversOtherTrackers(t *testing.T) {
	iss, err := LoadIssue("cmd:printf 'ACCEPTANCE CRITERIA\\n- exported\\n'")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(iss.Body, "exported") {
		t.Fatalf("body=%q", iss.Body)
	}
}

func TestLoadIssueRejectsUnknownRefAndEmptyBody(t *testing.T) {
	if _, err := LoadIssue("jira-PROJ-1"); err == nil || !strings.Contains(err.Error(), "unsupported issue reference") {
		t.Fatalf("err=%v", err)
	}
	dir := t.TempDir()
	fakeBinary(t, dir, "gh", `echo '{"title":"t","body":""}'`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := LoadIssue("gh:1"); err == nil || !strings.Contains(err.Error(), "empty issue body") {
		t.Fatalf("err=%v", err)
	}
}
