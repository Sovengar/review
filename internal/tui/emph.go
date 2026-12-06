package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"reviewcli.dev/review/internal/wire"
)

// Within-line emphasis follows delta's algorithm (dandavison/delta): the two
// sides of a homologous minus/plus line pair are tokenised, aligned with
// Needleman-Wunsch, and the sections that no operation can match are the only
// ones painted with the emphasis style. Everything else keeps the plain line
// background, so the eye lands on the words that actually changed.
const (
	emphDeletionCost   = 2
	emphInsertionCost  = 2
	emphInitialPenalty = 1
	emphMaxDistance    = 0.6
	emphMaxBlock       = 400 // skip the quadratic pairing on absurd hunks
	emphNoMatch        = 1 << 30
)

// span is a half-open range of terminal cells inside one rendered line.
type span struct{ start, end int }

// emphInfo carries the emphasis spans computed for one diff line.
type emphInfo struct{ spans []span }

type alignOp int

const (
	opNoOp alignOp = iota
	opDeletion
	opInsertion
)

type alignCell struct {
	parent int
	op     alignOp
	cost   int
}

// alignment is delta's Needleman-Wunsch table: x runs along the top edge, y
// down the left edge, and every cell remembers the cheapest way to reach it.
// Starting a new run of changes costs emphInitialPenalty on top of the basic
// operation cost, so adjacent changes group together.
type alignment struct {
	x      []string
	y      []string
	table  []alignCell
	stride int
}

func newAlignment(x, y []string) *alignment {
	a := &alignment{x: x, y: y, stride: len(x) + 1}
	a.table = make([]alignCell, a.stride*(len(y)+1))
	for i := 1; i <= len(x); i++ {
		a.table[i] = alignCell{parent: 0, op: opDeletion, cost: i*emphDeletionCost + emphInitialPenalty}
	}
	for j := 1; j <= len(y); j++ {
		a.table[j*a.stride] = alignCell{parent: 0, op: opInsertion, cost: j*emphInsertionCost + emphInitialPenalty}
	}
	for i := 0; i < len(x); i++ {
		for j := 0; j < len(y); j++ {
			left := a.index(i, j+1)
			diag := a.index(i, j)
			up := a.index(i+1, j)
			noOpCost := emphNoMatch
			if x[i] == y[j] {
				noOpCost = a.table[diag].cost
			}
			candidates := [3]alignCell{
				{parent: up, op: opInsertion, cost: a.mismatchCost(up, emphInsertionCost)},
				{parent: left, op: opDeletion, cost: a.mismatchCost(left, emphDeletionCost)},
				{parent: diag, op: opNoOp, cost: noOpCost},
			}
			best := candidates[0]
			for _, c := range candidates[1:] {
				if c.cost < best.cost {
					best = c
				}
			}
			a.table[a.index(i+1, j+1)] = best
		}
	}
	return a
}

func (a *alignment) index(i, j int) int { return j*a.stride + i }

func (a *alignment) mismatchCost(parent, basic int) int {
	cost := a.table[parent].cost + basic
	if a.table[parent].op == opNoOp {
		cost += emphInitialPenalty
	}
	return cost
}

type coalescedOp struct {
	op alignOp
	n  int
}

func (a *alignment) coalesced() []coalescedOp {
	if len(a.x) == 0 || len(a.y) == 0 {
		return nil
	}
	var ops []alignOp
	for cell := a.index(len(a.x), len(a.y)); ; {
		ops = append(ops, a.table[cell].op)
		parent := a.table[cell].parent
		if parent == 0 {
			break
		}
		cell = parent
	}
	// The table is read backwards; reverse into forward order.
	for i, j := 0, len(ops)-1; i < j; i, j = i+1, j-1 {
		ops[i], ops[j] = ops[j], ops[i]
	}
	out := make([]coalescedOp, 0, len(ops))
	for _, op := range ops {
		if n := len(out); n > 0 && out[n-1].op == op {
			out[n-1].n++
			continue
		}
		out = append(out, coalescedOp{op: op, n: 1})
	}
	return out
}

// tokenizeWords mirrors delta's default --word-diff-regex of \w+: word runs
// stay together, everything else is a single-rune token.
func tokenizeWords(s string) []string {
	tokens := make([]string, 0, len(s)/3)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if isWordRune(r) {
			j := i + size
			for j < len(s) {
				r2, size2 := utf8.DecodeRuneInString(s[j:])
				if !isWordRune(r2) {
					break
				}
				j += size2
			}
			tokens = append(tokens, s[i:j])
			i = j
			continue
		}
		tokens = append(tokens, s[i:i+size])
		i += size
	}
	return tokens
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// expandTabs matches the tab expansion performed by highlightLine and fit, so
// cell offsets computed here line up with the rendered frame.
func expandTabs(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

// emphPair returns the changed sections of a removed and an added line, plus
// the distance between them. A distance above emphMaxDistance means the lines
// are not homologous and the caller paints them whole.
func emphPair(oldText, newText string) (oldSpans, newSpans []span, distance float64) {
	oldText, newText = expandTabs(oldText), expandTabs(newText)
	x, y := tokenizeWords(oldText), tokenizeWords(newText)
	if len(x) == 0 || len(y) == 0 {
		return nil, nil, 1
	}
	ops := newAlignment(x, y).coalesced()
	var numer, denom float64
	colX, colY := 0, 0
	xi, yi := 0, 0
	for _, c := range ops {
		switch c.op {
		case opDeletion:
			text := joinTokens(x, xi, c.n)
			xi += c.n
			if s, ok := sectionSpan(colX, text); ok {
				oldSpans = append(oldSpans, s)
			}
			colX += ansi.StringWidth(text)
			w := float64(ansi.StringWidth(strings.TrimSpace(text)))
			numer += w
			denom += w
		case opInsertion:
			text := joinTokens(y, yi, c.n)
			yi += c.n
			if s, ok := sectionSpan(colY, text); ok {
				newSpans = append(newSpans, s)
			}
			colY += ansi.StringWidth(text)
			w := float64(ansi.StringWidth(strings.TrimSpace(text)))
			numer += w
			denom += w
		default:
			text := joinTokens(x, xi, c.n)
			textY := joinTokens(y, yi, c.n)
			xi += c.n
			yi += c.n
			colX += ansi.StringWidth(text)
			colY += ansi.StringWidth(textY)
			denom += 2 * float64(ansi.StringWidth(strings.TrimSpace(text)))
		}
	}
	if denom > 0 {
		distance = numer / denom
	}
	return mergeSpans(oldSpans), mergeSpans(newSpans), distance
}

func joinTokens(tokens []string, from, n int) string {
	if from >= len(tokens) {
		return ""
	}
	if from+n > len(tokens) {
		n = len(tokens) - from
	}
	return strings.Join(tokens[from:from+n], "")
}

// sectionSpan turns a changed section into a cell span, trimming the spaces at
// both edges so a highlight never bleeds into the untouched text.
func sectionSpan(col int, text string) (span, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return span{}, false
	}
	lead := len(text) - len(strings.TrimLeftFunc(text, unicode.IsSpace))
	start := col + ansi.StringWidth(text[:lead])
	return span{start: start, end: start + ansi.StringWidth(trimmed)}, true
}

func mergeSpans(spans []span) []span {
	if len(spans) < 2 {
		return spans
	}
	out := spans[:1]
	for _, s := range spans[1:] {
		last := &out[len(out)-1]
		if s.start <= last.end {
			if s.end > last.end {
				last.end = s.end
			}
			continue
		}
		out = append(out, s)
	}
	return out
}

// hunkEmphasis pairs the removed and added lines of every block in one hunk and
// returns the emphasis spans per line index. Unpaired lines get no spans.
func hunkEmphasis(lines []wire.DiffLine) map[int]emphInfo {
	out := make(map[int]emphInfo)
	for i := 0; i < len(lines); {
		if lines[i].Kind != "del" {
			i++
			continue
		}
		var minus []int
		for i < len(lines) && lines[i].Kind == "del" {
			minus = append(minus, i)
			i++
		}
		var plus []int
		for i < len(lines) && lines[i].Kind == "add" {
			plus = append(plus, i)
			i++
		}
		if len(minus) == 0 || len(plus) == 0 || len(minus)+len(plus) > emphMaxBlock {
			continue
		}
		pairBlock(lines, minus, plus, out)
	}
	return out
}

func pairBlock(lines []wire.DiffLine, minus, plus []int, out map[int]emphInfo) {
	next := 0
	for _, mi := range minus {
		for pj := next; pj < len(plus); pj++ {
			oldSpans, newSpans, dist := emphPair(lines[mi].Text, lines[plus[pj]].Text)
			naive := len(minus) == len(plus) && dist == 0
			if !naive && dist > emphMaxDistance {
				continue
			}
			next = pj + 1
			if len(oldSpans) > 0 {
				out[mi] = emphInfo{spans: oldSpans}
			}
			if len(newSpans) > 0 {
				out[plus[pj]] = emphInfo{spans: newSpans}
			}
			break
		}
	}
}

// overlayEmphBg paints the emphasis background and bold onto the cell ranges of
// an already syntax-highlighted line. Every SGR reset inside a span is followed
// by the emphasis sequence again, so colours emitted by the highlighter cannot
// interrupt the highlight.
func overlayEmphBg(styled string, spans []span, emphBg, baseBg string) string {
	if len(spans) == 0 || emphBg == "" {
		return styled
	}
	emph := "\x1b[48;5;" + emphBg + "m\x1b[1m"
	restore := "\x1b[22m"
	if baseBg != "" {
		restore += "\x1b[48;5;" + baseBg + "m"
	} else {
		restore += "\x1b[49m"
	}
	var b strings.Builder
	b.Grow(len(styled) + 8*len(spans))
	col := 0
	inside := false
	pending := ""
	for i := 0; i < len(styled); {
		if styled[i] == 0x1b {
			j := i + 1
			if j < len(styled) && styled[j] == '[' {
				j++
				for j < len(styled) && (styled[j] < 0x40 || styled[j] > 0x7e) {
					j++
				}
				if j < len(styled) {
					j++
				}
			}
			seq := styled[i:j]
			b.WriteString(seq)
			if seq == "\x1b[0m" && inside {
				pending = emph
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(styled[i:])
		nowInside := inSpans(spans, col)
		if nowInside != inside {
			if nowInside {
				b.WriteString(emph)
			} else {
				b.WriteString(restore)
			}
			inside = nowInside
			pending = ""
		}
		if pending != "" {
			b.WriteString(pending)
			pending = ""
		}
		b.WriteString(styled[i : i+size])
		col += ansi.StringWidth(string(r))
		i += size
	}
	if inside {
		b.WriteString(restore)
	}
	return b.String()
}

func inSpans(spans []span, col int) bool {
	for _, s := range spans {
		if col >= s.start && col < s.end {
			return true
		}
	}
	return false
}
