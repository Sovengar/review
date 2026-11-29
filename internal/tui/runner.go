package tui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
	"github.com/muesli/termenv"
	"golang.org/x/sys/unix"

	"reviewcli.dev/review/internal/review"
)

const (
	enterAltScreen = "\x1b[?1049h"
	leaveAltScreen = "\x1b[?1049l"
	hideCursor     = "\x1b[?25l"
	showCursor     = "\x1b[?25h"
)

// pickSize merges the sizes reported by every tty the cockpit can reach. The
// smallest value wins, because a frame bigger than the tty that paints it wraps
// every line: the screen then repeats rows, clips the top and looks corrupted.
func pickSize(sizes [][2]int) (int, int) {
	w, h := 0, 0
	for _, s := range sizes {
		if s[0] <= 0 || s[1] <= 0 {
			continue
		}
		if w == 0 || s[0] < w {
			w = s[0]
		}
		if h == 0 || s[1] < h {
			h = s[1]
		}
	}
	return w, h
}

// querySize asks every tty the cockpit can reach. stdout is the surface that
// gets painted, stdin is where the keys come from, /dev/tty covers a redirected
// stdio, and a wrapper can size each of them differently.
func querySize() (int, int) {
	var sizes [][2]int
	for _, f := range []*os.File{os.Stdout, os.Stderr, os.Stdin} {
		if w, h, err := term.GetSize(f.Fd()); err == nil {
			sizes = append(sizes, [2]int{w, h})
		}
	}
	if tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
		if w, h, err := term.GetSize(tty.Fd()); err == nil {
			sizes = append(sizes, [2]int{w, h})
		}
		_ = tty.Close()
	}
	return pickSize(sizes)
}

func printInputClosed() {
	fmt.Fprintln(os.Stderr, "review: input closed; no handoff written (cancel)")
}

func colorEnabled() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return false
	}
	return true
}

type inputEvent struct {
	b   byte
	err error
}

func readInput(r *bufio.Reader, out chan<- inputEvent) {
	for {
		b, err := r.ReadByte()
		if err != nil {
			out <- inputEvent{err: err}
			return
		}
		out <- inputEvent{b: b}
	}
}

// Run starts the cockpit in raw mode, feeding one key at a time to the pure
// Model. The handoff is written by finish, which is the last action before
// returning. A defer restores the terminal, so panics and early returns leave
// neither raw mode nor the alternate screen behind.
func Run(svc Service, session string, scope review.Scope, handoffPath, delivery string, finish func(action string, sp review.Scope) error) error {
	return run(svc, session, scope, handoffPath, delivery, finish, nil, false)
}

// RunWithEditor behaves like Run and additionally handles "E" by suspending the
// renderer, restoring the terminal, running editor with stdio inherited, then
// resuming the exact same state.
func RunWithEditor(svc Service, session string, scope review.Scope, handoffPath, delivery string, finish func(action string, sp review.Scope) error, editor func(path string, line int) error) error {
	return run(svc, session, scope, handoffPath, delivery, finish, editor, false)
}

// WatchService is the optional capability behind --watch. The TUI never runs
// git itself; it asks the core for a worktree fingerprint and re-opens scope.
type WatchService interface {
	WorktreeFingerprint() (string, error)
}

// ScopeWatcher is the optional capability behind the live turn and session
// scopes. ScopeToken must be cheap and must never create a snapshot: the
// cockpit polls it, and a changed token means a new snapshot or turn boundary.
type ScopeWatcher interface {
	ScopeToken(sp review.Scope) string
}

// CommentWatcher is the optional capability behind live comments: an agent
// note written from another process must appear without a keypress.
type CommentWatcher interface {
	CommentsToken() string
}

// RunWithEditorWatch behaves like RunWithEditor and, when watch is true,
// reloads the workingtree scope after the worktree settles.
func RunWithEditorWatch(svc Service, session string, scope review.Scope, handoffPath, delivery string, finish func(action string, sp review.Scope) error, editor func(path string, line int) error, watch bool, opts ...Option) error {
	return run(svc, session, scope, handoffPath, delivery, finish, editor, watch, opts...)
}

func run(svc Service, session string, scope review.Scope, handoffPath, delivery string, finish func(action string, sp review.Scope) error, editor func(path string, line int) error, watch bool, opts ...Option) error {
	m, err := NewModelScope(svc, session, scope, handoffPath, delivery, opts...)
	if err != nil {
		return err
	}
	m.Finish = finish
	fd := int(os.Stdin.Fd())
	old, termErr := unix.IoctlGetTermios(fd, unix.TCGETS)
	if termErr != nil {
		return runLineMode(m, os.Stdin, os.Stdout)
	}
	raw := *old
	raw.Iflag &^= unix.ICRNL | unix.IXON
	raw.Lflag &^= unix.ICANON | unix.ECHO | unix.ISIG
	raw.Cc[unix.VMIN] = 1
	raw.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return runLineMode(m, os.Stdin, os.Stdout)
	}

	m.State.Color = colorEnabled()
	setColorProfile(m.State.Color)
	if w, h := querySize(); w > 0 && h > 0 {
		m.State.Width, m.State.Height = w, h
	}

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			fmt.Fprint(os.Stdout, showCursor+leaveAltScreen)
			_ = unix.IoctlSetTermios(fd, unix.TCSETS, old)
		})
	}
	defer cleanup()

	sigCh := make(chan os.Signal, 8)
	signal.Notify(sigCh, unix.SIGWINCH, unix.SIGINT, unix.SIGTERM)
	defer signal.Stop(sigCh)

	fmt.Fprint(os.Stdout, enterAltScreen+hideCursor+"\x1b[2J")
	draw := func() {
		if w, h := querySize(); w > 0 && h > 0 && (w != m.State.Width || h != m.State.Height) {
			m.State.Width, m.State.Height = w, h
			// The frame has to fill the new screen exactly, so wipe the old one:
			// rows painted at the previous width would survive as ghosts.
			fmt.Fprint(os.Stdout, "\x1b[2J")
		}
		fmt.Fprint(os.Stdout, "\x1b[H"+m.View())
	}

	var watchCh <-chan time.Time
	var watchTicker *time.Ticker
	var scopeCh <-chan time.Time
	var scopeTicker *time.Ticker
	var lastFingerprint string
	var settleAt time.Time
	// Turn and session scopes follow the agent without --watch: their refs are
	// immutable once written, so a poll only compares ref names.
	if _, ok := svc.(ScopeWatcher); ok {
		scopeTicker = time.NewTicker(500 * time.Millisecond)
		defer scopeTicker.Stop()
		scopeCh = scopeTicker.C
	}
	if watch {
		ws, ok := svc.(WatchService)
		if !ok {
			cleanup()
			return fmt.Errorf("review: watch is not supported by this service")
		}
		fp, err := ws.WorktreeFingerprint()
		if err != nil {
			cleanup()
			return err
		}
		lastFingerprint = fp
		watchTicker = time.NewTicker(250 * time.Millisecond)
		defer watchTicker.Stop()
		watchCh = watchTicker.C
	}
	draw()

	events := make(chan inputEvent, 64)
	go readInput(bufio.NewReader(os.Stdin), events)

	var escTimer, loadTimer <-chan time.Time
	decoder := &keyDecoder{}
	finishKey := func(key string) bool {
		if m.Update(KeyMsg{Key: key}) {
			return true
		}
		if m.SelectionPending() {
			loadTimer = time.After(60 * time.Millisecond)
		}
		draw()
		return false
	}
	dispatch := func(keys []string) (done bool) {
		for _, key := range keys {
			if key == "E" && editor != nil && !m.State.Editor {
				path, line, err := m.EditorTarget()
				if err != nil {
					m.State.Message = err.Error()
					draw()
					continue
				}
				// Stop the renderer and give the terminal back to the editor.
				fmt.Fprint(os.Stdout, showCursor+leaveAltScreen)
				_ = unix.IoctlSetTermios(fd, unix.TCSETS, old)
				editorErr := editor(path, line)
				// Resume exactly where the cockpit left off.
				_ = unix.IoctlSetTermios(fd, unix.TCSETS, &raw)
				fmt.Fprint(os.Stdout, enterAltScreen+hideCursor+"\x1b[2J")
				if editorErr != nil {
					m.State.Message = "editor: " + editorErr.Error()
				}
				draw()
				continue
			}
			if finishKey(key) {
				return true
			}
		}
		return false
	}

	for {
		select {
		case sig := <-sigCh:
			if sig == unix.SIGWINCH {
				draw()
				continue
			}
			cleanup()
			return fmt.Errorf("review: interrupted by %s", sig)
		case <-loadTimer:
			loadTimer = nil
			m.LoadSelection()
			draw()
		case <-escTimer:
			escTimer = nil
			if decoder.Pending() == decEsc {
				decoder.reset()
				if finishKey("esc") {
					return nil
				}
				continue
			}
			// An incomplete CSI/SS3 sequence is consumed and ignored.
			decoder.reset()
		case <-scopeCh:
			// The model owns the live decision: it knows which kind it fell
			// back from and whether a snapshot really moved the scope.
			if m.Follow() {
				draw()
			}
		case <-watchCh:
			if m.State.Editor || m.State.SearchEditing {
				continue
			}
			ws := svc.(WatchService)
			fp, err := ws.WorktreeFingerprint()
			if err != nil {
				m.State.Message = "watch: " + err.Error()
				draw()
				continue
			}
			if fp != lastFingerprint {
				lastFingerprint = fp
				settleAt = time.Now()
				continue
			}
			if !settleAt.IsZero() && time.Since(settleAt) >= 300*time.Millisecond {
				settleAt = time.Time{}
				if m.State.Scope == review.ScopeWorkingTree {
					m.switchScope(review.ScopeOf(review.ScopeWorkingTree))
					m.State.Message = "watch: workingtree reloaded"
					draw()
				}
			}
		case ev := <-events:
			if ev.err != nil {
				if ev.err == io.EOF {
					printInputClosed()
					return nil
				}
				return ev.err
			}
			decoder.editor = m.State.Editor
			keys := decoder.Feed(ev.b)
			if decoder.Pending() != decNone {
				escTimer = time.After(40 * time.Millisecond)
			} else {
				escTimer = nil
			}
			if dispatch(keys) {
				return nil
			}
		}
	}
}

const (
	decNone = iota
	decEsc
	decCSI
	decSS3
)

// keyDecoder consumes a byte stream and emits whole key names. CSI sequences
// (ESC [ <params> <final>) and SS3 sequences are consumed atomically: the
// parameter bytes never reach the model as printable keys. Unrecognised or
// malformed sequences are swallowed.
type keyDecoder struct {
	editor bool
	state  int
	params []byte
}

func (d *keyDecoder) Pending() int { return d.state }

func (d *keyDecoder) reset() {
	d.state = decNone
	d.params = d.params[:0]
}

func (d *keyDecoder) Feed(b byte) []string {
	switch d.state {
	case decNone:
		if b == 0x1b {
			d.state = decEsc
			return nil
		}
		if k := keyForByte(b, d.editor); k != "" {
			return []string{k}
		}
		return nil
	case decEsc:
		switch b {
		case '[':
			d.state = decCSI
			d.params = d.params[:0]
			return nil
		case 'O':
			d.state = decSS3
			return nil
		case 0x1b:
			// A repeated ESC restarts the lone-ESC timeout.
			return nil
		default:
			d.state = decNone
			keys := []string{"esc"}
			if k := keyForByte(b, d.editor); k != "" {
				keys = append(keys, k)
			}
			return keys
		}
	case decCSI:
		if b >= 0x40 && b <= 0x7e {
			d.state = decNone
			if k := csiKey(string(d.params), b); k != "" {
				return []string{k}
			}
			return nil
		}
		if b >= 0x20 && b <= 0x3f {
			d.params = append(d.params, b)
			return nil
		}
		d.state = decNone
		return nil
	case decSS3:
		d.state = decNone
		switch b {
		case 'A':
			return []string{"k"}
		case 'B':
			return []string{"j"}
		case 'C':
			return []string{"l"}
		case 'D':
			return []string{"h"}
		case 'H':
			return []string{"home"}
		case 'F':
			return []string{"end"}
		}
		return nil
	}
	return nil
}

func csiKey(params string, final byte) string {
	modified := func(code string) bool {
		for _, part := range strings.Split(params, ";") {
			if part == code {
				return true
			}
		}
		return false
	}
	switch final {
	case 'A':
		if modified("5") {
			return "ctrl-up"
		}
		return "k"
	case 'B':
		if modified("5") {
			return "ctrl-down"
		}
		return "j"
	case 'C':
		return "l"
	case 'D':
		return "h"
	case 'H':
		return "home"
	case 'F':
		return "end"
	case '~':
		first := params
		if i := strings.IndexByte(first, ';'); i >= 0 {
			first = first[:i]
		}
		switch first {
		case "1", "7":
			return "home"
		case "4", "8":
			return "end"
		case "5":
			return "pageup"
		case "6":
			return "pagedown"
		}
	}
	return ""
}

func setColorProfile(enabled bool) {
	if enabled {
		lipgloss.SetColorProfile(termenv.ANSI256)
		return
	}
	lipgloss.SetColorProfile(termenv.Ascii)
}

func keyForByte(b byte, editor bool) string {
	switch b {
	case 3:
		return "ctrl-c"
	case 9:
		return "tab"
	case 10:
		if editor {
			return "newline"
		}
		return "enter"
	case 13:
		return "enter"
	case 127, 8:
		return "backspace"
	}
	if b >= 32 && b < 127 {
		return string(b)
	}
	return ""
}

func runLineMode(m *Model, in io.Reader, out io.Writer) error {
	m.State.Color = false
	fmt.Fprintln(out, "terminal raw mode unavailable; type keys followed by enter")
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		fmt.Fprintln(out, m.View())
		line := sc.Text()
		if line == "" {
			line = "enter"
		}
		if m.Update(KeyMsg{Key: line}) {
			return nil
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	printInputClosed()
	return nil
}
