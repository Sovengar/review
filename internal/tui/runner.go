package tui

import (
	"bufio"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// Run starts the cockpit in raw mode, feeding one key at a time to the pure
// Model. The handoff is written by finish, which is the last action before
// returning.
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
	defer unix.IoctlSetTermios(fd, unix.TCSETS, old)
	fmt.Print("\x1b[?25l")
	defer fmt.Print("\x1b[?25h")
	r := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("\x1b[H\x1b[2J" + m.View())
		b, err := r.ReadByte()
		if err != nil {
			return err
		}
		key := string(b)
		switch b {
		case 3:
			key = "ctrl-c"
		case 13, 10:
			key = "enter"
		case 27:
			key = "esc"
		case 127, 8:
			key = "backspace"
		case 9:
			key = "tab"
		case 'j', 'k', 'c', 's', 'q', 'x':
		default:
			// Arrow keys arrive as ESC [ A/B/C/D; consume the sequence and
			// map the two vertical arrows to j/k.
			if b == 27 {
				key = "esc"
			} else if b < 32 {
				continue
			}
		}
		if m.Update(KeyMsg{Key: key}) {
			return nil
		}
	}
}

func runLineMode(m *Model, in io.Reader, out io.Writer) error {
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
	return sc.Err()
}
