package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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

func TestTreeFilesBatchProbeKeepsOrderAndFlags(t *testing.T) {
	dir, r := fixtureRepo(t)
	for i := 0; i < 40; i++ {
		name := filepath.Join(dir, "many"+strconv.Itoa(i)+".txt")
		if err := os.WriteFile(name, []byte("plain text\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "with space.txt"), []byte("a\x00b"), 0o644); err != nil {
		t.Fatal(err)
	}
	empty := make([]byte, 0)
	if err := os.WriteFile(filepath.Join(dir, "empty.txt"), empty, 0o644); err != nil {
		t.Fatal(err)
	}
	testGit(t, dir, "add", ".")
	testGit(t, dir, "commit", "-q", "-m", "many")

	files, err := r.TreeFiles("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]TreeFile{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	if len(byPath) != len(files) {
		t.Fatalf("duplicate paths: %d entries, %d unique", len(files), len(byPath))
	}
	for path, f := range byPath {
		wantBinary := path == "with space.txt"
		if f.Binary != wantBinary {
			t.Fatalf("%s: binary=%v want %v", path, f.Binary, wantBinary)
		}
		if path != "with space.txt" && f.TooLarge {
			t.Fatalf("%s: unexpected tooLarge", path)
		}
	}
	if _, ok := byPath["empty.txt"]; !ok {
		t.Fatal("empty blob dropped from the listing")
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
