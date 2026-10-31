package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPiExtensionWiresTheHandoffContract(t *testing.T) {
	path := filepath.Join("..", "..", ".pi", "extensions", "review-pi", "index.ts")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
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
	link := filepath.Join(os.Getenv("HOME"), ".pi", "agent", "extensions", "review-pi")
	if _, err := os.Lstat(link); err == nil {
		if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("executor must not create the user symlink: %s", link)
		}
	}
}
