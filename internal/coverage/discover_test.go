package coverage

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/wire"
)

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverTestsSelectsChangedPackageAndIdentifierMentions(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "pkg/a.go", "package pkg\n\nfunc Vet() string { return \"\" }\n")
	write(t, dir, "pkg/a_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestVet(t *testing.T) {\n\tif Vet() != \"\" {\n\t\tt.Fatal(\"vet\")\n\t}\n}\n")
	write(t, dir, "other/b_test.go", "package other\n\nimport \"testing\"\n\nfunc TestUsesFooVet(t *testing.T) {\n\t_ = FooVet\n}\n")
	write(t, dir, "other/c_test.go", "package other\n\nimport \"testing\"\n\nfunc TestNothing(t *testing.T) {\n}\n")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "init")

	repo, err := gitx.Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	changed := map[string]wire.FileDiff{
		"pkg/a.go": {Path: "pkg/a.go", Hunks: []wire.Hunk{{Lines: []wire.DiffLine{
			{Kind: "+", Text: "func FooVet() string { return \"x\" }"},
		}}}},
	}
	tests, err := DiscoverTests(repo, "HEAD", changed)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, tt := range tests {
		got[tt.Name] = true
		if tt.Path == "pkg/a_test.go" {
			changed := map[string]wire.FileDiff{"pkg/a.go": {Path: "pkg/a.go"}}
			if !tt.Changed && len(changed) > 0 {
				continue
			}
		}
	}
	if !got["TestVet"] {
		t.Fatalf("changed package test missing: %+v", tests)
	}
	if !got["TestUsesFooVet"] {
		t.Fatalf("identifier mention test missing: %+v", tests)
	}
	if got["TestNothing"] {
		t.Fatalf("unrelated test included: %+v", tests)
	}
}

func TestDiscoverTestsFlagsChangedTestFiles(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "pkg/a.go", "package pkg\n")
	write(t, dir, "pkg/a_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "init")
	repo, err := gitx.Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	tests, err := DiscoverTests(repo, "HEAD", map[string]wire.FileDiff{"pkg/a_test.go": {Path: "pkg/a_test.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(tests) != 1 || tests[0].Name != "TestA" || !tests[0].Changed {
		t.Fatalf("tests=%+v", tests)
	}
	if tests[0].Line != 5 {
		t.Fatalf("line=%d", tests[0].Line)
	}
}
