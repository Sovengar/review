package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestScopeTreeFileCommandsEmitJSON(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	execGit(t, dir, "add", "a.txt")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)

	var out, errb bytes.Buffer
	if code := Run([]string{"snapshot", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("snapshot: %d %s", code, errb.String())
	}
	out.Reset()
	if code := Run([]string{"scope", "turn", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("scope: %d %s", code, errb.String())
	}
	var view map[string]any
	if err := json.Unmarshal(out.Bytes(), &view); err != nil || view["type"] != "view" {
		t.Fatalf("view=%q err=%v", out.String(), err)
	}
	ref := view["refs"].(map[string]any)["to"].(string)
	out.Reset()
	if code := Run([]string{"tree", "--at", ref}, &out, &errb); code != 0 {
		t.Fatalf("tree: %d %s", code, errb.String())
	}
	var tree map[string]any
	if err := json.Unmarshal(out.Bytes(), &tree); err != nil || tree["type"] != "tree" {
		t.Fatalf("tree=%q err=%v", out.String(), err)
	}
	out.Reset()
	if code := Run([]string{"file", "a.txt", "--at", ref}, &out, &errb); code != 0 {
		t.Fatalf("file: %d %s", code, errb.String())
	}
	var file map[string]any
	if err := json.Unmarshal(out.Bytes(), &file); err != nil || file["type"] != "file" || file["path"] != "a.txt" {
		t.Fatalf("file=%q err=%v", out.String(), err)
	}
}

func TestFileUnknownPathIsJSONErrorExit1(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)
	var out, errb bytes.Buffer
	if code := Run([]string{"file", "missing.txt", "--at", "HEAD"}, &out, &errb); code != 1 {
		t.Fatalf("exit=%d out=%s err=%s", code, out.String(), errb.String())
	}
	var e map[string]any
	if err := json.Unmarshal(out.Bytes(), &e); err != nil || e["type"] != "error" {
		t.Fatalf("bad error json: %q", out.String())
	}
}
