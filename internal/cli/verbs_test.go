package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerbGrammarQueriesAndMutations(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)
	rev := strings.TrimSpace(func() string {
		out, err := exec.Command("git", "rev-parse", "HEAD").CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}())

	run := func(args ...string) map[string]any {
		t.Helper()
		var out, errb bytes.Buffer
		code := Run(args, &out, &errb)
		if code != 0 {
			t.Fatalf("%v exit=%d stderr=%s stdout=%s", args, code, errb.String(), out.String())
		}
		return decodeOneJSON(t, out.Bytes())
	}
	raw := func(args ...string) string {
		t.Helper()
		var out, errb bytes.Buffer
		code := Run(args, &out, &errb)
		if code != 0 {
			t.Fatalf("%v exit=%d stderr=%s", args, code, errb.String())
		}
		return out.String()
	}
	fails := func(args ...string) {
		t.Helper()
		var out, errb bytes.Buffer
		if code := Run(args, &out, &errb); code == 0 {
			t.Fatalf("%v unexpectedly succeeded", args)
		}
	}

	// --- mutations ---
	snap := run("save", "snapshot", "--session", "s", "--kind", "workingtree")
	if snap["type"] != "snapshot" {
		t.Fatalf("snapshot record: %v", snap)
	}
	ref := snap["ref"].(string)
	run("start", "turn", "--session", "s")
	run("end", "turn", "--session", "s")
	c := run("add", "comment", "--session", "s", "--path", "a.txt", "--ref", ref,
		"--start", "2", "--body", "hello", "--author", "agent")
	id := c["id"].(string)
	if c["author"] != "agent" {
		t.Fatalf("author=%v", c["author"])
	}
	run("update", "comment", id, "--body", "updated")
	v := run("save", "verdict", "--session", "s", "--scope", "commit", "--rev", rev,
		"--decision", "fix", "--severity-json", "{\"high\":1}")
	if v["type"] != "verdict" || v["decision"] != "fix" {
		t.Fatalf("verdict record: %v", v)
	}

	// --- queries ---
	got := run("show", "comment", id)
	if got["body"] != "updated" || got["author"] != "agent" {
		t.Fatalf("show comment: %v", got)
	}
	lc := run("list", "comments", "--session", "s")
	if len(lc["comments"].([]any)) != 1 {
		t.Fatalf("list comments: %v", lc)
	}
	lv := run("list", "verdicts", "--session", "s")
	if len(lv["verdicts"].([]any)) != 1 {
		t.Fatalf("list verdicts: %v", lv)
	}
	ls := run("list", "snapshots", "--session", "s")
	if n := len(ls["snapshots"].([]any)); n < 1 {
		t.Fatalf("list snapshots: %d", n)
	}
	view := run("show", "commit", rev, "--json")
	if view["type"] != "view" || view["scope"] != "commit" {
		t.Fatalf("show commit --json: %v", view)
	}
	run("show", "tree", ref)
	run("show", "file", "a.txt", "--at", ref)
	bundle := raw("show", "bundle", "commit", rev, "--session", "s")
	if !strings.Contains(bundle, "# Review bundle") {
		t.Fatalf("show bundle: %q", bundle[:min(80, len(bundle))])
	}

	// the raw patch plane: change the file, snapshot again, show the diff
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644)
	snap2 := run("save", "snapshot", "--session", "s", "--kind", "workingtree")
	patch := raw("show", "workingtree", "--session", "s")
	if !strings.Contains(patch, "three") || !strings.Contains(patch, "+++") {
		t.Fatalf("show workingtree patch: %q", patch)
	}
	if snap2["ref"] == ref {
		t.Fatal("second snapshot kept the old ref")
	}

	// --- usage failures stay usage failures ---
	fails("show", "bogus")
	fails("list", "bogus")
	fails("frobnicate")
	fails("save", "bogus")
	fails("start", "snapshot")
	fails("save", "snapshot", "--turn-start")
	fails("coverage", "task")
	fails("coverage", "spec")
	fails("review") // not a verb
	run("show", "verdict", "--session", "s")
	fails("commit") // cockpit commit without REV

	// --- prune is the only cleaner ---
	run("prune", "--session", "s")
}
