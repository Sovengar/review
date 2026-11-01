package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func decodeOneJSON(t *testing.T, b []byte) map[string]any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(b))
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("stdout is not JSON: %q: %v", string(b), err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		t.Fatalf("stdout contains more than one JSON document: %q", string(b))
	}
	return v
}

func TestEveryCoreCommandPrintsExactlyOneJSONDocument(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".review/\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)

	run := func(args ...string) map[string]any {
		t.Helper()
		var out, errb bytes.Buffer
		code := Run(args, &out, &errb)
		if code != 0 {
			t.Fatalf("%v exit=%d stderr=%s stdout=%s", args, code, errb.String(), out.String())
		}
		return decodeOneJSON(t, out.Bytes())
	}

	run("version")
	run("snapshot", "--session", "s")
	run("scope", "turn", "--session", "s")
	run("scope", "session", "--session", "s")
	workingtree := run("scope", "workingtree", "--session", "s")
	ref := workingtree["refs"].(map[string]any)["to"].(string)
	run("tree", "--at", ref)
	run("file", "a.txt", "--at", ref)
	c := run("comment", "add", "--session", "s", "--path", "a.txt", "--ref", ref, "--start", "2", "--body", "note")
	id := c["id"].(string)
	run("comment", "list", "--session", "s")
	run("comment", "update", id, "--body", "updated")
	run("bundle", "build", "--session", "s")
	run("comment", "delete", id)
	run("clean")

	failures := [][]string{
		{"nope"},
		{"files"},
		{"file", "missing.txt", "--at", "HEAD"},
		{"scope", "bogus", "--session", "s"},
		{"comment", "add", "--session", "s", "--path", "a.txt", "--ref", "HEAD", "--start", "1", "--body", ""},
	}
	for _, args := range failures {
		var out, errb bytes.Buffer
		if code := Run(args, &out, &errb); code == 0 {
			t.Fatalf("%v unexpectedly succeeded", args)
		}
		rec := decodeOneJSON(t, out.Bytes())
		if rec["type"] != "error" {
			t.Fatalf("%v did not emit an error record: %v", args, rec)
		}
		if errb.Len() == 0 {
			t.Fatalf("%v did not put diagnostics on stderr", args)
		}
	}
}
