package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/bundle"
	"reviewcli.dev/review/internal/wire"
)

func rawHandoff(t *testing.T, path string) ([]byte, map[string]any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("handoff not written: %v", err)
	}
	var rec map[string]any
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatalf("handoff is not JSON: %v\n%s", err, data)
	}
	return data, rec
}

func assertArrayComments(t *testing.T, data []byte) {
	t.Helper()
	if bytes.Contains(data, []byte(`"comments": null`)) {
		t.Fatalf("handoff comments must be a JSON array, got null:\n%s", data)
	}
	if !bytes.Contains(data, []byte(`"comments": [`)) {
		t.Fatalf("handoff comments must be a JSON array:\n%s", data)
	}
}

func TestTUIContractHeadlessSendAndCancel(t *testing.T) {
	dir, id := setupCommentedRepo(t)
	sendPath := filepath.Join(dir, "send.json")
	cancelPath := filepath.Join(dir, "cancel.json")

	var out, errb bytes.Buffer
	if code := Run([]string{"tui", "--headless", "--session", "s", "--scope", "turn", "--handoff", cancelPath, "--action", "cancel"}, &out, &errb); code != 0 {
		t.Fatalf("cancel exit=%d stderr=%s stdout=%s", code, errb.String(), out.String())
	}
	cancelBytes, cancelRec := rawHandoff(t, cancelPath)
	assertArrayComments(t, cancelBytes)
	if cancelRec["action"] != wire.ActionCancel {
		t.Fatalf("cancel action=%v", cancelRec["action"])
	}
	if !strings.Contains(string(cancelBytes), `"id": "`+id+`"`) {
		t.Fatalf("cancel handoff missing pending comment:\n%s", cancelBytes)
	}

	out.Reset()
	errb.Reset()
	if code := Run([]string{"tui", "--headless", "--session", "s", "--scope", "turn", "--handoff", sendPath, "--action", "send"}, &out, &errb); code != 0 {
		t.Fatalf("send exit=%d stderr=%s stdout=%s", code, errb.String(), out.String())
	}
	sendBytes, sendRec := rawHandoff(t, sendPath)
	assertArrayComments(t, sendBytes)
	if sendRec["action"] != wire.ActionSend {
		t.Fatalf("send action=%v", sendRec["action"])
	}
	if cancelRec["markdown"] != sendRec["markdown"] {
		t.Fatalf("cancel and send markdown differ:\ncancel=%q\nsend=%q", cancelRec["markdown"], sendRec["markdown"])
	}

	list, err := bundle.ReadHandoff(sendPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Comments) != 1 || list.Comments[0].ID != id {
		t.Fatalf("send handoff comments=%+v", list.Comments)
	}
}

func TestTUIContractHeadlessNoneDeliversNothing(t *testing.T) {
	dir, id := setupCommentedRepo(t)
	path := filepath.Join(dir, "none.json")
	var out, errb bytes.Buffer
	if code := Run([]string{"tui", "--headless", "--session", "s", "--scope", "turn", "--handoff", path, "--action", "none"}, &out, &errb); code != 0 {
		t.Fatalf("none exit=%d stderr=%s", code, errb.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("none wrote a handoff at %s", path)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".review", "comments", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var c wire.Comment
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if c.State != wire.StatePending {
		t.Fatalf("none changed comment state: %+v", c)
	}
}

func TestTUIContractEmptyHandoffCommentsIsArray(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".review/\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)

	var out, errb bytes.Buffer
	if code := Run([]string{"snapshot", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("snapshot exit=%d stderr=%s", code, errb.String())
	}
	path := filepath.Join(dir, "empty.json")
	out.Reset()
	if code := Run([]string{"tui", "--headless", "--session", "s", "--scope", "turn", "--handoff", path, "--action", "cancel"}, &out, &errb); code != 0 {
		t.Fatalf("cancel exit=%d stderr=%s", code, errb.String())
	}
	data, rec := rawHandoff(t, path)
	assertArrayComments(t, data)
	if rec["action"] != wire.ActionCancel {
		t.Fatalf("action=%v", rec["action"])
	}
	if !strings.Contains(string(data), `"comments": []`) {
		t.Fatalf("empty comments should be an empty array:\n%s", data)
	}
}

func TestTUIContractStdinEOFNoHandoff(t *testing.T) {
	dir, _ := setupCommentedRepo(t)
	path := filepath.Join(dir, "eof.json")

	oldIn, oldOut, oldErr := os.Stdin, os.Stdout, os.Stderr
	in, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	outFile, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer outFile.Close()
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer errR.Close()
	os.Stdin, os.Stdout, os.Stderr = in, outFile, errW
	var out, errb bytes.Buffer
	code := Run([]string{"tui", "--session", "s", "--scope", "turn", "--handoff", path}, &out, &errb)
	_ = errW.Close()
	stderrBytes, _ := io.ReadAll(errR)
	os.Stdin, os.Stdout, os.Stderr = oldIn, oldOut, oldErr

	if code != 0 {
		t.Fatalf("EOF cancel exit=%d, want 0 (documented cancel path); stderr=%s", code, string(stderrBytes))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("EOF wrote a handoff at %s", path)
	}
	if !strings.Contains(string(stderrBytes), "input closed; no handoff written") {
		t.Fatalf("EOF diagnostic missing from stderr: %q", string(stderrBytes))
	}
}

func TestTUIContractFailureWritesErrorAndNoHandoff(t *testing.T) {
	dir, _ := setupCommentedRepo(t)
	tests := []struct {
		name string
		args []string
	}{
		{"unknown scope", []string{"tui", "--headless", "--session", "s", "--scope", "bogus", "--handoff", filepath.Join(dir, "bad-scope.json"), "--action", "send"}},
		{"invalid session", []string{"tui", "--headless", "--session", "bad/session", "--scope", "turn", "--handoff", filepath.Join(dir, "bad-session.json"), "--action", "send"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			if code := Run(tt.args, &out, &errb); code == 0 {
				t.Fatalf("expected non-zero exit, stdout=%s", out.String())
			}
			rec := decodeOneJSON(t, out.Bytes())
			if rec["type"] != "error" {
				t.Fatalf("expected error record, got %v", rec)
			}
			if errb.Len() == 0 {
				t.Fatal("expected diagnostic on stderr")
			}
			handoff := tt.args[len(tt.args)-3]
			if _, err := os.Stat(handoff); !os.IsNotExist(err) {
				t.Fatalf("failure wrote a handoff at %s", handoff)
			}
		})
	}
}
