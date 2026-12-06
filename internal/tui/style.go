package tui

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// theme centralises the cockpit palette. When enabled is false the frame is
// still laid out identically, just without any escape sequences.
type theme struct{ enabled bool }

const (
	cText    = "252"
	cDim     = "245"
	cBorder  = "238"
	cRule    = "236"
	cActive  = "212"
	cAdd     = "114"
	cDel     = "203"
	cHunk    = "81"
	cQueue   = "214"
	cPending = "214"
	cStale   = "203"
	cSent    = "114"
	cError   = "203"
	cFile    = "117"
	cAddEmph = "34"
	cDelEmph = "124"
	cMarker  = "212"
	cAgent   = "141"
)

func (t theme) style(fg string, bold bool) lipgloss.Style {
	st := lipgloss.NewStyle()
	if !t.enabled {
		return st
	}
	if fg != "" {
		st = st.Foreground(lipgloss.Color(fg))
	}
	if bold {
		st = st.Bold(true)
	}
	return st
}

func (t theme) fg(fg string) lipgloss.Style { return t.style(fg, false) }

func (t theme) bold(fg string) lipgloss.Style { return t.style(fg, true) }

// fit truncates a styled string to width columns, appending a visible marker,
// then pads it with spaces so it occupies exactly width columns.
func fit(s string, width int) string {
	s = strings.ReplaceAll(s, "\t", "    ")
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > width {
		tail := "…"
		if width == 1 {
			tail = ""
		}
		s = ansi.Truncate(s, width, tail)
	}
	if pad := width - ansi.StringWidth(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// paintLine pads a styled line and applies a background. ANSI resets emitted by
// syntax tokens are followed by the same background again, so the highlight is
// continuous across the whole line.
func paintLine(s string, width int, bg string, on bool) string {
	s = fit(s, width)
	if !on || bg == "" {
		return s
	}
	start := fmt.Sprintf("\x1b[48;5;%sm", bg)
	reset := "\x1b[0m"
	s = strings.ReplaceAll(s, reset, reset+start)
	return start + s + reset
}

// syntaxColor maps a chroma colour onto the xterm-256 palette.
func syntaxColor(c chroma.Colour) string {
	r, g, b := int(c.Red()), int(c.Green()), int(c.Blue())
	if r == g && g == b {
		if r < 8 {
			return "16"
		}
		if r > 248 {
			return "231"
		}
		return strconv.Itoa(232 + (r-8)/10)
	}
	q := func(v int) int {
		switch {
		case v < 48:
			return 0
		case v < 115:
			return 1
		default:
			return (v - 35) / 40
		}
	}
	return strconv.Itoa(16 + 36*q(r) + 6*q(g) + q(b))
}

var syntaxStyle = styles.Get("github-dark")

func lexerFor(path, language string) chroma.Lexer {
	if language != "" {
		if l := lexers.Get(language); l != nil {
			return l
		}
	}
	if l := lexers.Match(path); l != nil {
		return l
	}
	return nil
}

var (
	highlightMu     sync.Mutex
	highlightCache  = make(map[string]map[string]string)
	highlightCached int
)

const highlightCacheLimit = 16384

// highlightLine applies terminal256 Chroma highlighting to one line. The
// lexer is deliberately run per line so gutter alignment and line numbers stay
// under our control; multi-line constructs fall back to token-level colour.
// Results are memoised: moving the cursor must not re-tokenise the whole file.
func highlightLine(t theme, lexer chroma.Lexer, text string) string {
	if !t.enabled || lexer == nil || syntaxStyle == nil || text == "" {
		return text
	}
	name := ""
	if cfg := lexer.Config(); cfg != nil {
		name = cfg.Name
	}
	highlightMu.Lock()
	if byText := highlightCache[name]; byText != nil {
		if cached, ok := byText[text]; ok {
			highlightMu.Unlock()
			return cached
		}
	}
	highlightMu.Unlock()
	it, err := lexer.Tokenise(nil, text)
	if err != nil {
		return text
	}
	var b strings.Builder
	for _, tok := range it.Tokens() {
		entry := syntaxStyle.Get(tok.Type)
		value := strings.ReplaceAll(tok.Value, "\t", "    ")
		if value == "" {
			continue
		}
		st := lipgloss.NewStyle()
		if entry.Bold == chroma.Yes {
			st = st.Bold(true)
		}
		if entry.Italic == chroma.Yes {
			st = st.Italic(true)
		}
		if entry.Underline == chroma.Yes {
			st = st.Underline(true)
		}
		if entry.Colour.IsSet() {
			st = st.Foreground(lipgloss.Color(syntaxColor(entry.Colour)))
		}
		b.WriteString(st.Render(value))
	}
	out := b.String()
	highlightMu.Lock()
	if highlightCached >= highlightCacheLimit {
		highlightCache = make(map[string]map[string]string)
		highlightCached = 0
	}
	byText := highlightCache[name]
	if byText == nil {
		byText = make(map[string]string)
		highlightCache[name] = byText
	}
	byText[text] = out
	highlightCached++
	highlightMu.Unlock()
	return out
}
