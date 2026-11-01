package review

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/snapshot"
	"reviewcli.dev/review/internal/wire"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e", "GIT_CONFIG_NOSYSTEM=1", "HOME="+t.TempDir())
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
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "plain.txt"), []byte("unchanged 1\nunchanged 2\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

func service(t *testing.T, dir string) *Service {
	t.Helper()
	r, err := gitx.Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(r, "s")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTurnScopeDiffsPreviousAndCurrentSnapshots(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\n"), 0o644)
	cur, _ := s.Snapshots.CaptureTurn()
	view, err := s.OpenScope(snapshot.ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	if view.Refs.To != cur.Ref || !strings.HasPrefix(view.Refs.From, "refs/review/s/t") {
		t.Fatalf("refs=%+v", view.Refs)
	}
	if len(view.Files) != 1 || len(view.Files[0].Hunks) != 1 {
		t.Fatalf("files=%+v", view.Files)
	}
	h := view.Files[0].Hunks[0]
	foundAdd := false
	for _, l := range h.Lines {
		if l.Kind == "add" && l.Text == "TWO" {
			foundAdd = true
		}
	}
	if !foundAdd || h.Fingerprint == "" {
		t.Fatalf("bad hunk: %+v", h)
	}
}

func TestSessionScopeCollapsesRevertedFile(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "revert.txt"), []byte("temporary\n"), 0o644)
	_, _ = s.Snapshots.CaptureTurn()
	os.WriteFile(filepath.Join(dir, "revert.txt"), []byte("temporary\n"), 0o644)
	os.Remove(filepath.Join(dir, "revert.txt"))
	_, _ = s.Snapshots.CaptureTurn()
	view, err := s.OpenScope(snapshot.ScopeSession)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range view.Files {
		if f.Path == "revert.txt" {
			t.Fatalf("reverted file appears in session diff: %+v", view.Files)
		}
	}
}

func TestWorkingTreeScopePinsSnapshotWhileWorktreeMoves(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	view, err := s.OpenScope(snapshot.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(view.Refs.To, "refs/review/s/w") || view.Refs.From != git(t, dir, "rev-parse", "HEAD") {
		t.Fatalf("refs=%+v", view.Refs)
	}
	before, err := s.OpenFile(view.Refs.To, "a.txt", wire.SideNew)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed after open\n"), 0o644)
	after, err := s.OpenFile(view.Refs.To, "a.txt", wire.SideNew)
	if err != nil {
		t.Fatal(err)
	}
	if before.Lines[0].Text != after.Lines[0].Text {
		t.Fatalf("open review moved: before=%+v after=%+v", before.Lines, after.Lines)
	}
	reopened, err := s.OpenScope(snapshot.ScopeWorkspace)
	if err != nil {
		t.Fatalf("workspace alias: %v", err)
	}
	if reopened.Scope != snapshot.ScopeWorkspace {
		t.Fatalf("alias view scope=%q, want workspace", reopened.Scope)
	}
	if reopened.Refs.To == view.Refs.To {
		t.Fatalf("reopen reused ref %s", view.Refs.To)
	}
}

func TestTreeAndFileReadAtRefOutsideDiff(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\n"), 0o644)
	cur, _ := s.Snapshots.CaptureTurn()
	tree, err := s.ListTree(cur.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Entries) != 2 {
		t.Fatalf("tree=%+v", tree)
	}
	f, err := s.OpenFile(cur.Ref, "plain.txt", wire.SideNew)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Lines) != 2 || f.Lines[1].N != 2 || f.Lines[1].Text != "unchanged 2" {
		t.Fatalf("file=%+v", f)
	}
}
