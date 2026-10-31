package rpc

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/review"
)

func git(t *testing.T, dir string, args ...string) string {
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

func TestPipeClientDrivesTheSameReviewState(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "init")
	repo, err := gitx.Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := review.New(repo, "s")
	if err != nil {
		t.Fatal(err)
	}
	requests := []map[string]any{
		{"v": 1, "type": "ping"},
		{"v": 1, "type": "snapshot", "kind": "turn"},
		{"v": 1, "type": "scope", "scope": "turn"},
		{"v": 1, "type": "tree", "ref": "refs/review/s/t000001"},
		{"v": 1, "type": "file", "ref": "refs/review/s/t000001", "path": "a.txt"},
		{"v": 1, "type": "comment_add", "path": "a.txt", "ref": "refs/review/s/t000001", "startLine": 2, "endLine": 2, "body": "rpc note"},
		{"v": 1, "type": "comment_list"},
		{"v": 1, "type": "bundle_build", "scope": "turn"},
		{"v": 1, "type": "bundle_build", "scope": "turn"},
	}
	var in bytes.Buffer
	for _, req := range requests {
		b, _ := json.Marshal(req)
		in.Write(b)
		in.WriteByte('\n')
	}
	var out bytes.Buffer
	if err := Serve(&in, &out, svc, "s"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != len(requests) {
		t.Fatalf("responses=%d want %d:\n%s", len(lines), len(requests), out.String())
	}
	var types []string
	for _, line := range lines {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad json line %q: %v", line, err)
		}
		typ, _ := rec["type"].(string)
		types = append(types, typ)
	}
	want := []string{"ack", "snapshot", "view", "tree", "file", "comment", "ack", "bundle", "bundle"}
	if strings.Join(types, ",") != strings.Join(want, ",") {
		t.Fatalf("types=%v want=%v\n%s", types, want, out.String())
	}
	var ack map[string]any
	_ = json.Unmarshal([]byte(lines[6]), &ack)
	if len(ack["comments"].([]any)) != 1 {
		t.Fatalf("comment not visible through rpc: %s", lines[6])
	}
	// Both bundle requests must see the same persisted state without touching
	// .review directly.
	var b1, b2 map[string]any
	_ = json.Unmarshal([]byte(lines[7]), &b1)
	_ = json.Unmarshal([]byte(lines[8]), &b2)
	if b1["bundleId"] != b2["bundleId"] {
		t.Fatal("bundle state moved between requests")
	}
}

func TestBadRequestGetsJSONErrorAndServerContinues(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "init")
	repo, _ := gitx.Discover(dir)
	svc, _ := review.New(repo, "s")
	in := strings.NewReader("not json\n{\"v\":1,\"type\":\"ping\"}\n")
	var out bytes.Buffer
	if err := Serve(in, &out, svc, "s"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines=%d\n%s", len(lines), out.String())
	}
	var e, a map[string]any
	_ = json.Unmarshal([]byte(lines[0]), &e)
	_ = json.Unmarshal([]byte(lines[1]), &a)
	if e["type"] != "error" || a["type"] != "ack" {
		t.Fatalf("bad responses: %s", out.String())
	}
}
