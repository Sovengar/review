package tui

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// borderGlyph is the set of box-drawing characters that must always carry an
// explicit colour. A reset left over from an embedded title must not leak the
// terminal default (white) into the rest of a border line.
const borderGlyphs = "─│╭╮╰╯"

// uncoloredBorder reports the first border glyph drawn while no SGR colour is
// active, with a snippet of its line for the failure message.
func uncoloredBorder(frame string) (string, bool) {
	for _, line := range strings.Split(frame, "\n") {
		active := false
		for i := 0; i < len(line); {
			if line[i] == 0x1b {
				end := strings.IndexByte(line[i:], 'm')
				if end < 0 {
					break
				}
				seq := line[i+2 : i+end]
				active = !(seq == "" || seq == "0")
				i += end + 1
				continue
			}
			r, size := utf8.DecodeRuneInString(line[i:])
			if strings.ContainsRune(borderGlyphs, r) && !active {
				start := i - 60
				if start < 0 {
					start = 0
				}
				return line[start:minInt(i+size, len(line))], true
			}
			i += size
		}
	}
	return "", false
}

// A file header embeds colour in the pane title, and a footer badge does the
// same on the bottom border. Neither may leave the rest of the border in the
// terminal default colour.
func TestColoredPaneContentKeepsBorderColour(t *testing.T) {
	setColorProfile(true)
	_, m := fixture(t)
	m.State.Width, m.State.Height = 100, 26
	m.State.Color = true
	m.State.FileCursor = 0
	m.LoadSelection()

	cases := map[string]State{
		"file header":         m.State,
		"agent replies shown": func() State { s := m.State; s.AgentReplies = true; return s }(),
		"comments overlay": func() State {
			s := m.State
			s.HiddenQueue = false
			s.Focus = PaneQueue
			return s
		}(),
		"editor open": func() State { s := m.State; s.Editor = true; return s }(),
		"rich fixture": func() State {
			s := richState()
			s.Width, s.Height, s.Color = 110, 30, true
			return s
		}(),
	}
	for name, st := range cases {
		t.Run(name, func(t *testing.T) {
			if where, bad := uncoloredBorder(Render(st)); bad {
				t.Fatalf("border glyph lost its colour: %q", where)
			}
		})
	}
}
