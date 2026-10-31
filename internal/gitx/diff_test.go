package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func testGit(t *testing.T, dir string, args ...string) string {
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

func fixtureRepo(t *testing.T) (string, *Repo) {
	t.Helper()
	dir := t.TempDir()
	testGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "base.txt"), []byte("base\n"), 0o644)
	testGit(t, dir, "add", ".")
	testGit(t, dir, "commit", "-q", "-m", "initial")
	r, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, r
}

func TestParseHunksStableAndSensitiveToContent(t *testing.T) {
	diff := "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,2 @@\n one\n-two\n+three\n"
	h := ParseHunks(diff)
	if len(h) != 1 || h[0].OldStart != 1 || h[0].NewStart != 1 || len(h[0].Lines) != 3 {
		t.Fatalf("bad hunks: %+v", h)
	}
	again := ParseHunks(diff)
	if again[0].Fingerprint != h[0].Fingerprint {
		t.Fatal("fingerprint not stable")
	}
	changed := ParseHunks("@@ -1,2 +1,2 @@\n one\n-two\n+four\n")
	if changed[0].Fingerprint == h[0].Fingerprint {
		t.Fatal("fingerprint ignored content change")
	}
}

func TestTreeAndFileCaps(t *testing.T) {
	dir, r := fixtureRepo(t)
	under := make([]byte, MaxBlobSize-1)
	for i := range under {
		under[i] = 'a'
	}
	over := make([]byte, MaxBlobSize+1)
	for i := range over {
		over[i] = 'b'
	}
	os.WriteFile(filepath.Join(dir, "under.txt"), under, 0o644)
	os.WriteFile(filepath.Join(dir, "over.txt"), over, 0o644)
	os.WriteFile(filepath.Join(dir, "bin.dat"), []byte("abc\x00def"), 0o644)
	testGit(t, dir, "add", ".")
	testGit(t, dir, "commit", "-q", "-m", "caps")
	files, err := r.TreeFiles("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]TreeFile{}
	for _, f := range files {
		kinds[f.Path] = f
	}
	if kinds["under.txt"].TooLarge || kinds["over.txt"].TooLarge != true || kinds["bin.dat"].Binary != true {
		t.Fatalf("caps wrong: %+v", kinds)
	}
	f, err := r.ReadFileLines("HEAD", "over.txt")
	if err != nil || !f.TooLarge || len(f.Lines) != 0 {
		t.Fatalf("too large file read: %+v err=%v", f, err)
	}
	b, err := r.ReadFileLines("HEAD", "bin.dat")
	if err != nil || !b.Binary || len(b.Lines) != 0 {
		t.Fatalf("binary file read: %+v err=%v", b, err)
	}
}

func TestRawDiffIsPlainUnifiedPatch(t *testing.T) {
	dir, r := fixtureRepo(t)
	os.WriteFile(filepath.Join(dir, "base.txt"), []byte("changed\n"), 0o644)
	testGit(t, dir, "add", ".")
	testGit(t, dir, "commit", "-q", "-m", "change")
	patch, err := r.RawDiff("HEAD~1", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(patch, "diff --git") || !strings.Contains(patch, "-base") || !strings.Contains(patch, "+changed") {
		t.Fatalf("patch=%q", patch)
	}
	if strings.Contains(patch, "\x1b[") {
		t.Fatal("raw diff contains colour")
	}
	if _, err := r.RawDiff("missing-ref", "HEAD"); err == nil {
		t.Fatal("invalid refs accepted")
	}
}
