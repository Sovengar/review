package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/gitx"
)

func TestVersionIsMachineReadable(t *testing.T) {
	var out, errb bytes.Buffer
	code := Run([]string{"version"}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errb.String())
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout not json: %q: %v", out.String(), err)
	}
	if got["type"] != "ack" || got["ok"] != true || got["message"] != Version {
		t.Fatalf("unexpected version record: %v", got)
	}
}

func TestUnknownCommandIsUsageErrorWithJSON(t *testing.T) {
	var out, errb bytes.Buffer
	code := Run([]string{"nope"}, &out, &errb)
	if code != 2 {
		t.Fatalf("exit=%d want 2", code)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout not json: %q: %v", out.String(), err)
	}
	if got["type"] != "error" || got["code"] != "usage" {
		t.Fatalf("unexpected error record: %v", got)
	}
	if errb.Len() == 0 {
		t.Fatal("expected a diagnostic on stderr")
	}
}

func TestSessionResolutionUsesPiEnvironment(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	repo, err := gitx.Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("REVIEW_SESSION", "")
	t.Setenv("PI_SESSION_FILE", "")
	t.Setenv("PI_SESSION_ID", "session-abc")
	if got := resolveSession(repo); got != "session-abc" {
		t.Fatalf("resolveSession=%q", got)
	}
	t.Setenv("PI_SESSION_ID", "")
	if got := sanitizeSession("pi session/../x"); got != "pi_session____x" {
		t.Fatalf("sanitizeSession=%q", got)
	}
}

func TestTUIHelpShowsShortFormFirst(t *testing.T) {
	var out, errb bytes.Buffer
	if code := Run([]string{"tui", "--help"}, &out, &errb); code != 0 {
		t.Fatalf("tui --help exit=%d stderr=%s", code, errb.String())
	}
	help := errb.String()
	if !strings.HasPrefix(help, "review [--scope turn|session|workingtree]") {
		t.Fatalf("short form is not first:\n%s", help)
	}
	if !strings.Contains(help, "--handoff") || !strings.Contains(help, "optional") {
		t.Fatalf("optional handoff missing from help:\n%s", help)
	}
}

func TestTurnScopeWithoutSnapshotsExplainsWhatToDo(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)
	var out, errb bytes.Buffer
	code := Run([]string{"tui", "--headless", "--scope", "turn", "--handoff", filepath.Join(dir, "h.json"), "--action", "cancel"}, &out, &errb)
	if code != 1 {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, out.String(), errb.String())
	}
	rec := decodeOneJSON(t, out.Bytes())
	msg, _ := rec["message"].(string)
	if !strings.Contains(msg, "run the agent once") || !strings.Contains(msg, "use --scope workingtree") {
		t.Fatalf("no actionable guidance: %q", msg)
	}
}

func TestReviewDiffPrintsOnlyTheRawPatch(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
	t.Chdir(dir)
	var canonical string
	for _, scope := range []string{"workingtree", "workspace"} {
		var out, errb bytes.Buffer
		if code := Run([]string{"diff", "--scope", scope, "--session", "s"}, &out, &errb); code != 0 {
			t.Fatalf("diff --scope %s exit=%d stderr=%s", scope, code, errb.String())
		}
		patch := out.String()
		if !strings.HasPrefix(patch, "diff --git") || !strings.Contains(patch, "-one") || !strings.Contains(patch, "+two") {
			t.Fatalf("--scope %s is not a unified patch:\n%s", scope, patch)
		}
		if strings.Contains(patch, "\x1b[") || strings.Contains(patch, `"type"`) {
			t.Fatalf("diff emitted colour or JSON:\n%s", patch)
		}
		if errb.Len() != 0 {
			t.Fatalf("diff wrote diagnostics on success: %s", errb.String())
		}
		if canonical == "" {
			canonical = patch
		} else if patch != canonical {
			t.Fatalf("workingtree and workspace alias produced different patches:\n%s\n---\n%s", canonical, patch)
		}
	}
}

func TestScopeCommandAcceptsWorkingTreeAndWorkspaceAlias(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
	t.Chdir(dir)
	for _, scope := range []string{"workingtree", "workspace"} {
		var out, errb bytes.Buffer
		if code := Run([]string{"scope", scope, "--session", "s"}, &out, &errb); code != 0 {
			t.Fatalf("scope %s exit=%d stderr=%s", scope, code, errb.String())
		}
		rec := decodeOneJSON(t, out.Bytes())
		if rec["scope"] != "workingtree" {
			t.Fatalf("scope %s canonical value=%v, want workingtree", scope, rec["scope"])
		}
		if !strings.Contains(rec["refs"].(map[string]any)["to"].(string), "refs/review/s/w") {
			t.Fatalf("scope %s did not resolve a workspace ref: %v", scope, rec["refs"])
		}
	}
}
