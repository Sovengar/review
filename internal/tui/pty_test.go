package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/sys/unix"
)

type ptySession struct {
	t       *testing.T
	master  *os.File
	mu      sync.Mutex
	out     bytes.Buffer
	updated chan struct{}
	exited  chan struct{}
	waitErr error
}

func startPTY(t *testing.T, dir string, cols, rows int, env []string, name string, args ...string) *ptySession {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open /dev/ptmx: %v", err)
	}
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatalf("unlock pty: %v", err)
	}
	ptn, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatalf("pty number: %v", err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", ptn), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open pty slave: %v", err)
	}
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols)}); err != nil {
		t.Fatalf("set pty size: %v", err)
	}

	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	_ = slave.Close()

	p := &ptySession{t: t, master: master, updated: make(chan struct{}, 1), exited: make(chan struct{})}
	go p.readLoop()
	go func() {
		p.waitErr = cmd.Wait()
		close(p.exited)
	}()
	t.Cleanup(func() {
		_ = master.Close()
		select {
		case <-p.exited:
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
		}
	})
	return p
}

func (p *ptySession) readLoop() {
	buf := make([]byte, 4096)
	for {
		n, err := p.master.Read(buf)
		if n > 0 {
			p.mu.Lock()
			p.out.Write(buf[:n])
			p.mu.Unlock()
			select {
			case p.updated <- struct{}{}:
			default:
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *ptySession) transcript() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()
}

func (p *ptySession) waitFor(pred func(string) bool, timeout time.Duration) string {
	p.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		s := p.transcript()
		if pred(s) {
			return s
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			p.t.Fatalf("timed out waiting for terminal output; got %q", tail(s, 500))
		}
		if remaining > 20*time.Millisecond {
			remaining = 20 * time.Millisecond
		}
		select {
		case <-p.updated:
		case <-time.After(remaining):
		}
	}
}

func (p *ptySession) waitExit(timeout time.Duration) {
	p.t.Helper()
	select {
	case <-p.exited:
	case <-time.After(timeout):
		p.t.Fatalf("child did not exit")
	}
	if p.waitErr != nil {
		p.t.Fatalf("child exited: %v", p.waitErr)
	}
}

func (p *ptySession) write(s string) {
	p.t.Helper()
	if _, err := p.master.Write([]byte(s)); err != nil {
		p.t.Fatalf("write key %q: %v", s, err)
	}
}

func (p *ptySession) resize(cols, rows int) {
	p.t.Helper()
	if err := unix.IoctlSetWinsize(int(p.master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols)}); err != nil {
		p.t.Fatalf("resize: %v", err)
	}
}

func latestFrame(out string) string {
	parts := strings.Split(out, "\x1b[H")
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-1]
}

func latestPlainFrame(out string) string {
	return stripANSIForLog(latestFrame(out))
}

func frameLines(frame string) []string {
	frame = strings.TrimSuffix(frame, "\r")
	lines := strings.Split(frame, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func buildReview(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "review")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build review: %v\n%s", err, out)
	}
	return bin
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func ptyRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.name", "pty")
	runGit(t, dir, "config", "user.email", "pty@example.com")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".review/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"src/main.go":          "package main\n\nfunc main() {\n\tprintln(\"one\")\n}\n",
		"src/nested/deep.go":   "package nested\n\nvar Deep = 1\n",
		"docs/readme.md":       "# demo\n\nold text\n",
		"src/unchanged.go.txt": "not changed\n",
	}
	for p, content := range files {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "initial")
	for p, content := range map[string]string{
		"src/main.go":        "package main\n\nfunc main() {\n\tprintln(\"two\")\n\tprintln(\"three\")\n}\n",
		"src/nested/deep.go": "package nested\n\nvar Deep = 2\n",
		"docs/readme.md":     "# demo\n\nnew text\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func assertFrame(t *testing.T, frame string, cols, rows int) {
	t.Helper()
	lines := frameLines(frame)
	if len(lines) != rows {
		t.Fatalf("frame has %d lines, want %d\n%s", len(lines), rows, frame)
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > cols {
			t.Fatalf("line %d width %d > cols %d: %q", i, w, cols, line)
		}
	}
	for _, title := range []string{"Explorer"} {
		if !strings.Contains(frame, title) {
			t.Fatalf("frame missing pane title %q\n%s", title, frame)
		}
	}
}

func TestPTYFrameLayoutColorResizeFocusAndRestore(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)
	handoff := filepath.Join(dir, "handoff.json")

	// Seed a pending comment so the queue pane has real content.
	scopeCmd := exec.Command(bin, "scope", "workingtree", "--session", "pty")
	scopeCmd.Dir = dir
	scopeCmd.Env = append(os.Environ(), "GOPROXY=off")
	scopeOut, err := scopeCmd.Output()
	if err != nil {
		t.Fatalf("scope: %v", err)
	}
	var view struct {
		Refs struct {
			To string `json:"to"`
		} `json:"refs"`
	}
	if err := json.Unmarshal(scopeOut, &view); err != nil {
		t.Fatalf("parse scope: %v\n%s", err, scopeOut)
	}
	commentCmd := exec.Command(bin, "comment", "add", "--session", "pty", "--path", "src/main.go",
		"--ref", view.Refs.To, "--start", "2", "--body", "please explain this")
	commentCmd.Dir = dir
	commentCmd.Env = append(os.Environ(), "GOPROXY=off")
	if out, err := commentCmd.CombinedOutput(); err != nil {
		t.Fatalf("comment add: %v\n%s", err, out)
	}

	script := `"$1" tui --scope workingtree --session pty --handoff "$2"; stty -a`
	p := startPTY(t, dir, 120, 40, []string{"TERM=xterm-256color"}, "sh", "-c", script, "sh", bin, handoff)

	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "Explorer") && len(frameLines(f)) == 40
	}, 5*time.Second)

	frame := latestFrame(p.transcript())
	assertFrame(t, frame, 120, 40)
	if strings.Count(frame, "\x1b[38;") == 0 {
		t.Fatalf("no 256-colour sequences in frame:\n%s", frame)
	}
	if strings.Contains(frame, "Comments") {
		t.Fatalf("comments pane should be hidden by default:\n%s", frame)
	}
	p.write("C")
	frame = p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "Comments 1") && strings.Contains(f, "please") && strings.Contains(f, "[stale]")
	}, 3*time.Second)
	if !strings.Contains(frame, "src/") || !strings.Contains(frame, "nested/") {
		t.Fatalf("Explorer pane is not a nested tree:\n%s", frame)
	}

	// Focus switch must restyle the frame.
	before := latestPlainFrame(p.transcript())
	p.write("\t")
	after := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return f != "" && f != before && len(frameLines(f)) == 40
	}, 2*time.Second)
	if latestPlainFrame(after) == before {
		t.Fatal("focus switch did not change the rendered frame")
	}

	// Resize must re-layout to the new exact dimensions.
	p.resize(80, 24)
	resized := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return len(frameLines(f)) == 24 && strings.Contains(f, "Explorer")
	}, 5*time.Second)
	assertFrame(t, latestFrame(resized), 80, 24)
	if strings.Count(latestFrame(resized), "\x1b[38;") == 0 {
		t.Fatal("resized frame lost colour")
	}

	// q writes the handoff, leaves the alternate screen and restores termios.
	p.write("q")
	p.waitExit(5 * time.Second)
	out := p.transcript()
	if !strings.Contains(out, "\x1b[?1049h") || !strings.Contains(out, "\x1b[?1049l") {
		t.Fatal("alternate screen was not entered and left")
	}
	restored := regexp.MustCompile(`(?m)^isig\s+icanon\b.*\becho\b`).FindString(out)
	if restored == "" {
		t.Fatalf("terminal was not restored to cooked mode:\n%s", tail(out, 1200))
	}
	if _, err := os.Stat(handoff); err != nil {
		t.Fatalf("handoff not written: %v", err)
	}
	if strings.Contains(out, "# Review bundle:") {
		t.Fatalf("handoff mode also printed the bundle to stdout")
	}

	// 120x40 frame for the report, ANSI stripped below in the test log only.
	t.Logf("captured 120x40 frame:\n%s", stripANSIForLog(strings.Join(frameLines(frame), "\n")))
}

func TestPTYNoColorAndDumbTermStayAlignedAndMonochrome(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)
	for _, tc := range []struct {
		name string
		env  []string
	}{
		{name: "NO_COLOR", env: []string{"TERM=xterm-256color", "NO_COLOR=1"}},
		{name: "TERM_dumb", env: []string{"TERM=dumb"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handoff := filepath.Join(t.TempDir(), "handoff.json")
			p := startPTY(t, dir, 80, 24, tc.env, bin, "tui", "--scope", "workingtree", "--session", "pty", "--handoff", handoff)
			p.waitFor(func(s string) bool {
				f := latestPlainFrame(s)
				return strings.Contains(f, "Explorer") && len(frameLines(f)) == 24
			}, 5*time.Second)
			frame := latestFrame(p.transcript())
			assertFrame(t, frame, 80, 24)
			if strings.Count(frame, "\x1b[38;") != 0 {
				t.Fatalf("monochrome frame contains colour:\n%q", frame)
			}
			p.write("q")
			p.waitExit(5 * time.Second)
		})
	}
}

func stripANSIForLog(s string) string {
	var b strings.Builder
	inESC := false
	for _, r := range s {
		if inESC {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inESC = false
			}
			continue
		}
		if r == 0x1b {
			inESC = true
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func TestPTYSelectionLoadsWithoutEnter(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)
	handoff := filepath.Join(t.TempDir(), "handoff.json")
	p := startPTY(t, dir, 100, 30, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "workingtree", "--session", "pty2", "--handoff", handoff)
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ docs/readme.md") && strings.Contains(f, "Explorer")
	}, 5*time.Second)
	// One selection move must load the new file without pressing enter. The
	// tree lists src/nested/ before src/main.go, so the next row is deep.go.
	p.write("j")
	updated := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ src/nested/deep.go") && len(frameLines(f)) == 30
	}, 3*time.Second)
	assertFrame(t, latestFrame(updated), 100, 30)
	p.write("q")
	p.waitExit(5 * time.Second)
}

func TestPTYArrowAndModifiedCSIAdvanceExactlyOneFile(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)
	handoff := filepath.Join(t.TempDir(), "handoff.json")
	p := startPTY(t, dir, 100, 30, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "workingtree", "--session", "pty3", "--handoff", handoff)
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ docs/readme.md") && len(frameLines(f)) == 30
	}, 5*time.Second)

	p.write("\x1b[B")
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ src/nested/deep.go") && len(frameLines(f)) == 30
	}, 3*time.Second)
	p.write("\x1b[B")
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ src/main.go") && len(frameLines(f)) == 30
	}, 3*time.Second)

	// A modified CSI (ESC [ 1 ; 5 B) is ctrl+down: it moves exactly one hunk,
	// stays in the same file, and never leaks "1;5B" as printable input.
	p.write("\x1b[1;5B")
	got := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ src/main.go") && strings.Contains(f, "hunk 2/") && len(frameLines(f)) == 30
	}, 3*time.Second)
	if strings.Contains(latestFrame(got), "1;5B") {
		t.Fatal("modified CSI leaked parameter bytes")
	}
	p.write("q")
	p.waitExit(5 * time.Second)
}

func TestPTYInlineMarkerOnCommentedLine(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)
	handoff := filepath.Join(t.TempDir(), "handoff.json")

	scopeCmd := exec.Command(bin, "scope", "workingtree", "--session", "pty4")
	scopeCmd.Dir = dir
	scopeCmd.Env = append(os.Environ(), "GOPROXY=off")
	out, err := scopeCmd.Output()
	if err != nil {
		t.Fatalf("scope: %v", err)
	}
	var view struct {
		Refs struct {
			To string `json:"to"`
		} `json:"refs"`
	}
	if err := json.Unmarshal(out, &view); err != nil {
		t.Fatal(err)
	}
	add := exec.Command(bin, "comment", "add", "--session", "pty4", "--path", "src/main.go",
		"--ref", view.Refs.To, "--start", "4", "--body", "inline-marker")
	add.Dir = dir
	add.Env = append(os.Environ(), "GOPROXY=off")
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("comment add: %v\n%s", err, out)
	}

	p := startPTY(t, dir, 140, 34, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "workingtree", "--session", "pty4", "--handoff", handoff)
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ docs/readme.md") && len(frameLines(f)) == 34
	}, 5*time.Second)
	p.write("j")
	p.write("j")
	frame := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ src/main.go") && strings.Contains(f, "inline-marker") && len(frameLines(f)) == 34
	}, 3*time.Second)
	var commented string
	for _, line := range frameLines(latestFrame(frame)) {
		if strings.Contains(line, "inline-marker") && strings.Contains(line, "two") {
			commented = line
		}
	}
	if commented == "" || !strings.Contains(commented, "▐") {
		t.Fatalf("inline marker not attached to the commented line:\n%s", latestFrame(frame))
	}
	p.write("q")
	p.waitExit(5 * time.Second)
}

func TestPTYHunkNavigationMovesBetweenHunks(t *testing.T) {
	bin := buildReview(t)
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.name", "pty")
	runGit(t, dir, "config", "user.email", "pty@example.com")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".review/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var orig strings.Builder
	for i := 1; i <= 40; i++ {
		orig.WriteString("line-" + fmt.Sprintf("%02d", i) + "-old\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "long.txt"), []byte(orig.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "init")
	// Change two distant regions so only one hunk is visible at a time.
	lines := strings.Split(orig.String(), "\n")
	lines[1] = "line-02-modified"
	lines[37] = "line-38-modified"
	if err := os.WriteFile(filepath.Join(dir, "long.txt"), []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	handoff := filepath.Join(t.TempDir(), "handoff.json")
	p := startPTY(t, dir, 100, 20, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "workingtree", "--session", "pty5", "--handoff", handoff)
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "line-02-modified") && len(frameLines(f)) == 20
	}, 5*time.Second)
	p.write("J")
	frame := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "line-38-modified") && len(frameLines(f)) == 20
	}, 3*time.Second)
	if !strings.Contains(latestFrame(frame), "@@ ") {
		t.Fatalf("hunk header missing after n:\n%s", latestFrame(frame))
	}
	p.write("K")
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "line-02-modified") && len(frameLines(f)) == 20
	}, 3*time.Second)
	p.write("q")
	p.waitExit(5 * time.Second)
}

func TestPTYFileCommentBadgeInQueue(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)
	handoff := filepath.Join(t.TempDir(), "handoff.json")
	p := startPTY(t, dir, 140, 34, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "workingtree", "--session", "pty6", "--handoff", handoff)
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ docs/readme.md") && len(frameLines(f)) == 34
	}, 5*time.Second)
	p.write("cf")
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "comment  docs/readme.md") && len(frameLines(f)) == 34
	}, 3*time.Second)
	p.write("fn")
	p.write("\r")
	p.write("C")
	frame := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "Comments 1") && len(frameLines(f)) == 34
	}, 3*time.Second)
	if !strings.Contains(latestFrame(frame), "[pending]") || !strings.Contains(latestFrame(frame), "[file]") || !strings.Contains(latestFrame(frame), "fn") {
		t.Fatalf("file comment badge/body missing from queue:\n%s", latestFrame(frame))
	}
	if !strings.Contains(latestFrame(frame), "docs/readme.md") {
		t.Fatalf("file comment not anchored to the path:\n%s", latestFrame(frame))
	}
	p.write("q")
	p.waitExit(5 * time.Second)
}

func TestPTYStandaloneDefaultsToWorkingTreeAndLocalSession(t *testing.T) {
	bin := buildReview(t)
	seedTurn := func(t *testing.T, dir, session string) {
		t.Helper()
		snap := exec.Command(bin, "snapshot", "--session", session)
		snap.Dir = dir
		snap.Env = append(os.Environ(), "GOPROXY=off")
		if out, err := snap.CombinedOutput(); err != nil {
			t.Fatalf("snapshot: %v\n%s", err, out)
		}
	}
	t.Run("review no args ignores Pi session and turn snapshots", func(t *testing.T) {
		dir := ptyRepo(t)
		seedTurn(t, dir, "ptyturn")
		p := startPTY(t, dir, 100, 30, []string{"TERM=xterm-256color", "PI_SESSION_ID=ptyturn", "REVIEW_SESSION="}, bin)
		p.waitFor(func(s string) bool {
			f := latestPlainFrame(s)
			return strings.Contains(f, "WORKING TREE") && !strings.Contains(f, "ptyturn") && len(frameLines(f)) == 30
		}, 5*time.Second)
		p.write("i")
		p.waitFor(func(s string) bool {
			f := latestPlainFrame(s)
			return strings.Contains(f, "default/w") && len(frameLines(f)) == 30
		}, 3*time.Second)
		p.write("q")
		p.waitExit(5 * time.Second)
	})
	t.Run("tui no scope uses workingtree", func(t *testing.T) {
		dir := ptyRepo(t)
		seedTurn(t, dir, "ptyfresh")
		p := startPTY(t, dir, 100, 30, []string{"TERM=xterm-256color", "PI_SESSION_ID=ptyfresh", "REVIEW_SESSION="}, bin, "tui")
		p.waitFor(func(s string) bool {
			f := latestPlainFrame(s)
			return strings.Contains(f, "WORKING TREE") && !strings.Contains(f, "ptyfresh") && len(frameLines(f)) == 30
		}, 5*time.Second)
		p.write("i")
		p.waitFor(func(s string) bool {
			f := latestPlainFrame(s)
			return strings.Contains(f, "default/w") && len(frameLines(f)) == 30
		}, 3*time.Second)
		p.write("q")
		p.waitExit(5 * time.Second)
	})
	t.Run("explicit turn stays turn", func(t *testing.T) {
		dir := ptyRepo(t)
		seedTurn(t, dir, "ptyturn")
		p := startPTY(t, dir, 100, 30, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "turn", "--session", "ptyturn")
		p.waitFor(func(s string) bool {
			f := latestPlainFrame(s)
			return strings.Contains(f, "TURN") && strings.Contains(f, "ptyturn") && len(frameLines(f)) == 30
		}, 5*time.Second)
		p.write("q")
		p.waitExit(5 * time.Second)
	})
}

func TestPTYSendWithoutHandoffPrintsBundleToStdout(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)
	snap := exec.Command(bin, "snapshot", "--session", "pty8")
	snap.Dir = dir
	snap.Env = append(os.Environ(), "GOPROXY=off")
	if out, err := snap.CombinedOutput(); err != nil {
		t.Fatalf("snapshot: %v\n%s", err, out)
	}

	p := startPTY(t, dir, 100, 30, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "turn", "--session", "pty8")
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "TURN") && len(frameLines(f)) == 30
	}, 5*time.Second)
	p.write("s")
	p.waitExit(5 * time.Second)
	out := p.transcript()
	if !strings.Contains(out, "\x1b[?1049l") {
		t.Fatal("alternate screen was not left")
	}
	if !strings.Contains(out, "\x1b[?25h") {
		t.Fatalf("cursor was not restored before printing:\n%s", tail(out, 500))
	}
	idx := strings.LastIndex(out, "\x1b[?1049l")
	if idx < 0 {
		t.Fatal("no alt-screen exit")
	}
	stdoutTail := out[idx+len("\x1b[?1049l"):]
	if strings.Count(stdoutTail, "# Review bundle: turn") != 1 {
		t.Fatalf("markdown not printed exactly once:\n%s", stdoutTail)
	}
	if !strings.HasPrefix(strings.TrimSpace(stdoutTail), "# Review bundle: turn") {
		t.Fatalf("stdout after restore contains more than the markdown:\n%q", stdoutTail)
	}
	if strings.Contains(stdoutTail, `"type": "handoff"`) || strings.Contains(stdoutTail, `"bundleId"`) {
		t.Fatalf("handoff JSON leaked to stdout:\n%s", stdoutTail)
	}

	// Cancelling prints nothing.
	p2 := startPTY(t, dir, 100, 30, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "turn", "--session", "pty8")
	p2.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "TURN") && len(frameLines(f)) == 30
	}, 5*time.Second)
	p2.write("q")
	p2.waitExit(5 * time.Second)
	if strings.Contains(p2.transcript(), "# Review bundle: turn") {
		t.Fatal("cancel printed the bundle")
	}
}

func TestPTYEditorHandoffRestoresTerminalAndCursor(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)
	handoff := filepath.Join(t.TempDir(), "handoff.json")
	editorDir := t.TempDir()
	logPath := filepath.Join(editorDir, "args.log")
	script := filepath.Join(editorDir, "nvim")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$EDITOR_LOG\"\nstty -a > \"$EDITOR_LOG.term\"\necho EDITOR-RAN\nsleep 0.2\nexit 0\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"TERM=xterm-256color", "EDITOR=" + script, "EDITOR_LOG=" + logPath}
	p := startPTY(t, dir, 100, 30, env, bin, "tui", "--scope", "workingtree", "--session", "pty9", "--handoff", handoff)
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ docs/readme.md") && len(frameLines(f)) == 30
	}, 5*time.Second)
	p.write("G")
	before := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		if len(frameLines(f)) != 30 {
			return false
		}
		for _, line := range frameLines(f) {
			plain := stripANSIForLog(line)
			if strings.Contains(plain, "▸") && strings.Contains(plain, "new text") {
				return true
			}
		}
		return false
	}, 3*time.Second)
	beforeFrame := latestFrame(before)

	drawsBeforeO := strings.Count(p.transcript(), "\x1b[H")
	p.write("O")
	p.waitFor(func(s string) bool {
		return strings.Count(s, "\x1b[H") > drawsBeforeO && latestFrame(s) == beforeFrame
	}, 3*time.Second)
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("O must not invoke the editor (stat err=%v)", err)
	}

	p.write("E")
	after := p.waitFor(func(s string) bool {
		marker := strings.LastIndex(s, "EDITOR-RAN")
		draw := strings.LastIndex(s, "\x1b[H")
		return marker >= 0 && draw > marker && latestFrame(s) == beforeFrame
	}, 5*time.Second)
	args, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("editor did not run: %v", err)
	}
	if !strings.Contains(string(args), "+3") || !strings.Contains(string(args), "docs/readme.md") {
		t.Fatalf("editor args=%q", string(args))
	}
	term, err := os.ReadFile(logPath + ".term")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^isig\s+icanon\b.*\becho\b`).Match(term) {
		t.Fatalf("terminal was not restored before the editor ran:\n%s", term)
	}
	if latestFrame(after) != beforeFrame {
		t.Fatalf("cockpit did not resume at the same frame")
	}
	p.write("q")
	p.waitExit(5 * time.Second)
	out := p.transcript()
	if !strings.Contains(out, "\x1b[?1049h") || !strings.Contains(out, "\x1b[?1049l") {
		t.Fatal("alternate screen was not restored around the editor handoff")
	}
}

func TestPTYDiffPresentationShowsHunksAndFileHeader(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)
	handoff := filepath.Join(t.TempDir(), "handoff.json")
	p := startPTY(t, dir, 120, 34, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "workingtree", "--session", "pty10", "--handoff", handoff)
	frame := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		plain := stripANSIForLog(f)
		return strings.Contains(plain, "╭─ docs/readme.md") && strings.Contains(plain, "hunk 1/") && len(frameLines(f)) == 34
	}, 5*time.Second)
	plain := stripANSIForLog(latestFrame(frame))
	for _, want := range []string{"+1 -1", "─"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("diff presentation missing %q:\n%s", want, plain)
		}
	}
	p.write("q")
	p.waitExit(5 * time.Second)
}

func TestPTYSearchCrossesAFileBoundary(t *testing.T) {
	bin := buildReview(t)
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.name", "pty")
	runGit(t, dir, "config", "user.email", "pty@example.com")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".review/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alpha.txt"), []byte("keep needle alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "beta.txt"), []byte("keep needle beta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "init")
	if err := os.WriteFile(filepath.Join(dir, "alpha.txt"), []byte("keep needle alpha\nalpha change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "beta.txt"), []byte("keep needle beta\nbeta change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	handoff := filepath.Join(t.TempDir(), "handoff.json")
	p := startPTY(t, dir, 100, 30, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "workingtree", "--session", "ptysearch", "--handoff", handoff)
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ alpha.txt") && len(frameLines(f)) == 30
	}, 5*time.Second)
	p.write("/needle\r")
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ alpha.txt") && strings.Contains(f, "match 1/2")
	}, 3*time.Second)
	p.write("n")
	frame := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ beta.txt") && strings.Contains(f, "match 2/2") && strings.Contains(f, "beta change")
	}, 3*time.Second)
	if !strings.Contains(latestFrame(frame), "beta change") {
		t.Fatalf("search did not select beta content:\n%s", latestFrame(frame))
	}
	p.write("q")
	p.waitExit(5 * time.Second)
}

func TestPTYLayoutsSplitAndAuto(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)

	t.Run("split at 200x40", func(t *testing.T) {
		handoff := filepath.Join(t.TempDir(), "handoff.json")
		p := startPTY(t, dir, 200, 40, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "workingtree", "--session", "ptysplit", "--handoff", handoff)
		p.waitFor(func(s string) bool {
			f := latestPlainFrame(s)
			return strings.Contains(f, "╭─ docs/readme.md") && len(frameLines(f)) == 40
		}, 5*time.Second)
		p.write("v")
		frame := p.waitFor(func(s string) bool {
			f := stripANSIForLog(latestFrame(s))
			return strings.Contains(f, "layout: split") && strings.Contains(f, "old text") && strings.Contains(f, "new text")
		}, 3*time.Second)
		plain := stripANSIForLog(latestFrame(frame))
		found := false
		for _, line := range strings.Split(plain, "\n") {
			if strings.Contains(line, "old text") && strings.Contains(line, "new text") && strings.Contains(line, "│") {
				found = true
			}
		}
		if !found {
			t.Fatalf("split did not render two number columns with a separator:\n%s", plain)
		}
		p.write("q")
		p.waitExit(5 * time.Second)
	})

	t.Run("auto at 100x40 chooses stacked", func(t *testing.T) {
		handoff := filepath.Join(t.TempDir(), "handoff.json")
		p := startPTY(t, dir, 100, 40, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "workingtree", "--session", "ptyauto", "--handoff", handoff)
		p.waitFor(func(s string) bool {
			f := latestPlainFrame(s)
			return strings.Contains(f, "╭─ docs/readme.md") && len(frameLines(f)) == 40
		}, 5*time.Second)
		p.write("vvv")
		frame := p.waitFor(func(s string) bool {
			return strings.Contains(stripANSIForLog(latestFrame(s)), "auto (stacked)")
		}, 3*time.Second)
		plain := stripANSIForLog(latestFrame(frame))
		for _, line := range strings.Split(plain, "\n") {
			if strings.Contains(line, "old text") && strings.Contains(line, "new text") {
				t.Fatalf("auto at 100 cols rendered split instead of stacked:\n%s", plain)
			}
		}
		p.write("q")
		p.waitExit(5 * time.Second)
	})
}

func TestPTYWatchReloadsWorkingTreeAfterTheWorktreeSettles(t *testing.T) {
	bin := buildReview(t)
	dir := ptyRepo(t)
	handoff := filepath.Join(t.TempDir(), "handoff.json")
	p := startPTY(t, dir, 120, 34, []string{"TERM=xterm-256color"}, bin, "tui", "--scope", "workingtree", "--watch", "--session", "ptywatch", "--handoff", handoff)
	p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "╭─ docs/readme.md") && len(frameLines(f)) == 34
	}, 8*time.Second)
	if err := os.WriteFile(filepath.Join(dir, "docs", "readme.md"), []byte("# demo\n\nnew text\nWATCH-ME\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	frame := p.waitFor(func(s string) bool {
		f := latestPlainFrame(s)
		return strings.Contains(f, "watch: workingtree reloaded") && len(frameLines(f)) == 34
	}, 10*time.Second)
	plain := stripANSIForLog(latestFrame(frame))
	if !strings.Contains(plain, "WATCH-ME") || !strings.Contains(plain, "╭─ docs/readme.md") {
		t.Fatalf("watch reload missing the new worktree content:\n%s", plain)
	}
	assertFrame(t, latestFrame(frame), 120, 34)
	p.write("q")
	p.waitExit(5 * time.Second)
}
