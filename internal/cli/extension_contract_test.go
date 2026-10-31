package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPiExtensionWiresTheHandoffContract(t *testing.T) {
	home := os.Getenv("HOME")
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			t.Skip("no home directory to inspect")
		}
	}
	path := filepath.Join(home, ".pi", "agent", "extensions", "review-pi", "index.ts")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("review-pi user extension is not installed on this machine")
	}
	if err != nil {
		t.Fatalf("read installed extension: %v", err)
	}
	src := string(data)
	for _, want := range []string{
		`registerCommand("review"`,
		`tui.stop()`,
		`tui.start()`,
		`spawnSync`,
		`sendUserMessage(handoff.markdown`,
		`handoff.action !== "send"`,
		`readHandoff`,
		`agent_start`,
		`agent_settled`,
		`snapshot`,
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("extension missing %q", want)
		}
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("extension should be installed as real files, not a symlink: %s", path)
	}
	if _, err := os.Stat(filepath.Join("..", "..", ".pi", "extensions", "review-pi")); err == nil {
		t.Fatal("review-pi must no longer be a repo artifact")
	}
}
