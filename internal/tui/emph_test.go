package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"reviewcli.dev/review/internal/wire"
)

func sliceCells(t *testing.T, s string, sp span) string {
	t.Helper()
	var b strings.Builder
	col := 0
	for _, r := range s {
		w := ansi.StringWidth(string(r))
		if col >= sp.start && col+w <= sp.end {
			b.WriteRune(r)
		}
		col += w
	}
	return b.String()
}

func TestTokenizeWordsSplitsOnWordBoundaries(t *testing.T) {
	got := tokenizeWords("foo(x) := 1")
	want := []string{"foo", "(", "x", ")", " ", ":", "=", " ", "1"}
	if len(got) != len(want) {
		t.Fatalf("tokens=%q want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tokens=%q want %q", got, want)
		}
	}
}

func TestEmphPairMarksOnlyChangedWords(t *testing.T) {
	oldText := "\tprintln(\"old\")"
	newText := "\tprintln(\"new\")"
	oldSpans, newSpans, dist := emphPair(oldText, newText)
	if dist > emphMaxDistance {
		t.Fatalf("distance=%.2f, lines should be homologous", dist)
	}
	if len(oldSpans) != 1 || len(newSpans) != 1 {
		t.Fatalf("oldSpans=%v newSpans=%v, want one span each", oldSpans, newSpans)
	}
	if got := sliceCells(t, expandTabs(oldText), oldSpans[0]); got != "old" {
		t.Fatalf("old span covers %q want %q", got, "old")
	}
	if got := sliceCells(t, expandTabs(newText), newSpans[0]); got != "new" {
		t.Fatalf("new span covers %q want %q", got, "new")
	}
}

func TestEmphPairTrimsWhitespaceAtSpanEdges(t *testing.T) {
	oldText := "value = alpha + beta"
	newText := "value = alpha + beta + gamma"
	_, newSpans, _ := emphPair(oldText, newText)
	if len(newSpans) != 1 {
		t.Fatalf("newSpans=%v, want one span", newSpans)
	}
	if got := sliceCells(t, newText, newSpans[0]); got != "+ gamma" {
		t.Fatalf("span covers %q want %q", got, "+ gamma")
	}
}

func TestHunkEmphasisRejectsUnrelatedLines(t *testing.T) {
	if _, _, dist := emphPair("rm -rf build", "func main() { listen() }"); dist <= emphMaxDistance {
		t.Fatalf("distance=%.2f, unrelated lines must exceed %.1f", dist, emphMaxDistance)
	}
	lines := []wire.DiffLine{
		{Kind: "del", OldLine: 1, Text: "rm -rf build"},
		{Kind: "add", NewLine: 1, Text: "func main() { listen() }"},
	}
	if emph := hunkEmphasis(lines); len(emph) != 0 {
		t.Fatalf("unrelated lines got emphasis: %+v", emph)
	}
}

func TestHunkEmphasisPairsBlocksInOrder(t *testing.T) {
	lines := []wire.DiffLine{
		{Kind: "context", OldLine: 1, NewLine: 1, Text: "package main"},
		{Kind: "del", OldLine: 2, Text: "a := 1"},
		{Kind: "add", NewLine: 2, Text: "a := 2"},
		{Kind: "add", NewLine: 3, Text: "b := 9"},
	}
	emph := hunkEmphasis(lines)
	if len(emph[1].spans) == 0 || len(emph[2].spans) == 0 {
		t.Fatalf("paired lines lost emphasis: %+v", emph)
	}
	if len(emph[3].spans) != 0 {
		t.Fatalf("unpaired added line got emphasis: %+v", emph[3])
	}
	if _, ok := emph[0]; ok {
		t.Fatalf("context line got emphasis")
	}
}

func TestOverlayEmphBgKeepsHighlightAcrossReset(t *testing.T) {
	styled := "\x1b[38;5;114mkeep \x1b[0m\x1b[38;5;203mchanged\x1b[0m tail"
	spans := []span{{start: 5, end: 12}}
	out := overlayEmphBg(styled, spans, cAddEmph, "22")
	if !strings.Contains(out, "\x1b[48;5;34m") {
		t.Fatalf("emphasis background missing: %q", out)
	}
	if !strings.Contains(out, "\x1b[22m\x1b[48;5;22m") {
		t.Fatalf("base background not restored: %q", out)
	}
	if got := ansi.Strip(out); got != ansi.Strip(styled) {
		t.Fatalf("visible text changed: %q", got)
	}
	// Every reset inside the span must be followed by the emphasis style again.
	inside := out[strings.Index(out, "changed")-len("\x1b[48;5;34m\x1b[1m"):]
	if !strings.Contains(inside, "\x1b[1m") {
		t.Fatalf("bold lost inside span: %q", out)
	}
}

func TestRenderEmphasisesChangedWordsOnly(t *testing.T) {
	setColorProfile(true)
	t.Cleanup(func() { setColorProfile(false) })
	frame := Render(richState())
	plain := ansi.Strip(frame)
	if !strings.Contains(plain, "println(\"old\")") {
		t.Fatalf("removed line missing:\n%s", plain)
	}
	if !strings.Contains(frame, "\x1b[48;5;124m") {
		t.Fatalf("removed emphasis background missing")
	}
	if !strings.Contains(frame, "\x1b[48;5;34m") {
		t.Fatalf("added emphasis background missing")
	}
	for _, bg := range []string{"\x1b[48;5;22m", "\x1b[48;5;52m"} {
		if strings.Contains(frame, bg) {
			t.Fatalf("diff line still tinted end to end (%s)", bg)
		}
	}
}
