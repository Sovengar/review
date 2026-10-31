package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCommentAuthorParentAndFilters(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".review/\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)

	var out, errb bytes.Buffer
	if code := Run([]string{"snapshot", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("snapshot: %d %s", code, errb.String())
	}
	add := func(args ...string) map[string]any {
		t.Helper()
		out.Reset()
		errb.Reset()
		if code := Run(append([]string{"comment", "add", "--session", "s", "--ref", "refs/review/s/t000001"}, args...), &out, &errb); code != 0 {
			t.Fatalf("comment add %v: %d %s %s", args, code, errb.String(), out.String())
		}
		var c map[string]any
		if err := json.Unmarshal(out.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	parent := add("--path", "a.txt", "--scope", "file", "--author", "agent", "--body", "agent file note")
	reply := add("--path", "a.txt", "--scope", "file", "--parent", parent["id"].(string), "--body", "user reply")
	if reply["parentId"] != parent["id"] || reply["author"] != "user" {
		t.Fatalf("reply=%v", reply)
	}
	out.Reset()
	errb.Reset()
	if code := Run([]string{"comment", "list", "--session", "s", "--author", "agent", "--scope", "file", "--json"}, &out, &errb); code != 0 {
		t.Fatalf("filtered list: %d %s", code, errb.String())
	}
	var list struct {
		Comments []map[string]any `json:"comments"`
	}
	if err := json.Unmarshal(out.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Comments) != 1 || list.Comments[0]["id"] != parent["id"] {
		t.Fatalf("filtered list=%+v", list.Comments)
	}
	out.Reset()
	errb.Reset()
	if code := Run([]string{"comment", "add", "--session", "s", "--path", "a.txt", "--ref", "refs/review/s/t000001", "--parent", "missing", "--body", "bad"}, &out, &errb); code == 0 {
		t.Fatal("invalid parent accepted")
	}
}
