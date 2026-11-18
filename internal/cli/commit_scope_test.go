package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// commitScopeRepo builds root -> c1 (a modified) -> c2 (b added).
func commitScopeRepo(t *testing.T) (dir, root, c1, c2 string) {
	t.Helper()
	dir = t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	execGit(t, dir, "add", "a.txt")
	execGit(t, dir, "commit", "-q", "-m", "root")
	root = strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
	execGit(t, dir, "add", "a.txt")
	execGit(t, dir, "commit", "-q", "-m", "c1")
	c1 = strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b\n"), 0o644)
	execGit(t, dir, "add", "b.txt")
	execGit(t, dir, "commit", "-q", "-m", "c2")
	c2 = strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	t.Chdir(dir)
	return dir, root, c1, c2
}

func execGitCmd(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e", "GIT_CONFIG_NOSYSTEM=1", "HOME="+t.TempDir())
	return cmd
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	var out, errb bytes.Buffer
	cmd := execGitCmd(t, dir, args...)
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, errb.String())
	}
	return out.String()
}

func TestScopeCommitEmitsViewWithResolvedRefs(t *testing.T) {
	_, root, c1, _ := commitScopeRepo(t)
	var out, errb bytes.Buffer
	if code := Run([]string{"scope", "commit", "--rev", c1, "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("exit=%d out=%s err=%s", code, out.String(), errb.String())
	}
	view := decodeOneJSON(t, out.Bytes())
	if view["type"] != "view" || view["scope"] != "commit" {
		t.Fatalf("view=%v", view)
	}
	refs := view["refs"].(map[string]any)
	if refs["from"] != root || refs["to"] != c1 {
		t.Fatalf("refs=%v, want %s..%s", refs, root, c1)
	}
	files := view["files"].([]any)
	if len(files) != 1 || files[0].(map[string]any)["path"] != "a.txt" {
		t.Fatalf("files=%v", files)
	}
}

func TestScopeCommitsEmitsRangeView(t *testing.T) {
	_, root, c1, c2 := commitScopeRepo(t)
	var out, errb bytes.Buffer
	if code := Run([]string{"scope", "commits", "--from", c1, "--to", c2, "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("exit=%d out=%s err=%s", code, out.String(), errb.String())
	}
	view := decodeOneJSON(t, out.Bytes())
	if view["scope"] != "commits" {
		t.Fatalf("scope=%v", view["scope"])
	}
	refs := view["refs"].(map[string]any)
	if refs["from"] != root || refs["to"] != c2 {
		t.Fatalf("refs=%v, want %s..%s", refs, root, c2)
	}
	if files := view["files"].([]any); len(files) != 2 {
		t.Fatalf("files=%v", files)
	}
}

func TestDiffCommitScopesEmitRawPatchOnly(t *testing.T) {
	_, _, c1, _ := commitScopeRepo(t)
	var out, errb bytes.Buffer
	if code := Run([]string{"diff", "--scope", "commit", "--rev", c1}, &out, &errb); code != 0 {
		t.Fatalf("exit=%d err=%s", code, errb.String())
	}
	patch := out.String()
	if strings.HasPrefix(strings.TrimSpace(patch), "{") {
		t.Fatalf("diff emitted JSON: %s", patch)
	}
	if !strings.Contains(patch, "diff --git a/a.txt b/a.txt") || strings.Contains(patch, "b.txt") {
		t.Fatalf("commit patch is not exactly the commit diff:\n%s", patch)
	}
	out.Reset()
	if code := Run([]string{"diff", "--scope", "commits", "--from", c1, "--to", "HEAD"}, &out, &errb); code != 0 {
		t.Fatalf("range diff exit=%d err=%s", code, errb.String())
	}
	if !strings.Contains(out.String(), "b.txt") {
		t.Fatalf("range patch missing b.txt:\n%s", out.String())
	}
}

func TestBundleIdentifiesCommitRange(t *testing.T) {
	_, _, c1, c2 := commitScopeRepo(t)
	var out, errb bytes.Buffer
	if code := Run([]string{"bundle", "build", "--scope", "commits", "--from", c1, "--to", c2, "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("exit=%d out=%s err=%s", code, out.String(), errb.String())
	}
	rec := decodeOneJSON(t, out.Bytes())
	if rec["type"] != "bundle" || rec["scope"] != "commits" {
		t.Fatalf("bundle=%v", rec)
	}
	refs := rec["refs"].(map[string]any)
	if refs["to"] != c2 {
		t.Fatalf("bundle refs=%v, want to=%s", refs, c2)
	}
}

func TestCommitScopeUsageAndErrors(t *testing.T) {
	_, _, c1, _ := commitScopeRepo(t)
	cases := []struct {
		name string
		args []string
		code int
		want string
	}{
		{"missing rev", []string{"scope", "commit"}, 2, "needs --rev"},
		{"rev on turn", []string{"scope", "turn", "--rev", c1}, 2, "only apply"},
		{"missing to", []string{"scope", "commits", "--from", c1}, 2, "needs --from REV and --to REV"},
		{"unknown rev", []string{"scope", "commit", "--rev", "deadbeef", "--session", "s"}, 1, "unknown revision"},
		{"reversed range", []string{"scope", "commits", "--from", "HEAD", "--to", c1, "--session", "s"}, 1, "not an ancestor"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			code := Run(c.args, &out, &errb)
			if code != c.code {
				t.Fatalf("exit=%d want %d out=%s err=%s", code, c.code, out.String(), errb.String())
			}
			rec := decodeOneJSON(t, out.Bytes())
			if rec["type"] != "error" || !strings.Contains(rec["message"].(string), c.want) {
				t.Fatalf("rec=%v, want message containing %q", rec, c.want)
			}
		})
	}
}

func TestHelpDocumentsCommitScopes(t *testing.T) {
	var out, errb bytes.Buffer
	if code := Run([]string{"help"}, &out, &errb); code != 0 {
		t.Fatalf("exit=%d", code)
	}
	help := errb.String()
	for _, want := range []string{"review scope      commit --rev REV", "review scope      commits --from REV --to REV", "--rev REV", "inclusive"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help missing %q:\n%s", want, help)
		}
	}
}
