package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCommentCRUDCommands(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)

	var out, errb bytes.Buffer
	if code := Run([]string{"snapshot", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("snapshot: %d %s", code, errb.String())
	}
	out.Reset()
	if code := Run([]string{"comment", "add", "--session", "s", "--path", "a.txt", "--ref", "refs/review/s/t000001", "--start", "2", "--body", "hello"}, &out, &errb); code != 0 {
		t.Fatalf("add: %d %s %s", code, errb.String(), out.String())
	}
	var c map[string]any
	if err := json.Unmarshal(out.Bytes(), &c); err != nil || c["type"] != "comment" || c["state"] != "pending" {
		t.Fatalf("add out=%q err=%v", out.String(), err)
	}
	id := c["id"].(string)
	out.Reset()
	if code := Run([]string{"comment", "list", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("list: %d %s", code, errb.String())
	}
	var list map[string]any
	if err := json.Unmarshal(out.Bytes(), &list); err != nil || len(list["comments"].([]any)) != 1 {
		t.Fatalf("list=%q err=%v", out.String(), err)
	}
	out.Reset()
	if code := Run([]string{"comment", "update", id, "--body", "updated"}, &out, &errb); code != 0 {
		t.Fatalf("update: %d %s", code, errb.String())
	}
	var updated map[string]any
	_ = json.Unmarshal(out.Bytes(), &updated)
	if updated["body"] != "updated" {
		t.Fatalf("update=%q", out.String())
	}
	out.Reset()
	if code := Run([]string{"comment", "delete", id}, &out, &errb); code != 0 {
		t.Fatalf("delete: %d %s", code, errb.String())
	}
	out.Reset()
	if code := Run([]string{"comment", "add", "--session", "s", "--path", "a.txt", "--ref", "refs/review/s/t000001", "--start", "2", "--body", "  "}, &out, &errb); code != 1 {
		t.Fatalf("empty body exit=%d", code)
	}
}
