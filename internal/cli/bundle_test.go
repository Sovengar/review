package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"reviewcli.dev/review/internal/bundle"
	"reviewcli.dev/review/internal/wire"
)

func setupCommentedRepo(t *testing.T) (string, string) {
	t.Helper()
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
	if code := Run([]string{"comment", "add", "--session", "s", "--path", "a.txt", "--ref", "refs/review/s/t000001", "--start", "2", "--body", "review note"}, &out, &errb); code != 0 {
		t.Fatalf("add: %d %s", code, errb.String())
	}
	var c map[string]any
	_ = json.Unmarshal(out.Bytes(), &c)
	return dir, c["id"].(string)
}

func TestBundleBuildCommand(t *testing.T) {
	_, _ = setupCommentedRepo(t)
	var out, errb bytes.Buffer
	if code := Run([]string{"bundle", "build", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("bundle: %d %s", code, errb.String())
	}
	var b map[string]any
	if err := json.Unmarshal(out.Bytes(), &b); err != nil || b["type"] != "bundle" {
		t.Fatalf("bundle out=%q err=%v", out.String(), err)
	}
	if b["markdown"] == "" {
		t.Fatal("markdown missing")
	}
}

func TestHeadlessSendWritesHandoffAndMarksSent(t *testing.T) {
	dir, id := setupCommentedRepo(t)
	path := filepath.Join(dir, "handoff.json")
	var out, errb bytes.Buffer
	if code := Run([]string{"tui", "--headless", "--session", "s", "--scope", "turn", "--handoff", path, "--action", "send", "--delivery", "steer"}, &out, &errb); code != 0 {
		t.Fatalf("tui send: %d %s %s", code, errb.String(), out.String())
	}
	h, err := bundle.ReadHandoff(path)
	if err != nil {
		t.Fatal(err)
	}
	if h.Action != wire.ActionSend || h.Delivery != wire.DeliverySteer || len(h.Comments) != 1 {
		t.Fatalf("handoff=%+v", h)
	}
	out.Reset()
	if code := Run([]string{"comment", "list", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("list: %d %s", code, errb.String())
	}
	var list map[string]any
	_ = json.Unmarshal(out.Bytes(), &list)
	c := list["comments"].([]any)[0].(map[string]any)
	if c["id"] != id || c["state"] != wire.StateSent {
		t.Fatalf("comment not sent: %v", c)
	}
}

func TestHeadlessCancelWritesCancelAndLeavesPending(t *testing.T) {
	dir, id := setupCommentedRepo(t)
	path := filepath.Join(dir, "handoff.json")
	var out, errb bytes.Buffer
	if code := Run([]string{"tui", "--headless", "--session", "s", "--scope", "turn", "--handoff", path, "--action", "cancel"}, &out, &errb); code != 0 {
		t.Fatalf("tui cancel: %d %s", code, errb.String())
	}
	h, _ := bundle.ReadHandoff(path)
	if h.Action != wire.ActionCancel {
		t.Fatalf("handoff=%+v", h)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("cancel handoff missing")
	}
	c, err := os.ReadFile(filepath.Join(dir, ".review", "comments", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var got wire.Comment
	_ = json.Unmarshal(c, &got)
	if got.State != wire.StatePending {
		t.Fatalf("cancel changed state: %+v", got)
	}
}

func TestHeadlessCrashWritesNothingAndLeavesPending(t *testing.T) {
	dir, id := setupCommentedRepo(t)
	path := filepath.Join(dir, "handoff.json")
	var out, errb bytes.Buffer
	if code := Run([]string{"tui", "--headless", "--session", "s", "--scope", "turn", "--handoff", path, "--action", "none"}, &out, &errb); code != 0 {
		t.Fatalf("tui none: %d %s", code, errb.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("crash-like run wrote a handoff")
	}
	data, _ := os.ReadFile(filepath.Join(dir, ".review", "comments", id+".json"))
	var got wire.Comment
	_ = json.Unmarshal(data, &got)
	if got.State != wire.StatePending {
		t.Fatalf("crash changed state: %+v", got)
	}
}
