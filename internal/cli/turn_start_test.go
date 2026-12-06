package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// runJSON runs one command and decodes its JSON document, failing the test on
// a non-zero exit code.
func runJSON(t *testing.T, args ...string) map[string]any {
	t.Helper()
	var out, errb bytes.Buffer
	if code := Run(args, &out, &errb); code != 0 {
		t.Fatalf("%v: exit %d out=%s err=%s", args, code, out.String(), errb.String())
	}
	var rec map[string]any
	if err := json.Unmarshal(out.Bytes(), &rec); err != nil {
		t.Fatalf("%v: bad json %q: %v", args, out.String(), err)
	}
	return rec
}

// A turn that changed nothing must read as empty. Before the turn boundary was
// recorded, its scope replayed the previous turn's diff, because the boundary
// capture skipped the unchanged tree.
func TestTurnStartKeepsAnUnchangedTurnEmpty(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".review/\n"), 0o644)
	execGit(t, dir, "add", "a.txt", ".gitignore")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)

	// Turn 1 opens on the committed tree and ends with one changed file.
	runJSON(t, "snapshot", "--session", "s", "--kind", "turn", "--turn-start")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nwork\n"), 0o644)
	runJSON(t, "snapshot", "--session", "s", "--kind", "turn")
	view := runJSON(t, "scope", "turn", "--session", "s")
	if files := view["files"].([]any); len(files) != 1 {
		t.Fatalf("turn 1 files = %d, want 1", len(files))
	}

	// Turn 2 changes nothing: both captures are skipped.
	runJSON(t, "snapshot", "--session", "s", "--kind", "turn", "--turn-start")
	runJSON(t, "snapshot", "--session", "s", "--kind", "turn", "--turn-end")
	view = runJSON(t, "scope", "turn", "--session", "s")
	refs := view["refs"].(map[string]any)
	if refs["from"] != refs["to"] {
		t.Fatalf("unchanged turn refs = %v, want from == to", refs)
	}
	if files := view["files"].([]any); len(files) != 0 {
		t.Fatalf("unchanged turn files = %d, want 0", len(files))
	}
}

// While the agent is still working on a turn that has written no snapshot yet,
// turn scope must keep the last finished turn on screen instead of going blank.
func TestOpenTurnKeepsTheFinishedTurnVisible(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".review/\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)

	// Turn 1: opens on the committed tree, ends with one changed file.
	runJSON(t, "snapshot", "--session", "s", "--kind", "turn", "--turn-start")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nwork\n"), 0o644)
	runJSON(t, "snapshot", "--session", "s", "--kind", "turn", "--turn-end")
	finished := runJSON(t, "scope", "turn", "--session", "s")
	if files := finished["files"].([]any); len(files) != 1 {
		t.Fatalf("finished turn files = %d, want 1", len(files))
	}

	// Turn 2 starts and has not written anything yet.
	runJSON(t, "snapshot", "--session", "s", "--kind", "turn", "--turn-start")
	open := runJSON(t, "scope", "turn", "--session", "s")
	refs := open["refs"].(map[string]any)
	want := finished["refs"].(map[string]any)
	if refs["from"] != want["from"] || refs["to"] != want["to"] {
		t.Fatalf("open turn refs = %v, want the finished turn %v", refs, want)
	}
	if files := open["files"].([]any); len(files) != 1 {
		t.Fatalf("open turn files = %d, want the previous turn's 1", len(files))
	}
}

func TestTurnStartFlagRejectsWorkingTreeKind(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	t.Chdir(dir)
	var out, errb bytes.Buffer
	if code := Run([]string{"snapshot", "--session", "s", "--kind", "workingtree", "--turn-start"}, &out, &errb); code != 2 {
		t.Fatalf("exit = %d, want 2; out=%s err=%s", code, out.String(), errb.String())
	}
}
