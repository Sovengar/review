package snapshot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/gitx"
)

// commitRepo builds: root -> c1 (a changed) -> m1 (b added) -> merge of side
// (s added) and m1. c1 is also the base of the side branch.
func commitRepo(t *testing.T) (dir, root, c1, m1, s1, merge string) {
	t.Helper()
	dir = newRepo(t)
	root = git(t, dir, "rev-parse", "HEAD")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
	git(t, dir, "add", "a.txt")
	git(t, dir, "commit", "-q", "-m", "c1")
	c1 = git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "branch", "side", c1)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b\n"), 0o644)
	git(t, dir, "add", "b.txt")
	git(t, dir, "commit", "-q", "-m", "m1")
	m1 = git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", "side")
	os.WriteFile(filepath.Join(dir, "s.txt"), []byte("s\n"), 0o644)
	git(t, dir, "add", "s.txt")
	git(t, dir, "commit", "-q", "-m", "s1")
	s1 = git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", "main")
	git(t, dir, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	merge = git(t, dir, "rev-parse", "HEAD")
	return dir, root, c1, m1, s1, merge
}

func filePaths(t *testing.T, r *gitx.Repo, refs interface{ Get() (string, string) }) []string {
	t.Helper()
	from, to := refs.Get()
	files, err := r.DiffFiles(from, to)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Path+":"+f.Status)
	}
	return out
}

type refPair struct{ from, to string }

func (p refPair) Get() (string, string) { return p.from, p.to }

func TestRootCommitDiffsAgainstEmptyTree(t *testing.T) {
	dir, root, _, _, _, _ := commitRepo(t)
	m, err := New(repo(t, dir), "s")
	if err != nil {
		t.Fatal(err)
	}
	refs, err := m.ResolveScopeSpec(Scope{Kind: ScopeCommit, Rev: root})
	if err != nil {
		t.Fatal(err)
	}
	if refs.From != gitx.EmptyTree || refs.To != root {
		t.Fatalf("root refs=%+v", refs)
	}
	got := filePaths(t, m.Repo, refPair{refs.From, refs.To})
	if strings.Join(got, ",") != "a.txt:added" {
		t.Fatalf("root diff=%v", got)
	}
}

func TestSingleCommitDiffsAgainstFirstParent(t *testing.T) {
	dir, root, c1, _, _, _ := commitRepo(t)
	m, _ := New(repo(t, dir), "s")
	refs, err := m.ResolveScopeSpec(Scope{Kind: ScopeCommit, Rev: c1})
	if err != nil {
		t.Fatal(err)
	}
	if refs.From != root || refs.To != c1 {
		t.Fatalf("c1 refs=%+v, want %s..%s", refs, root, c1)
	}
	got := filePaths(t, m.Repo, refPair{refs.From, refs.To})
	if strings.Join(got, ",") != "a.txt:modified" {
		t.Fatalf("c1 diff=%v", got)
	}
}

func TestMergeCommitDiffsAgainstFirstParentOnly(t *testing.T) {
	dir, _, _, m1, _, merge := commitRepo(t)
	m, _ := New(repo(t, dir), "s")
	refs, err := m.ResolveScopeSpec(Scope{Kind: ScopeCommit, Rev: merge})
	if err != nil {
		t.Fatal(err)
	}
	if refs.From != m1 || refs.To != merge {
		t.Fatalf("merge refs=%+v, want first parent %s", refs, m1)
	}
	got := filePaths(t, m.Repo, refPair{refs.From, refs.To})
	if strings.Join(got, ",") != "s.txt:added" {
		t.Fatalf("merge diff=%v, want only the side-branch change", got)
	}
}

func TestCommitRangeIsInclusiveAndFirstParent(t *testing.T) {
	dir, root, c1, _, _, merge := commitRepo(t)
	m, _ := New(repo(t, dir), "s")
	refs, err := m.ResolveScopeSpec(Scope{Kind: ScopeCommits, From: c1, To: merge})
	if err != nil {
		t.Fatal(err)
	}
	if refs.From != root || refs.To != merge {
		t.Fatalf("range refs=%+v, want %s..%s", refs, root, merge)
	}
	got := filePaths(t, m.Repo, refPair{refs.From, refs.To})
	want := "a.txt:modified,b.txt:added,s.txt:added"
	if strings.Join(got, ",") != want {
		t.Fatalf("range diff=%v, want %s", got, want)
	}
}

func TestCommitScopeErrorsAreActionable(t *testing.T) {
	dir, _, c1, _, _, merge := commitRepo(t)
	m, _ := New(repo(t, dir), "s")
	cases := []struct {
		name string
		sp   Scope
		want string
	}{
		{"empty rev", Scope{Kind: ScopeCommit}, "needs a revision"},
		{"unknown rev", Scope{Kind: ScopeCommit, Rev: "deadbeef"}, "unknown revision"},
		{"missing endpoints", Scope{Kind: ScopeCommits, From: c1}, "needs --from and --to"},
		{"unknown from", Scope{Kind: ScopeCommits, From: "nope", To: merge}, "unknown revision"},
		{"reversed range", Scope{Kind: ScopeCommits, From: merge, To: c1}, "not an ancestor"},
		{"unrelated range", Scope{Kind: ScopeCommits, From: "HEAD", To: "HEAD"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := m.ResolveScopeSpec(c.sp)
			if c.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err=%v, want %q", err, c.want)
			}
		})
	}
}

func TestCommitScopesNeverTouchWorktreeIndexOrHead(t *testing.T) {
	dir, _, _, m1, _, merge := commitRepo(t)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("dirty\n"), 0o644)
	git(t, dir, "add", "a.txt")
	os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("u\n"), 0o644)
	indexBefore, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	headBefore := git(t, dir, "rev-parse", "HEAD")
	statusBefore := git(t, dir, "status", "--porcelain")
	worktreeBefore, _ := os.ReadFile(filepath.Join(dir, "a.txt"))

	m, _ := New(repo(t, dir), "s")
	if _, err := m.ResolveScopeSpec(Scope{Kind: ScopeCommit, Rev: merge}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ResolveScopeSpec(Scope{Kind: ScopeCommits, From: m1, To: merge}); err != nil {
		t.Fatal(err)
	}
	if got := git(t, dir, "rev-parse", "HEAD"); got != headBefore {
		t.Fatalf("HEAD moved: %s -> %s", headBefore, got)
	}
	indexAfter, _ := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if string(indexAfter) != string(indexBefore) {
		t.Fatal("index changed")
	}
	if got := git(t, dir, "status", "--porcelain"); got != statusBefore {
		t.Fatalf("status changed:\n%s\n---\n%s", statusBefore, got)
	}
	worktreeAfter, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(worktreeAfter) != string(worktreeBefore) {
		t.Fatal("worktree changed")
	}
	if _, err := os.Stat(filepath.Join(dir, "untracked.txt")); err != nil {
		t.Fatal("untracked file disappeared")
	}
}
