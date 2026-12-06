package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/gitx"
)

func TestOpenEditorUsesLineFlagsAndPropagatesFailure(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "args.log")
	script := filepath.Join(dir, "nvim")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$EDITOR_LOG\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITOR", script)
	t.Setenv("EDITOR_LOG", log)
	if err := openEditor(dir, "a.txt", 7); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(log)
	if !strings.Contains(string(args), "+7") || !strings.Contains(string(args), "a.txt") {
		t.Fatalf("editor args=%q", string(args))
	}

	generic := filepath.Join(dir, "ed")
	if err := os.WriteFile(generic, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITOR", generic)
	if err := openEditor(dir, "b.txt", 3); err != nil {
		t.Fatal(err)
	}
	args, _ = os.ReadFile(log)
	if strings.Contains(string(args), "+3") || !strings.Contains(string(args), "b.txt") {
		t.Fatalf("generic editor args=%q", string(args))
	}

	failing := filepath.Join(dir, "nvim-fail")
	if err := os.WriteFile(failing, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITOR", failing)
	if err := openEditor(dir, "c.txt", 1); err == nil {
		t.Fatal("failing editor should return an error")
	}
}

func TestHelpAndUsageErrorSurface(t *testing.T) {
	var out, errb bytes.Buffer
	if code := Run([]string{"help"}, &out, &errb); code != 0 {
		t.Fatalf("help exit=%d", code)
	}
	if !strings.Contains(errb.String(), "review show") || !strings.Contains(errb.String(), "review save") || !strings.Contains(errb.String(), "Cockpit keys") {
		t.Fatalf("help text incomplete:\n%s", errb.String())
	}
	err := usage("bad %s", "thing")
	ue, ok := err.(UsageError)
	if !ok || err.Error() != "bad thing" || !errors.Is(err, ue.Unwrap()) {
		t.Fatalf("usage error=%v", err)
	}
}

func TestRunRPCAndDiffFailurePaths(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)

	old := os.Stdin
	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	os.Stdin = f
	var out, errb bytes.Buffer
	code := Run([]string{"rpc", "--stdio", "--session", "s"}, &out, &errb)
	os.Stdin = old
	if code != 0 {
		t.Fatalf("rpc exit=%d stderr=%s", code, errb.String())
	}

	out.Reset()
	errb.Reset()
	if code := Run([]string{"diff", "--scope", "turn", "--session", "s"}, &out, &errb); code != 1 {
		t.Fatalf("diff without snapshots exit=%d", code)
	}
	if out.Len() != 0 || errb.Len() == 0 {
		t.Fatalf("diff failure stdout=%q stderr=%q", out.String(), errb.String())
	}
	if code := Run([]string{"diff", "--bogus"}, &out, &errb); code != 2 {
		t.Fatalf("bad diff flag exit=%d", code)
	}
}

func TestResolveSessionEnvAndSnapshotFallback(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)
	repo, err := gitx.Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("REVIEW_SESSION", "")
	t.Setenv("PI_SESSION_ID", "")
	t.Setenv("PI_SESSION_FILE", filepath.Join(dir, "Agent Session.jsonl"))
	if got := resolveSession(repo); got != "Agent_Session" {
		t.Fatalf("session file derivation=%q", got)
	}
	t.Setenv("PI_SESSION_FILE", "")
	if got := resolveSession(repo); got != "default" {
		t.Fatalf("empty repo fallback=%q", got)
	}
	var out, errb bytes.Buffer
	if code := Run([]string{"snapshot", "--session", "recent"}, &out, &errb); code != 0 {
		t.Fatalf("snapshot exit=%d stderr=%s", code, errb.String())
	}
	if got := resolveSession(repo); got != "recent" {
		t.Fatalf("snapshot fallback=%q", got)
	}
}
