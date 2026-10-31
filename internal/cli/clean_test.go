package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func execGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e", "GIT_CONFIG_NOSYSTEM=1", "HOME="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestSnapshotAndCleanCommandsEmitJSON(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x\n"), 0o644)
	execGit(t, dir, "add", "a.txt")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)

	var out, errb bytes.Buffer
	if code := Run([]string{"snapshot", "--session", "abc"}, &out, &errb); code != 0 {
		t.Fatalf("snapshot exit=%d err=%s out=%s", code, errb.String(), out.String())
	}
	var snap map[string]any
	if err := json.Unmarshal(out.Bytes(), &snap); err != nil {
		t.Fatalf("bad json: %q", out.String())
	}
	if snap["type"] != "snapshot" || snap["ref"] != "refs/review/abc/t000001" {
		t.Fatalf("bad snapshot: %v", snap)
	}
	out.Reset()
	if code := Run([]string{"clean"}, &out, &errb); code != 0 {
		t.Fatalf("clean exit=%d err=%s", code, errb.String())
	}
	var ack map[string]any
	if err := json.Unmarshal(out.Bytes(), &ack); err != nil || ack["type"] != "ack" {
		t.Fatalf("bad clean output: %q %v", out.String(), err)
	}
}
