package gitx

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverHeadResolveAndParent(t *testing.T) {
	dir, r := fixtureRepo(t)
	if r.Root != dir || r.GitDir == "" || r.CommonDir == "" {
		t.Fatalf("bad repo: %+v", r)
	}
	head, ok, err := r.Head()
	if err != nil || !ok || head == "" {
		t.Fatalf("head=%q ok=%v err=%v", head, ok, err)
	}
	commit, tree, err := r.Resolve("HEAD")
	if err != nil || commit != head || tree == "" {
		t.Fatalf("resolve=%q %q err=%v", commit, tree, err)
	}
	if got, err := r.ResolveCommit("HEAD"); err != nil || got != commit {
		t.Fatalf("resolve commit=%q err=%v", got, err)
	}
	if got, err := r.TreeOf(commit); err != nil || got != tree {
		t.Fatalf("tree=%q err=%v", got, err)
	}
	if parent, ok, err := r.ParentOf(commit); err != nil || ok {
		t.Fatalf("root parent=%q ok=%v err=%v", parent, ok, err)
	}
	if out, err := r.Git("rev-parse", "HEAD"); err != nil || strings.TrimSpace(out) != head {
		t.Fatalf("Git wrapper=%q err=%v", out, err)
	}
	os.WriteFile(filepath.Join(dir, "base.txt"), []byte("second\n"), 0o644)
	testGit(t, dir, "commit", "-qam", "second")
	second := testGit(t, dir, "rev-parse", "HEAD")
	if parent, ok, err := r.ParentOf(second); err != nil || !ok || parent != head {
		t.Fatalf("second parent=%q ok=%v err=%v", parent, ok, err)
	}
}

func TestDiscoverRejectsNonRepository(t *testing.T) {
	if _, err := Discover(t.TempDir()); err == nil {
		t.Fatal("expected non-repository error")
	}
}

func TestTreeFromWorktreeUsesPrivateIndexAndCleansIt(t *testing.T) {
	dir, r := fixtureRepo(t)
	os.WriteFile(filepath.Join(dir, "base.txt"), []byte("worktree\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("new\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "staged.txt"), []byte("staged\n"), 0o644)
	testGit(t, dir, "add", "staged.txt")
	indexBefore, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := r.TreeFromWorktree()
	if err != nil {
		t.Fatal(err)
	}
	indexAfter, _ := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if !bytes.Equal(indexBefore, indexAfter) {
		t.Fatal("TreeFromWorktree changed the user's index")
	}
	if got := testGit(t, dir, "show", tree+":untracked.txt"); got != "new" {
		t.Fatalf("untracked content=%q", got)
	}
	if got := testGit(t, dir, "show", tree+":base.txt"); got != "worktree" {
		t.Fatalf("worktree content=%q", got)
	}
	leaks, _ := filepath.Glob(filepath.Join(r.CommonDir, "review-index-*"))
	if len(leaks) != 0 {
		t.Fatalf("temp index leaked: %v", leaks)
	}
}

func TestCommitTreeRefLifecycleAndPruning(t *testing.T) {
	dir, r := fixtureRepo(t)
	tree, err := r.TreeFromWorktree()
	if err != nil {
		t.Fatal(err)
	}
	parent := testGit(t, dir, "rev-parse", "HEAD")
	c1, err := r.CommitTree(tree, parent, "t000001", 1700000061)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := r.CommitTree(tree, parent, "t000001", 1700000061)
	if err != nil || c1 != c2 {
		t.Fatalf("commit-tree not deterministic: %q %q err=%v", c1, c2, err)
	}
	ref1 := "refs/review/s1/t000001"
	ref2 := "refs/review/s2/t000001"
	userRef := "refs/heads/user"
	if err := r.UpdateRef(ref1, c1); err != nil {
		t.Fatal(err)
	}
	if err := r.UpdateRef(ref2, c1); err != nil {
		t.Fatal(err)
	}
	if err := r.UpdateRef(userRef, c1); err != nil {
		t.Fatal(err)
	}
	refs, err := r.ListRefs("refs/review/")
	if err != nil || len(refs) != 2 || refs[0].Name != ref1 || refs[1].Name != ref2 {
		t.Fatalf("refs=%+v err=%v", refs, err)
	}
	if refs[0].Commit != c1 || refs[0].Tree != tree {
		t.Fatalf("resolved ref=%+v", refs[0])
	}
	leaks := []string{
		filepath.Join(r.CommonDir, "review-index-leak1"),
		filepath.Join(r.CommonDir, "review-index-leak2"),
	}
	for _, p := range leaks {
		os.WriteFile(p, []byte("x"), 0o644)
	}
	n, err := r.PruneReviewRefs("s1")
	if err != nil || n != 1 {
		t.Fatalf("prune s1 n=%d err=%v", n, err)
	}
	if _, _, err := r.Resolve(ref1); err == nil {
		t.Fatal("s1 ref survived session prune")
	}
	if _, _, err := r.Resolve(ref2); err != nil {
		t.Fatal("s2 ref was pruned with s1")
	}
	if n, err := r.PruneTempIndexes(); err != nil || n != 2 {
		t.Fatalf("temp prune n=%d err=%v", n, err)
	}
	if n, err := r.PruneReviewRefs(""); err != nil || n != 1 {
		t.Fatalf("prune all n=%d err=%v", n, err)
	}
	if _, _, err := r.Resolve(userRef); err != nil {
		t.Fatal("user ref was pruned")
	}
	if err := r.DeleteRef(userRef); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Resolve(userRef); err == nil {
		t.Fatal("DeleteRef did not delete")
	}
	if TreeSHA([]byte("abc")) != TreeSHA([]byte("abc")) {
		t.Fatal("TreeSHA not deterministic")
	}
}

func TestDiffFilesParsesStatusesBinaryAndLarge(t *testing.T) {
	dir := t.TempDir()
	testGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "mod.txt"), []byte("old\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "gone.txt"), []byte("bye\n"), 0o644)
	testGit(t, dir, "add", ".")
	testGit(t, dir, "commit", "-q", "-m", "initial")
	r, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "mod.txt"), []byte("new\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "added.txt"), []byte("added\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "bin.dat"), []byte("a\x00b"), 0o644)
	big := make([]byte, MaxBlobSize+1)
	os.WriteFile(filepath.Join(dir, "big.txt"), big, 0o644)
	os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0o644)
	os.Remove(filepath.Join(dir, "gone.txt"))
	testGit(t, dir, "add", "-A")
	testGit(t, dir, "commit", "-q", "-m", "second")

	files, err := r.DiffFiles("HEAD~1", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]struct {
		status    string
		binary    bool
		tooLarge  bool
		hunks     int
		additions int
		deletions int
	}{}
	for _, f := range files {
		byPath[f.Path] = struct {
			status    string
			binary    bool
			tooLarge  bool
			hunks     int
			additions int
			deletions int
		}{f.Status, f.Binary, f.TooLarge, len(f.Hunks), f.Additions, f.Deletions}
	}
	if byPath["added.txt"].status != "added" || byPath["gone.txt"].status != "deleted" || byPath["mod.txt"].status != "modified" {
		t.Fatalf("statuses=%+v", byPath)
	}
	if !byPath["bin.dat"].binary || !byPath["big.txt"].tooLarge {
		t.Fatalf("binary/large flags=%+v", byPath)
	}
	if byPath["mod.txt"].hunks != 1 || byPath["mod.txt"].additions != 1 || byPath["mod.txt"].deletions != 1 {
		t.Fatalf("mod stats=%+v", byPath["mod.txt"])
	}
	if byPath["empty.txt"].hunks != 0 {
		t.Fatalf("empty file hunks=%+v", byPath["empty.txt"])
	}
	if !r.PathExists("HEAD", "mod.txt") || r.PathExists("HEAD", "gone.txt") {
		t.Fatal("PathExists wrong")
	}
	empty, err := r.ReadFileLines("HEAD", "empty.txt")
	if err != nil || len(empty.Lines) != 0 {
		t.Fatalf("empty file=%+v err=%v", empty, err)
	}
	if _, err := r.ReadFileLines("HEAD", "gone.txt"); err == nil {
		t.Fatal("expected missing blob error")
	}
}

func TestLanguageMapping(t *testing.T) {
	cases := map[string]string{
		"a.go": "go", "a.ts": "typescript", "a.tsx": "tsx", "a.js": "javascript",
		"a.py": "python", "a.rs": "rust", "a.md": "markdown", "a.json": "json",
		"a.yaml": "yaml", "a.yml": "yaml", "a.sh": "bash", "a.c": "c",
		"a.cpp": "cpp", "a.html": "html", "a.css": "css", "a.sql": "sql",
		"a.unknown": "text",
	}
	for file, want := range cases {
		if got := Language(file); got != want {
			t.Fatalf("Language(%s)=%s want %s", file, got, want)
		}
	}
}
