package tui

import (
	"bufio"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

// decodeKeys drives the real byte reader and the real decoder, applying the
// same lone-ESC-at-end rule the runner uses (timeout with nothing following).
func decodeKeys(input string, editor bool) []string {
	r := bufio.NewReader(strings.NewReader(input))
	d := &keyDecoder{editor: editor}
	var keys []string
	for {
		b, err := r.ReadByte()
		if err != nil {
			if d.Pending() == decEsc {
				keys = append(keys, "esc")
			}
			d.reset()
			return keys
		}
		keys = append(keys, d.Feed(b)...)
	}
}

func TestArrowSequencesAdvanceExactlyOnce(t *testing.T) {
	for n := 1; n <= 60; n++ {
		got := decodeKeys(strings.Repeat("\x1b[B", n), false)
		if len(got) != n {
			t.Fatalf("%d down arrows produced %d keys: %q", n, len(got), got)
		}
		for _, k := range got {
			if k != "j" {
				t.Fatalf("down arrow decoded as %q", k)
			}
		}
	}
	if got := decodeKeys(strings.Repeat("\x1b[A", 7), false); len(got) != 7 {
		t.Fatalf("up arrows produced %d keys", len(got))
	}
}

func TestCSIParametersAndModifiedKeysAreConsumedAtomically(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"\x1b[1;5B", []string{"ctrl-down"}},
		{"\x1b[1;5A", []string{"ctrl-up"}},
		{"\x1b[1;2A", []string{"k"}},
		{"\x1b[1;5C", []string{"l"}},
		{"\x1b[1;5D", []string{"h"}},
		{"\x1b[5~", []string{"pageup"}},
		{"\x1b[6~", []string{"pagedown"}},
		{"\x1b[6;5~", []string{"pagedown"}},
		{"\x1b[H", []string{"home"}},
		{"\x1b[1~", []string{"home"}},
		{"\x1b[7~", []string{"home"}},
		{"\x1b[F", []string{"end"}},
		{"\x1b[4~", []string{"end"}},
		{"\x1b[8~", []string{"end"}},
		{"\x1bOA", []string{"k"}},
		{"\x1bOB", []string{"j"}},
		{"\x1bOH", []string{"home"}},
		{"\x1b[99X", nil},
		{"\x1b[?25l", nil},
		{"\x1b[1;5", nil},
		{"\x1b", []string{"esc"}},
		{"\x1bq", []string{"esc", "q"}},
		{"abc", []string{"a", "b", "c"}},
	}
	for _, tc := range cases {
		got := decodeKeys(tc.in, false)
		if len(got) != len(tc.want) {
			t.Fatalf("%q decoded as %q, want %q", tc.in, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%q decoded as %q, want %q", tc.in, got, tc.want)
			}
		}
	}
}

func TestDecoderKeepsEditorCharacters(t *testing.T) {
	if got := decodeKeys("npx", true); strings.Join(got, "") != "npx" {
		t.Fatalf("editor bytes=%q", got)
	}
	_, m := fixture(t)
	m.State.Focus = PaneContent
	m.State.Editor = true
	m.Update(KeyMsg{Key: "n"})
	m.Update(KeyMsg{Key: "p"})
	if m.State.EditorText != "np" {
		t.Fatalf("n/p did not insert in the editor: %q", m.State.EditorText)
	}
}

func TestPageKeysMoveByOnePage(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneContent
	m.State.File = wire.File{Lines: make([]wire.FileLine, 40)}
	m.Update(KeyMsg{Key: "pagedown"})
	if m.State.LineCursor != 10 {
		t.Fatalf("pagedown cursor=%d", m.State.LineCursor)
	}
	m.Update(KeyMsg{Key: "pageup"})
	if m.State.LineCursor != 0 {
		t.Fatalf("pageup cursor=%d", m.State.LineCursor)
	}
}
