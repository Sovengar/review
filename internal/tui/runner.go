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
)

const (
	enterAltScreen = "\x1b[?1049h"
	leaveAltScreen = "\x1b[?1049l"
	hideCursor     = "\x1b[?25l"
	showCursor     = "\x1b[?25h"
)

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
func Run(svc Service, session, scope, handoffPath, delivery string, finish func(action string) error) error {
	m, err := NewModel(svc, session, scope, handoffPath, delivery)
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
	if w, h, err := term.GetSize(uintptr(fd)); err == nil {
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
		if w, h, err := term.GetSize(uintptr(fd)); err == nil && w > 0 && h > 0 {
			m.State.Width, m.State.Height = w, h
		}
		fmt.Fprint(os.Stdout, "\x1b[H"+m.View())
	}
	draw()

	events := make(chan inputEvent, 64)
	go readInput(bufio.NewReader(os.Stdin), events)

	var escPending, escSeq bool
	var escTimer, loadTimer <-chan time.Time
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
			escPending, escSeq, escTimer = false, false, nil
			if finishKey("esc") {
				return nil
			}
		case ev := <-events:
			if ev.err != nil {
				if ev.err == io.EOF {
					printInputClosed()
					return nil
				}
				return ev.err
			}
			b := ev.b
			if escPending {
				if !escSeq && b == '[' {
					escSeq = true
					continue
				}
				if escSeq {
					escPending, escSeq, escTimer = false, false, nil
					switch b {
					case 'A':
						if finishKey("k") {
							return nil
						}
					case 'B':
						if finishKey("j") {
							return nil
						}
					}
					continue
				}
				escPending, escTimer = false, nil
				if finishKey("esc") {
					return nil
				}
			}
			if b == 27 {
				escPending, escSeq, escTimer = true, false, time.After(40*time.Millisecond)
				continue
			}
			key := keyForByte(b, m.State.Editor)
			if key == "" {
				continue
			}
			if finishKey(key) {
				return nil
			}
		}
	}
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
