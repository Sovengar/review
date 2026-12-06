package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerdictRecordGetListAndBundleCarriesIt(t *testing.T) {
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

	var out, errb bytes.Buffer
	if code := Run([]string{"verdict", "record", "--session", "s", "--scope", "commit", "--rev", rev,
		"--decision", "fix", "--summary", "needs work", "--severity-json", "{\"high\":1,\"low\":2}"},
		&out, &errb); code != 0 {
		t.Fatalf("record: %d %s %s", code, errb.String(), out.String())
	}
	var v map[string]any
	if err := json.Unmarshal(out.Bytes(), &v); err != nil || v["type"] != "verdict" || v["decision"] != "fix" || v["author"] != "agent" {
		t.Fatalf("record out=%q err=%v", out.String(), err)
	}
	out.Reset()
	if code := Run([]string{"verdict", "get", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("get: %d %s", code, errb.String())
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got["decision"] != "fix" {
		t.Fatalf("get=%q err=%v", out.String(), err)
	}
	if sev, ok := got["severity"].(map[string]any); !ok || sev["high"].(float64) != 1 || sev["low"].(float64) != 2 {
		t.Fatalf("severity=%v", got["severity"])
	}
	out.Reset()
	if code := Run([]string{"verdict", "list", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("list: %d %s", code, errb.String())
	}
	var ack map[string]any
	if err := json.Unmarshal(out.Bytes(), &ack); err != nil || len(ack["verdicts"].([]any)) != 1 {
		t.Fatalf("list=%q err=%v", out.String(), err)
	}
	out.Reset()
	if code := Run([]string{"bundle", "build", "--session", "s", "--scope", "commit", "--rev", rev}, &out, &errb); code != 0 {
		t.Fatalf("bundle: %d %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "## Agent verdict") || !strings.Contains(out.String(), "Decision: **fix**") {
		t.Fatalf("bundle missing verdict:\n%s", out.String())
	}
	out.Reset()
	if code := Run([]string{"verdict", "record", "--session", "s", "--decision", "maybe"}, &out, &errb); code != 1 {
		t.Fatalf("invalid decision exit=%d", code)
	}
	out.Reset()
	if code := Run([]string{"verdict", "get", "--session", "none"}, &out, &errb); code != 1 {
		t.Fatalf("missing verdict exit=%d", code)
	}
}
