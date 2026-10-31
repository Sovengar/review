package rpc

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/review"
)

func newRPCService(t *testing.T) (*review.Service, string) {
	t.Helper()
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
	return svc, dir
}

func serveLines(t *testing.T, svc *review.Service, session string, requests ...map[string]any) []map[string]any {
	t.Helper()
	var in bytes.Buffer
	for _, req := range requests {
		b, _ := json.Marshal(req)
		in.Write(b)
		in.WriteByte('\n')
	}
	var out bytes.Buffer
	if err := Serve(&in, &out, svc, session); err != nil {
		t.Fatal(err)
	}
	var recs []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad response %q: %v", line, err)
		}
		recs = append(recs, rec)
	}
	return recs
}

func TestServeAllRequestTypesAndErrors(t *testing.T) {
	svc, dir := newRPCService(t)
	first := serveLines(t, svc, "s",
		map[string]any{"v": 1, "type": "snapshot", "kind": "turn"},
		map[string]any{"v": 1, "type": "snapshot", "kind": "workspace"},
		map[string]any{"v": 1, "type": "comment_add", "path": "a.txt", "ref": "refs/review/s/t000001", "startLine": 1, "endLine": 1, "body": "rpc"},
	)
	if len(first) != 3 || first[0]["type"] != "snapshot" || first[2]["type"] != "comment" {
		t.Fatalf("first responses=%+v", first)
	}
	id, _ := first[2]["id"].(string)
	if id == "" {
		t.Fatalf("missing comment id: %+v", first[2])
	}
	second := serveLines(t, svc, "s",
		map[string]any{"v": 1, "type": "ping"},
		map[string]any{"v": 1, "type": "scope", "scope": "session"},
		map[string]any{"v": 1, "type": "scope", "scope": "workspace"},
		map[string]any{"v": 1, "type": "tree", "ref": "refs/review/s/t000001"},
		map[string]any{"v": 1, "type": "file", "ref": "refs/review/s/t000001", "path": "a.txt", "side": "old"},
		map[string]any{"v": 1, "type": "comment_update", "commentId": id, "body": "updated", "state": "resolved"},
		map[string]any{"v": 1, "type": "comment_list"},
		map[string]any{"v": 1, "type": "bundle_build", "scope": "turn"},
		map[string]any{"v": 1, "type": "comment_delete", "commentId": id},
		map[string]any{"v": 2, "type": "ping"},
		map[string]any{"v": 1, "type": "unknown"},
		map[string]any{"v": 1, "type": "clean"},
	)
	wantTypes := []string{"ack", "view", "view", "tree", "file", "comment", "ack", "bundle", "ack", "error", "error", "ack"}
	if len(second) != len(wantTypes) {
		t.Fatalf("responses=%d want %d: %+v", len(second), len(wantTypes), second)
	}
	for i, want := range wantTypes {
		if second[i]["type"] != want {
			t.Fatalf("response %d type=%v want %s", i, second[i]["type"], want)
		}
	}
	if second[5]["body"] != "updated" || second[5]["state"] != "resolved" {
		t.Fatalf("update response=%+v", second[5])
	}
	if second[6]["comments"].([]any)[0].(map[string]any)["state"] != "resolved" {
		t.Fatalf("list response=%+v", second[6])
	}
	if second[4]["side"] != "old" {
		t.Fatalf("file side=%v", second[4]["side"])
	}
	if got := git(t, dir, "for-each-ref", "--format=%(refname)", "refs/review/"); got != "" {
		t.Fatalf("clean left refs: %q", got)
	}
}

func TestServeSessionOverrideAndBadJSONRecovery(t *testing.T) {
	svc, _ := newRPCService(t)
	recs := serveLines(t, svc, "s",
		map[string]any{"v": 1, "type": "snapshot", "session": "other", "kind": "turn"},
		map[string]any{"v": 1, "type": "scope", "session": "other", "scope": "turn"},
	)
	if len(recs) != 2 || recs[0]["session"] != "other" || recs[1]["session"] != "other" {
		t.Fatalf("override responses=%+v", recs)
	}

	var in bytes.Buffer
	in.WriteString("not json\n{\"v\":1,\"type\":\"ping\"}\n")
	var out bytes.Buffer
	if err := Serve(&in, &out, svc, "s"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"type":"error"`) || !strings.Contains(lines[1], `"type":"ack"`) {
		t.Fatalf("recovery output=%q", out.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestServeReturnsWriterErrors(t *testing.T) {
	svc, _ := newRPCService(t)
	in := strings.NewReader("{\"v\":1,\"type\":\"ping\"}\n")
	if err := Serve(in, failingWriter{}, svc, "s"); err == nil {
		t.Fatal("expected writer error")
	}
}
