package tui

import (
	"fmt"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"reviewcli.dev/review/internal/wire"
)

type contentLine struct {
	text    string
	current bool
	bg      string
	inline  string
}

// Render is a pure projection of State. It always returns exactly Height lines
// of exactly Width visible columns (after normalisation), so the frame can own
// the alternate screen without leaking scrollback or wrapping.
func Render(s State) string {
	cols, rows := s.Width, s.Height
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 40
	}
	if cols < 10 {
		cols = 10
	}
	if rows < 5 {
		rows = 5
	}
	t := theme{enabled: s.Color}

	editorH := 0
	if s.Editor {
		editorH = 6
		if rows < 18 {
			editorH = 4
		}
	}
	footerH := 3
	if rows < 12 {
		footerH = 1
	}
	bodyH := rows - 1 - footerH - editorH
	if bodyH < 3 {
		bodyH = 3
		editorH = rows - 1 - footerH - bodyH
		if editorH < 0 {
			editorH = 0
			footerH = rows - 1 - bodyH
			if footerH < 1 {
				footerH = 1
			}
		}
	}

	showFiles, showContent, showQueue := !s.HiddenFiles, !s.HiddenContent, !s.HiddenQueue
	filesW, queueW, contentW := paneWidths(cols, showFiles, showContent, showQueue)
	files := renderFilesPane(s, filesW, bodyH, t)
	content := renderContentPane(s, contentW, bodyH, t)
	queue := renderQueuePane(s, queueW, bodyH, t)
	body := make([]string, bodyH)
	for i := 0; i < bodyH; i++ {
		var line strings.Builder
		if showFiles {
			line.WriteString(files[i])
		}
		if showContent {
			line.WriteString(content[i])
		}
		if showQueue {
			line.WriteString(queue[i])
		}
		body[i] = line.String()
	}

	lines := make([]string, 0, rows)
	lines = append(lines, renderTitleBar(s, cols, t))
	lines = append(lines, body...)
	if editorH > 0 {
		lines = append(lines, renderEditor(s, cols, editorH, t)...)
	}
	lines = append(lines, renderKeybindsBar(s, cols, footerH, t)...)
	return normaliseFrame(lines, cols, rows)
}

func paneWidths(cols int, showFiles, showContent, showQueue bool) (files, queue, content int) {
	if !showFiles && !showContent && !showQueue {
		showContent = true
	}
	if showContent && !showFiles && !showQueue {
		return 0, 0, cols
	}
	if !showContent {
		if showFiles && showQueue {
			files = cols / 2
			queue = cols - files
		} else if showFiles {
			files = cols
		} else if showQueue {
			queue = cols
		}
		return
	}
	if showFiles {
		files = cols / 4
		if files < 20 {
			files = 20
		}
	}
	if showQueue {
		queue = cols / 3
		if queue < 24 {
			queue = 24
		}
	}
	content = cols - files - queue
	if content < 20 {
		content = 20
		if showFiles && showQueue {
			files = (cols - content) / 2
			queue = cols - content - files
		} else if showFiles {
			files = cols - content
		} else if showQueue {
			queue = cols - content
		}
	}
	if files < 0 {
		files = 0
	}
	if queue < 0 {
		queue = 0
	}
	if content < 0 {
		content = 0
	}
	return
}

func normaliseFrame(lines []string, cols, rows int) string {
	out := make([]string, rows)
	for i := 0; i < rows; i++ {
		if i < len(lines) {
			out[i] = fit(strings.ReplaceAll(lines[i], "\n", " "), cols)
		} else {
			out[i] = strings.Repeat(" ", cols)
		}
	}
	return strings.Join(out, "\n")
}

func renderTitleBar(s State, cols int, t theme) string {
	scope := strings.ToUpper(s.Scope)
	if scope == "" {
		scope = "TURN"
	}
	// Status lives here, never in the keybinds bar: the bar is keys only.
	title := " review  [" + scope + "]"
	if s.Session != "" && s.Session != "default" {
		id := s.Session
		if len([]rune(id)) > 8 {
			id = string([]rune(id)[:8])
		}
		title += "  " + id
	}
	title += "  · layout: " + layoutSegment(s) + " · a notes: " + notesSegment(s)
	if s.SearchEditing {
		title += "  · /" + s.SearchInput + "▏"
	} else if s.SearchActive {
		title += "  · /" + s.SearchQuery
	}
	if s.Message != "" {
		title += "  · ! " + s.Message
	}
	if s.InfoLine && (s.View.Refs.From != "" || s.View.Refs.To != "") {
		title += "  · " + shortRef(s.View.Refs.From) + " → " + shortRef(s.View.Refs.To)
	}
	title += " "
	return t.bold(cText).Render(fit(title, cols))
}

func shortRef(ref string) string {
	if ref == "" {
		return "-"
	}
	r := ref
	r = strings.TrimPrefix(r, "refs/review/")
	if len(r) > 24 {
		r = r[:21] + "…"
	}
	return r
}

func scopeSegment(s State) string {
	label := func(scope string) string {
		if s.Scope == scope {
			return "[" + strings.ToUpper(scope) + "]"
		}
		return scope
	}
	return "1 " + label("turn") + " · 2 " + label("session") + " · 3 " + label("workspace")
}

func layoutSegment(s State) string {
	if s.Layout == "" {
		return "unified"
	}
	if s.Layout == "auto" {
		return "auto (" + effectiveLayout(s) + ")"
	}
	return s.Layout
}

func notesSegment(s State) string {
	if s.AgentNotes {
		return "shown"
	}
	return "hidden"
}

func keybindContextText(s State) string {
	switch {
	case s.Editor:
		return "enter save · esc cancel · ctrl-j newline"
	case s.SearchEditing:
		return "type pattern · enter search · esc cancel"
	case s.Focus == PaneFiles:
		return "j/k move · enter open · {/} file · e hide · E content · Q queue · i info · / n/N search · v layout · tab focus · a notes · 1/2/3 scope"
	case s.Focus == PaneQueue:
		return "j/k move · enter jump · x delete · Q hide · e files · E content · i info · / n/N search · v layout · tab focus · a notes · 1/2/3 scope"
	default:
		// Primary content keys stay at the head so narrow terminals drop the
		// tail, never the keys the user reaches for most.
		return "j/k · J/K ctrl-↑ ctrl-↓ hunk · c cmt · C file · [/] note · p view · O edit · x del · {/} file · g/G ends · e/E/Q panes · i info · / n/N find · v layout · tab focus · a notes · 1/2/3 scope"
	}
}

// keybindGlobalText is the right zone: actions that are always available while
// the cockpit is in its normal key-driven mode. The editor and search input
// consume every printable key, so sending and quitting are not actions there.
func keybindGlobalText(s State) string {
	if s.Editor || s.SearchEditing {
		return ""
	}
	return "s send · q quit"
}

// keybindText is the full key list, contextual keys first and globals last.
// The renderer lays the two zones out separately so the globals stay pinned to
// the right edge instead of being the part that truncation eats.
func keybindText(s State) string {
	left := keybindContextText(s)
	if right := keybindGlobalText(s); right != "" {
		return left + " · " + right
	}
	return left
}

// keybindMiddle lays out the bar's interior in two zones. The right (global)
// zone is measured first and kept whole; the left (contextual) zone gives up
// width, truncating with a marker, and collapses entirely when there is no
// room for a useful contextual segment.
func keybindMiddle(left, right string, width int) string {
	if width <= 0 {
		return ""
	}
	if right == "" {
		return fit(" "+left+" ", width)
	}
	rw := ansi.StringWidth(right)
	if rw >= width {
		return fit(right, width)
	}
	const minLeftWidth = 30
	leftWidth := width - rw - 1
	if left == "" || leftWidth < minLeftWidth {
		return strings.Repeat(" ", width-rw) + right
	}
	leftSeg := ansi.Truncate(" "+left+" ", leftWidth, "…")
	return fit(leftSeg, leftWidth) + " " + right
}

func keybindTitle(s State) string {
	switch {
	case s.Editor:
		return "keys · editor"
	case s.Focus == PaneFiles:
		return "keys · files"
	case s.Focus == PaneQueue:
		return "keys · queue"
	default:
		return "keys · content"
	}
}

func renderKeybindsBar(s State, cols, h int, t theme) []string {
	text := keybindContextText(s)
	right := keybindGlobalText(s)
	if h < 3 || cols < 10 {
		return []string{fit(keybindMiddle(text, right, cols), cols)}
	}
	title := keybindTitle(s)
	topFill := cols - 7 - ansi.StringWidth(title)
	if topFill < 0 {
		topFill = 0
	}
	top := "╭─ " + title + " " + strings.Repeat("─", topFill) + "╮"
	if w := ansi.StringWidth(top); w != cols {
		top = fit(top, cols)
	}
	middle := keybindMiddle(text, right, cols-2)
	bottom := "╰" + strings.Repeat("─", maxInt(0, cols-2)) + "╯"
	border := t.fg(cBorder)
	return []string{
		border.Render(top),
		border.Render("│") + middle + border.Render("│"),
		border.Render(bottom),
	}
}

func paneBox(content []string, w, h int, focused bool, t theme) []string {
	return paneBoxTitle(content, w, h, focused, "", t)
}

func paneTopBorder(w int, title string, focused bool, t theme) string {
	if w < 4 {
		w = 4
	}
	text := ""
	if title != "" {
		text = " " + title + " "
	}
	maxText := w - 3
	if maxText < 0 {
		maxText = 0
	}
	if ansi.StringWidth(text) > maxText {
		text = ansi.Truncate(text, maxText, "…")
	}
	fill := w - 3 - ansi.StringWidth(text)
	if fill < 0 {
		fill = 0
	}
	top := "╭─" + text + strings.Repeat("─", fill) + "╮"
	if t.enabled {
		color := cBorder
		if focused {
			color = cActive
		}
		return t.fg(color).Render(top)
	}
	return top
}

func paneBoxTitle(content []string, w, h int, focused bool, title string, t theme) []string {
	if w < 4 {
		w = 4
	}
	if h < 3 {
		h = 3
	}
	innerW, innerH := w-2, h-2
	rows := make([]string, innerH)
	for i := 0; i < innerH; i++ {
		if i < len(content) {
			rows[i] = fit(content[i], innerW)
		} else {
			rows[i] = strings.Repeat(" ", innerW)
		}
	}
	st := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Width(innerW).
		Height(innerH)
	if t.enabled {
		color := cBorder
		if focused {
			color = cActive
		}
		st = st.BorderForeground(lipgloss.Color(color))
	}
	rendered := st.Render(strings.Join(rows, "\n"))
	out := strings.Split(rendered, "\n")
	for len(out) < h {
		out = append(out, strings.Repeat(" ", w))
	}
	if len(out) > h {
		out = out[:h]
	}
	if len(out) > 0 {
		out[0] = paneTopBorder(w, title, focused, t)
	}
	for i := range out {
		out[i] = fit(out[i], w)
	}
	return out
}

func renderFilesPane(s State, w, h int, t theme) []string {
	innerH := h - 2
	if innerH < 1 {
		innerH = 1
	}
	changed := make(map[string]struct {
		status string
		add    int
		del    int
	})
	for _, f := range s.View.Files {
		changed[f.Path] = struct {
			status string
			add    int
			del    int
		}{f.Status, f.Additions, f.Deletions}
	}
	rows, selected := treeDisplay(s)
	content := make([]string, 0, innerH)
	content = append(content, t.bold(cFile).Render(fmt.Sprintf("files (%d)", len(s.View.Files))))
	visible := innerH - 1
	if visible < 0 {
		visible = 0
	}
	scroll := 0
	if selected >= 0 && visible > 0 {
		scroll = selected - visible/2
	}
	if scroll < 0 {
		scroll = 0
	}
	if max := len(rows) - visible; max > 0 && scroll > max {
		scroll = max
	}
	if len(rows) == 0 {
		content = append(content, t.fg(cDim).Render("(no changes)"))
	}
	for i := scroll; i < len(rows) && len(content) < innerH; i++ {
		r := rows[i]
		indent := strings.Repeat("  ", r.depth)
		cursor := "  "
		if !r.dir && i == selected {
			cursor = t.fg(cMarker).Render("▸ ")
		}
		if r.dir {
			content = append(content, t.fg(cFile).Render(cursor+indent+r.label))
			continue
		}
		st := changed[r.path]
		glyph, color := statusGlyph(st.status)
		if st.status == "" {
			color = cDim
		}
		marker := ""
		switch r.kind {
		case "binary":
			marker = " [bin]"
		case "tooLarge":
			marker = " [large]"
		}
		stats := ""
		if st.status != "" {
			stats = fmt.Sprintf(" +%d -%d", st.add, st.del)
		}
		line := cursor + indent + t.fg(color).Render(glyph) + " " + t.fg(cText).Render(r.label) +
			t.fg(cAdd).Render(stats) + t.fg(cDim).Render(marker)
		content = append(content, line)
	}
	return paneBox(content, w, h, s.Focus == PaneFiles, t)
}

func statusGlyph(status string) (string, string) {
	switch status {
	case "added", "untracked":
		return "A", cAdd
	case "deleted":
		return "D", cDel
	case "renamed":
		return "R", cHunk
	case "modified":
		return "M", cQueue
	default:
		return "·", cDim
	}
}

func renderContentPane(s State, w, h int, t theme) []string {
	innerH := h - 2
	if innerH < 1 {
		innerH = 1
	}
	visible := orderedComments(s)
	commentCount := 0
	for _, c := range visible {
		if c.Path == s.File.Path {
			commentCount++
		}
	}
	paneTitle := fmt.Sprintf("Total comments %d · this file %d", len(visible), commentCount)
	if s.LoadError != "" {
		return paneBoxTitle([]string{
			t.bold(cFile).Render("file  " + s.File.Path),
			t.fg(cDel).Render("could not load: " + s.LoadError),
		}, w, h, s.Focus == PaneContent, paneTitle, t)
	}
	if s.File.Path == "" {
		return paneBoxTitle([]string{t.bold(cFile).Render("file"), t.fg(cDim).Render("select a file")}, w, h, s.Focus == PaneContent, paneTitle, t)
	}
	if s.File.Binary {
		return paneBoxTitle([]string{
			t.bold(cFile).Render("file  " + s.File.Path),
			t.fg(cDel).Render("binary file — content unavailable, comments disabled"),
		}, w, h, s.Focus == PaneContent, paneTitle, t)
	}
	if s.File.TooLarge {
		return paneBoxTitle([]string{
			t.bold(cFile).Render("file  " + s.File.Path),
			t.fg(cDel).Render("file exceeds 1 MiB — content unavailable, comments disabled"),
		}, w, h, s.Focus == PaneContent, paneTitle, t)
	}

	diff, isDiff := findDiff(s.View, s.File.Path)
	title := "file  " + s.File.Path
	var lines []contentLine
	if isDiff && len(diff.Hunks) > 0 && s.Presentation != "file" {
		title = fileHeaderText(s, diff, t)
		rule := t.fg(cBorder).Render(strings.Repeat("─", maxInt(1, w-4)))
		lines = append([]contentLine{{text: rule}}, renderDiffLines(s, diff, t, w)...)
	} else {
		if s.Presentation == "file" {
			title = "file  " + s.File.Path + t.fg(cDim).Render("  (full file)")
		}
		lines = fileLines(s, t)
	}
	if isDiff && diff.Status == "deleted" {
		title = "deleted  " + s.File.Path + t.fg(cDel).Render("  (old side)")
		lines = append([]contentLine{{text: t.fg(cDel).Render("deleted in this change — showing the old side"), bg: "52"}}, lines...)
	}
	bodyH := innerH - 1
	if bodyH < 0 {
		bodyH = 0
	}
	currentIdx := 0
	for i, l := range lines {
		if l.current {
			currentIdx = i
			break
		}
	}
	scroll := 0
	if len(lines) > bodyH && bodyH > 0 {
		scroll = currentIdx - bodyH/2
		if scroll < 0 {
			scroll = 0
		}
		if max := len(lines) - bodyH; max > 0 && scroll > max {
			scroll = max
		}
	}
	rangeInfo := ""
	if len(lines) > bodyH && bodyH > 0 {
		rangeInfo = fmt.Sprintf("  %d-%d/%d", scroll+1, minInt(scroll+bodyH, len(lines)), len(lines))
	}
	header := title + rangeInfo
	if fc := fileComments(s, s.File.Path); len(fc) > 0 {
		header += "  " + commentBadge(fc[0], t)
	}
	content := []string{t.bold(cFile).Render(header)}
	for i := scroll; i < len(lines) && len(content) < innerH; i++ {
		l := lines[i]
		bg := l.bg
		if l.current {
			bg = "24"
		}
		content = append(content, paintLine(l.text+l.inline, w-2, bg, t.enabled))
	}
	if len(lines) == 0 {
		content = append(content, t.fg(cDim).Render("(empty file)"))
	}
	return paneBoxTitle(content, w, h, s.Focus == PaneContent, paneTitle, t)
}

func fileLines(s State, t theme) []contentLine {
	lexer := lexerFor(s.File.Path, s.File.Language)
	added := map[int]bool{}
	if d, ok := findDiff(s.View, s.File.Path); ok {
		for _, h := range d.Hunks {
			for _, l := range h.Lines {
				if l.Kind == "add" && l.NewLine > 0 {
					added[l.NewLine] = true
				}
			}
		}
	}
	out := make([]contentLine, 0, len(s.File.Lines))
	for i, line := range s.File.Lines {
		cur := i == s.LineCursor
		marker := "  "
		if cur {
			marker = t.fg(cMarker).Render("▸ ")
		}
		num := t.fg(cDim).Render(fmt.Sprintf("%4d", line.N))
		text := highlightLine(t, lexer, line.Text)
		bg := ""
		if added[line.N] {
			bg = "22"
		}
		inline := ""
		if !s.Editor || s.LineCursor+1 != line.N {
			inline = inlineComments(s, s.File.Path, line.N, wire.SideNew, t)
		}
		out = append(out, contentLine{text: marker + num + " " + text, current: cur, bg: bg, inline: inline})
	}
	return out
}

func fileHeaderText(s State, d wire.FileDiff, t theme) string {
	glyph, color := statusGlyph(d.Status)
	name := d.Path
	if d.Status == "renamed" && !strings.Contains(name, " -> ") {
		name = "a/" + name + " -> b/" + name
	}
	out := t.bold(cFile).Render("diff  "+name) + " " + t.fg(color).Render(glyph) +
		t.fg(cAdd).Render(fmt.Sprintf(" +%d -%d", d.Additions, d.Deletions))
	if fc := fileComments(s, d.Path); len(fc) > 0 {
		out += "  " + commentBadge(fc[0], t)
	}
	return out
}

func declarationAbove(lines []wire.FileLine, start int) string {
	for i := start - 2; i >= 0 && i < len(lines); i-- {
		text := strings.TrimSpace(lines[i].Text)
		for _, prefix := range []string{"func ", "func(", "class ", "def ", "const ", "type ", "interface ", "impl ", "fn "} {
			if strings.HasPrefix(text, prefix) {
				if len([]rune(text)) > 60 {
					text = string([]rune(text)[:59]) + "…"
				}
				return text
			}
		}
	}
	return ""
}

// hunkOffsetTotal numbers hunks globally: the index and total are relative to
// every hunk in the resolved scope, in file order. The total never depends on
// which file happens to be open.
func hunkOffsetTotal(files []wire.FileDiff, path string) (offset, total int) {
	for _, f := range files {
		if f.Path == path {
			break
		}
		offset += len(f.Hunks)
	}
	for _, f := range files {
		total += len(f.Hunks)
	}
	return offset, total
}

func diffLines(s State, d wire.FileDiff, t theme) []contentLine {
	lexer := lexerFor(d.Path, s.File.Language)
	offset, total := hunkOffsetTotal(s.View.Files, d.Path)
	fileIdx := 0
	for fi, f := range s.View.Files {
		if f.Path == d.Path {
			fileIdx = fi
			break
		}
	}
	var searchMatches []searchMatch
	if s.SearchActive && s.SearchQuery != "" {
		searchMatches, _ = buildSearchMatches(s.View, s.SearchQuery)
	}
	var out []contentLine
	for hi, h := range d.Hunks {
		if hi > 0 {
			out = append(out, contentLine{text: ""})
		}
		decl := declarationAbove(s.File.Lines, h.NewStart)
		if d.Status == "deleted" {
			decl = declarationAbove(s.File.Lines, h.OldStart)
		}
		headerText := h.Header
		if decl != "" {
			headerText += "  " + decl
		}
		headerText += fmt.Sprintf("  (hunk %d/%d)", offset+hi+1, total)
		headerCurrent := s.CursorHeader && hi == s.HunkCursor
		if headerCurrent {
			headerText = "▸ " + headerText
		}
		header := t.bold(cHunk).Render(headerText)
		out = append(out, contentLine{text: header, bg: "234", current: headerCurrent})
		if hc := hunkComments(s, d.Path, h.Fingerprint); len(hc) > 0 {
			out = append(out, contentLine{text: "    " + commentBadge(hc[0], t), bg: "234"})
		}
		oldLine, newLine := h.OldStart, h.NewStart
		for _, l := range h.Lines {
			if l.OldLine > 0 {
				oldLine = l.OldLine
			}
			if l.NewLine > 0 {
				newLine = l.NewLine
			}
			oldNum, newNum := "", ""
			cur := false
			sign := " "
			color, bg := cText, ""
			switch l.Kind {
			case "add":
				newNum = fmt.Sprintf("%d", newLine)
				sign = "+"
				color, bg = cAdd, "22"
				cur = newLine == s.LineCursor+1
				newLine++
			case "del":
				oldNum = fmt.Sprintf("%d", oldLine)
				sign = "-"
				color, bg = cDel, "52"
				cur = oldLine == s.LineCursor+1
				oldLine++
			default:
				oldNum = fmt.Sprintf("%d", oldLine)
				newNum = fmt.Sprintf("%d", newLine)
				color = cText
				cur = newLine == s.LineCursor+1
				oldLine++
				newLine++
			}
			marker := " "
			if cur {
				marker = "▸"
			}
			gutter := t.fg(color).Render(fmt.Sprintf("%s %4s %4s %s", marker, oldNum, newNum, sign))
			text := highlightLine(t, lexer, l.Text)
			if len(searchMatches) > 0 {
				ln, side := l.NewLine, wire.SideNew
				if l.Kind == "del" {
					ln, side = l.OldLine, wire.SideOld
				}
				if highlighted, ok := searchHighlightLine(t, l.Text, s, searchMatches, fileIdx, hi, ln, side); ok {
					text = highlighted
				}
			}
			inline := ""
			ln, side := l.NewLine, wire.SideNew
			if l.Kind == "del" {
				ln, side = l.OldLine, wire.SideOld
			}
			if !s.Editor || s.LineCursor+1 != ln {
				inline = inlineComments(s, d.Path, ln, side, t)
			}
			out = append(out, contentLine{
				text:    gutter + " " + text,
				current: cur,
				bg:      bg,
				inline:  inline,
			})
		}
	}
	return out
}

func searchHighlightLine(t theme, raw string, s State, matches []searchMatch, fileIdx, hunkIdx, line int, side string) (string, bool) {
	text := strings.ReplaceAll(raw, "\t", "    ")
	ranges, _ := searchRanges(text, s.SearchQuery)
	if len(ranges) == 0 {
		return "", false
	}
	// Map ranges on this line to the global match ordinals so the current
	// match gets the brighter tone.
	type span struct {
		start, end int
		current    bool
	}
	spans := make([]span, 0, len(ranges))
	for _, r := range ranges {
		cur := false
		for _, m := range matches {
			if m.file == fileIdx && m.hunk == hunkIdx && m.line == line && m.side == side && m.start == r[0] && m.end == r[1] {
				cur = m.ordinal == s.SearchIndex
				break
			}
		}
		spans = append(spans, span{start: r[0], end: r[1], current: cur})
	}
	if !t.enabled {
		return text, true
	}
	var b strings.Builder
	pos := 0
	for _, sp := range spans {
		if sp.start < pos || sp.end > len(text) {
			continue
		}
		b.WriteString(text[pos:sp.start])
		bg := "58"
		if sp.current {
			bg = "214"
		}
		b.WriteString(lipgloss.NewStyle().Background(lipgloss.Color(bg)).Foreground(lipgloss.Color("16")).Render(text[sp.start:sp.end]))
		pos = sp.end
	}
	b.WriteString(text[pos:])
	return b.String(), true
}

func effectiveLayout(s State) string {
	layout := s.Layout
	if layout == "" || layout == "unified" {
		return "unified"
	}
	if layout == "split" {
		return "split"
	}
	if layout == "auto" {
		if s.Width >= 160 {
			return "split"
		}
		return "unified"
	}
	return "unified"
}

func renderDiffLines(s State, d wire.FileDiff, t theme, w int) []contentLine {
	if effectiveLayout(s) == "split" {
		return splitLines(s, d, t, w)
	}
	return diffLines(s, d, t)
}

// splitSideLine is splitSide without needing the whole diff path.
func splitSideLine(s State, t theme, lexer chroma.Lexer, path string, l wire.DiffLine, number int, sign, color, side string, width int, matches []searchMatch, fileIdx, hi int, withInline bool) (string, bool) {
	if width <= 0 || number <= 0 {
		return strings.Repeat(" ", maxInt(0, width)), false
	}
	cur := number == s.LineCursor+1
	marker := " "
	if cur {
		marker = "▸"
	}
	text := highlightLine(t, lexer, l.Text)
	if len(matches) > 0 {
		if highlighted, ok := searchHighlightLine(t, l.Text, s, matches, fileIdx, hi, number, side); ok {
			text = highlighted
		}
	}
	inline := ""
	if withInline && (!s.Editor || s.LineCursor+1 != number) {
		inline = inlineComments(s, path, number, side, t)
	}
	gutter := t.fg(color).Render(fmt.Sprintf("%s %4d %s", marker, number, sign))
	return fit(gutter+" "+text+inline, width), cur
}

func splitLines(s State, d wire.FileDiff, t theme, w int) []contentLine {
	lexer := lexerFor(d.Path, s.File.Language)
	innerW := maxInt(10, w-2)
	sep := t.fg(cBorder).Render("│")
	leftW := (innerW - 1) / 2
	rightW := innerW - 1 - leftW
	fileIdx := 0
	for fi, f := range s.View.Files {
		if f.Path == d.Path {
			fileIdx = fi
			break
		}
	}
	var searchMatches []searchMatch
	if s.SearchActive && s.SearchQuery != "" {
		searchMatches, _ = buildSearchMatches(s.View, s.SearchQuery)
	}
	offset, total := hunkOffsetTotal(s.View.Files, d.Path)
	var out []contentLine
	for hi, h := range d.Hunks {
		if hi > 0 {
			out = append(out, contentLine{text: ""})
		}
		decl := declarationAbove(s.File.Lines, h.NewStart)
		if d.Status == "deleted" {
			decl = declarationAbove(s.File.Lines, h.OldStart)
		}
		headerText := h.Header
		if decl != "" {
			headerText += "  " + decl
		}
		headerText += fmt.Sprintf("  (hunk %d/%d)", offset+hi+1, total)
		headerCurrent := s.CursorHeader && hi == s.HunkCursor
		if headerCurrent {
			headerText = "▸ " + headerText
		}
		out = append(out, contentLine{text: t.bold(cHunk).Render(headerText), bg: "234", current: headerCurrent})
		if hc := hunkComments(s, d.Path, h.Fingerprint); len(hc) > 0 {
			out = append(out, contentLine{text: "    " + commentBadge(hc[0], t), bg: "234"})
		}

		var dels, adds []wire.DiffLine
		flush := func() {
			n := maxInt(len(dels), len(adds))
			for i := 0; i < n; i++ {
				left, lc := strings.Repeat(" ", leftW), false
				right, rc := strings.Repeat(" ", rightW), false
				if i < len(dels) {
					l := dels[i]
					left, lc = splitSideLine(s, t, lexer, d.Path, l, l.OldLine, "-", cDel, wire.SideOld, leftW, searchMatches, fileIdx, hi, true)
				}
				if i < len(adds) {
					l := adds[i]
					right, rc = splitSideLine(s, t, lexer, d.Path, l, l.NewLine, "+", cAdd, wire.SideNew, rightW, searchMatches, fileIdx, hi, true)
				}
				out = append(out, contentLine{text: left + sep + right, current: lc || rc})
			}
			dels, adds = nil, nil
		}
		for _, l := range h.Lines {
			switch l.Kind {
			case "del":
				dels = append(dels, l)
			case "add":
				adds = append(adds, l)
			default:
				flush()
				left, _ := splitSideLine(s, t, lexer, d.Path, l, l.OldLine, " ", cText, wire.SideOld, leftW, searchMatches, fileIdx, hi, true)
				right, rc := splitSideLine(s, t, lexer, d.Path, l, l.NewLine, " ", cText, wire.SideNew, rightW, searchMatches, fileIdx, hi, true)
				out = append(out, contentLine{text: left + sep + right, current: rc})
			}
		}
		flush()
	}
	return out
}

func queueTitle(s State) string {
	user, agent := 0, 0
	for _, c := range s.Comments {
		if isAgentComment(c) {
			agent++
		} else {
			user++
		}
	}
	if agent > 0 {
		return fmt.Sprintf("queue %d · agent %d", user, agent)
	}
	return fmt.Sprintf("queue (%d)", user)
}

func renderQueuePane(s State, w, h int, t theme) []string {
	innerH := h - 2
	if innerH < 1 {
		innerH = 1
	}
	entries := queueComments(s)
	content := []string{t.bold(cQueue).Render(queueTitle(s))}
	visible := innerH - 1
	scroll := 0
	if visible > 0 {
		scroll = s.QueueCursor - visible/2
	}
	if scroll < 0 {
		scroll = 0
	}
	if max := len(entries) - visible; max > 0 && scroll > max {
		scroll = max
	}
	if len(entries) == 0 {
		content = append(content, t.fg(cDim).Render("(no comments)"))
	}
	for i := scroll; i < len(entries) && len(content) < innerH; i++ {
		e := entries[i]
		c := e.c
		cursor := "  "
		if i == s.QueueCursor {
			cursor = t.fg(cMarker).Render("▸ ")
		}
		badge := "[" + c.State + "]"
		color := cPending
		switch c.State {
		case "stale":
			color = cStale
		case "sent", "resolved":
			color = cSent
		}
		if isAgentComment(c) {
			color = cAgent
		}
		scope := c.Scope
		if scope == "" {
			scope = wire.ScopeLine
		}
		loc := fmt.Sprintf("%s:%d", c.Path, c.StartLine)
		if scope == wire.ScopeFile {
			loc = c.Path
		}
		indent := strings.Repeat("  ", e.depth)
		reply := ""
		if e.depth > 0 {
			reply = "↳ "
		}
		line := cursor + indent + reply + t.fg(color).Render(badge) + t.fg(cDim).Render(" ["+scope+"] ") +
			t.fg(cText).Render(loc)
		if c.Author == wire.AuthorAgent {
			line += t.fg(cAgent).Render(" ◆ agent")
		}
		if c.Body != "" {
			line += t.fg(cDim).Render(" " + c.Body)
		}
		content = append(content, line)
	}
	return paneBox(content, w, h, s.Focus == PaneQueue, t)
}

func renderEditor(s State, cols, h int, t theme) []string {
	innerW := cols - 2
	if innerW < 1 {
		innerW = 1
	}
	innerH := h - 2
	if innerH < 1 {
		innerH = 1
	}
	content := []string{t.bold(cQueue).Render(fmt.Sprintf("comment  %s:%d", s.File.Path, s.LineCursor+1))}
	wrapped := wrapEditorText(s.EditorText, innerW)
	if len(wrapped) == 0 {
		wrapped = []string{""}
	}
	start := 0
	avail := innerH - 1
	if avail < 1 {
		avail = 1
	}
	if len(wrapped) > avail {
		start = len(wrapped) - avail
	}
	for i := start; i < len(wrapped) && len(content) < innerH; i++ {
		line := wrapped[i]
		if i == len(wrapped)-1 {
			line += t.fg(cActive).Render("▏")
		}
		content = append(content, line)
	}
	return paneBox(content, cols, h, true, t)
}

func wrapEditorText(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	raw := strings.Split(text, "\n")
	var out []string
	for _, line := range raw {
		line = strings.ReplaceAll(line, "\t", "    ")
		for ansi.StringWidth(line) > width {
			out = append(out, ansi.Truncate(line, width, ""))
			line = ansi.TruncateLeft(line, width, "")
		}
		out = append(out, line)
	}
	return out
}

// commentScope treats an absent scope as line, the append-only default.
func commentScope(c wire.Comment) string {
	if c.Scope == "" {
		return wire.ScopeLine
	}
	return c.Scope
}

func matchesComment(c wire.Comment, path string, line int, side string) bool {
	if c.Path != path || commentScope(c) != wire.ScopeLine || c.HunkFingerprint != "" {
		return false
	}
	if c.StartLine != line {
		return false
	}
	return c.Side == side || c.Side == ""
}

func inlineComments(s State, path string, line int, side string, t theme) string {
	var out string
	for _, c := range orderedComments(s) {
		if !matchesComment(c, path, line, side) {
			continue
		}
		badge := commentBadge(c, t)
		if c.ParentID != "" {
			badge = t.fg(cDim).Render("↳ ") + badge
		}
		out += "  " + badge
	}
	return out
}

func hunkComments(s State, path, fingerprint string) []wire.Comment {
	var out []wire.Comment
	for _, c := range orderedComments(s) {
		if c.Path == path && commentScope(c) == wire.ScopeHunk && c.HunkFingerprint == fingerprint {
			out = append(out, c)
		}
	}
	return out
}

func fileComments(s State, path string) []wire.Comment {
	var out []wire.Comment
	for _, c := range orderedComments(s) {
		if c.Path == path && commentScope(c) == wire.ScopeFile {
			out = append(out, c)
		}
	}
	return out
}

func commentBadge(c wire.Comment, t theme) string {
	marker, color := "▐", cPending
	if c.State == wire.StateStale {
		marker, color = "⚠", cStale
	} else if isAgentComment(c) {
		marker, color = "◆", cAgent
	}
	body := c.Body
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[:i]
	}
	if len([]rune(body)) > 40 {
		body = string([]rune(body)[:39]) + "…"
	}
	return t.fg(color).Render(marker + " " + body)
}

func findDiff(v wire.View, path string) (wire.FileDiff, bool) {
	for _, f := range v.Files {
		if f.Path == path {
			return f, true
		}
	}
	return wire.FileDiff{}, false
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
