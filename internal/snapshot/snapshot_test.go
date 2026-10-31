package snapshot

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/gitx"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_NOSYSTEM=1", "HOME="+t.TempDir(),
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	git(t, dir, "add", "a.txt")
	git(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

func repo(t *testing.T, dir string) *gitx.Repo {
	t.Helper()
	r, err := gitx.Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCaptureTurnCreatesImmutableRefAndLeavesUserStateAlone(t *testing.T) {
	dir := newRepo(t)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nworktree\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "staged.txt"), []byte("staged\n"), 0o644)
	git(t, dir, "add", "staged.txt")
	indexBefore, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	headBefore := git(t, dir, "rev-parse", "HEAD")
	refsBefore := git(t, dir, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/tags")

	m, err := New(repo(t, dir), "sess1")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	if snap.Ref != "refs/review/sess1/t000001" || snap.Skipped {
		t.Fatalf("bad snapshot: %+v", snap)
	}
	got := git(t, dir, "show", snap.Ref+":a.txt")
	if got != "one\nworktree" {
		t.Fatalf("snapshot content=%q", got)
	}
	indexAfter, _ := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if !bytes.Equal(indexBefore, indexAfter) {
		t.Fatal("user index changed")
	}
	if headBefore != git(t, dir, "rev-parse", "HEAD") {
		t.Fatal("HEAD moved")
	}
	if refsBefore != git(t, dir, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/tags") {
		t.Fatal("user refs changed")
	}
	worktree, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(worktree) != "one\nworktree\n" {
		t.Fatal("worktree changed")
	}
}

func TestUnchangedTreeSkipsSnapshot(t *testing.T) {
	dir := newRepo(t)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
	m, _ := New(repo(t, dir), "sess1")
	first, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	if !second.Skipped || second.Ref != first.Ref || second.Commit != first.Commit {
		t.Fatalf("expected skip of %s, got %+v", first.Ref, second)
	}
	if got := git(t, dir, "for-each-ref", "--format=%(refname)", "refs/review/sess1/"); got != first.Ref {
		t.Fatalf("refs=%q", got)
	}
}

func TestSameTreeAndLabelIsDeterministic(t *testing.T) {
	dir := newRepo(t)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
	m, _ := New(repo(t, dir), "sess1")
	first, _ := m.CaptureTurn()
	git(t, dir, "update-ref", "-d", first.Ref)
	second, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	if second.Commit != first.Commit || second.Tree != first.Tree {
		t.Fatalf("not deterministic: first=%+v second=%+v", first, second)
	}
}

func TestCaptureWorkspaceRefAndUnbornHead(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "new.txt"), []byte("hello\n"), 0o644)
	m, _ := New(repo(t, dir), "s2")
	snap, err := m.CaptureWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if snap.Ref != "refs/review/s2/w000001" {
		t.Fatalf("ref=%s", snap.Ref)
	}
	if got := git(t, dir, "show", snap.Ref+":new.txt"); got != "hello" {
		t.Fatalf("content=%q", got)
	}
	if _, err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "HEAD").Output(); err == nil {
		t.Fatal("HEAD should still be unborn")
	}
}

func TestWorkspaceReopenUsesNewRef(t *testing.T) {
	dir := newRepo(t)
	m, _ := New(repo(t, dir), "s")
	w1, _ := m.CaptureWorkspace()
	w2, err := m.CaptureWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if w1.Ref == w2.Ref || w2.Ref != "refs/review/s/w000002" {
		t.Fatalf("w1=%s w2=%s", w1.Ref, w2.Ref)
	}
}

func TestCleanPrunesOnlyReviewRefs(t *testing.T) {
	dir := newRepo(t)
	git(t, dir, "branch", "user-branch")
	git(t, dir, "tag", "user-tag")
	m, _ := New(repo(t, dir), "s")
	_, _ = m.CaptureTurn()
	_, _ = m.CaptureWorkspace()
	leak := filepath.Join(dir, ".git", "review-index-leak")
	os.WriteFile(leak, []byte("leak"), 0o644)
	r := repo(t, dir)
	if n, err := r.PruneReviewRefs(""); err != nil || n != 2 {
		t.Fatalf("pruned=%d err=%v", n, err)
	}
	if n, err := r.PruneTempIndexes(); err != nil || n != 1 {
		t.Fatalf("temps=%d err=%v", n, err)
	}
	if got := git(t, dir, "for-each-ref", "--format=%(refname)", "refs/review/"); got != "" {
		t.Fatalf("review refs remain: %q", got)
	}
	refs := git(t, dir, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/tags")
	if !strings.Contains(refs, "refs/heads/user-branch") || !strings.Contains(refs, "refs/tags/user-tag") {
		t.Fatalf("user refs damaged: %q", refs)
	}
}
