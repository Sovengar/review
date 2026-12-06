package tui

import (
	"fmt"
	"strings"
	"time"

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
	footerH := keybindBarHeight(s, cols)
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

	showFiles, showContent := !s.HiddenFiles, !s.HiddenContent
	filesW, contentW := paneWidths(cols, showFiles, showContent)
	files := renderFilesPane(s, filesW, bodyH, t)
	content := renderContentPane(s, contentW, bodyH, t)
	body := make([]string, bodyH)
	for i := 0; i < bodyH; i++ {
		var line strings.Builder
		if showFiles {
			line.WriteString(files[i])
		}
		if showContent {
			line.WriteString(content[i])
		}
		body[i] = line.String()
	}
	if !s.HiddenQueue {
		overlayComments(s, body, cols, bodyH, t)
	}
	if s.PickerOpen {
		overlayPicker(s, body, cols, bodyH, t)
	}
	if s.ShowCoverage {
		overlayCoverage(s, body, cols, bodyH, t)
	}
	if s.Expanded != nil {
		overlayCommentDetail(s, body, cols, bodyH, t)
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

func paneWidths(cols int, showFiles, showContent bool) (files, content int) {
	if !showFiles && !showContent {
		showContent = true
	}
	if showContent && !showFiles {
		return 0, cols
	}
	if !showContent {
		if showFiles {
			files = cols
		}
		return
	}
	if showFiles {
		files = cols / 4
		if files < 20 {
			files = 20
		}
	}
	content = cols - files
	if content < 20 {
		content = 20
		if showFiles {
			files = cols - content
		}
	}
	if files < 0 {
		files = 0
	}
	if content < 0 {
		content = 0
	}
	return
}

// overlayComments places the comments box over the body without shrinking the
// explorer or the diff pane.
func overlayComments(s State, body []string, cols, bodyH int, t theme) {
	queueH := bodyH - 2
	if queueH > 24 {
		queueH = 24
	}
	if queueH < 3 {
		queueH = 3
	}
	if queueH > bodyH {
		queueH = bodyH
	}
	queueW := cols / 2
	if queueW < 40 {
		queueW = 40
	}
	if queueW > cols-4 {
		queueW = cols - 4
	}
	if queueW < 8 {
		queueW = 8
	}
	box := renderQueuePane(s, queueW, queueH, t)
	x := maxInt(0, (cols-queueW)/2)
	y := maxInt(0, (bodyH-queueH)/2)
	for i, line := range box {
		row := y + i
		if row < 0 || row >= len(body) {
			continue
		}
		left := ansi.Truncate(body[row], x, "")
		right := ansi.TruncateLeft(body[row], x+ansi.StringWidth(line), "")
		body[row] = fit(left+line+right, cols)
	}
}

// overlayPicker places the commit picker over the body without resizing any
// pane. The list is newest first and the marked range endpoint keeps a bullet.
func overlayPicker(s State, body []string, cols, bodyH int, t theme) {
	w := cols - 8
	if w > 100 {
		w = 100
	}
	if w < 40 {
		w = 40
	}
	if w > cols-2 {
		w = cols - 2
	}
	h := len(s.PickerCommits) + 2
	if h > bodyH-2 {
		h = bodyH - 2
	}
	if h < 3 {
		h = 3
	}
	rows := h - 2
	// Keep the cursor visible inside a short window.
	top := 0
	if len(s.PickerCommits) > rows && rows > 1 {
		top = clamp(s.PickerCursor-rows/2, 0, len(s.PickerCommits)-rows)
	}
	lines := make([]string, 0, rows)
	for i := top; i < len(s.PickerCommits) && len(lines) < rows; i++ {
		c := s.PickerCommits[i]
		marker := " "
		if i == s.PickerCursor {
			marker = ">"
		} else if i == s.PickerStart {
			marker = "*"
		}
		subject := c.Subject
		if subject == "" {
			subject = "(no subject)"
		}
		lines = append(lines, fmt.Sprintf("%s %s  %s  %s", marker, pickerShort(c.Short), pickerDate(c.Time), subject))
	}
	box := paneBoxTitle(lines, w, h, true, "Commit hashes", t)
	x := maxInt(0, (cols-w)/2)
	y := maxInt(0, (bodyH-h)/2)
	for i, line := range box {
		row := y + i
		if row < 0 || row >= len(body) {
			continue
		}
		left := ansi.Truncate(body[row], x, "")
		right := ansi.TruncateLeft(body[row], x+ansi.StringWidth(line), "")
		body[row] = fit(left+line+right, cols)
	}
}

// placeBox copies a rendered box onto the body rows, centred, without touching
// the panes underneath its edges.
func placeBox(box []string, body []string, cols, bodyH int) {
	if len(box) == 0 {
		return
	}
	w := ansi.StringWidth(box[0])
	x := maxInt(0, (cols-w)/2)
	y := maxInt(0, (bodyH-len(box))/2)
	for i, line := range box {
		row := y + i
		if row < 0 || row >= len(body) {
			continue
		}
		left := ansi.Truncate(body[row], x, "")
		right := ansi.TruncateLeft(body[row], x+ansi.StringWidth(line), "")
		body[row] = fit(left+line+right, cols)
	}
}

// overlayCommentDetail shows one comment with its whole conversation: the
// comment itself and every reply under it, the agent's included. Long bodies
// are cut at the box bottom; the overlay never shrinks a pane.
func overlayCommentDetail(s State, body []string, cols, bodyH int, t theme) {
	group := s.ExpandedGroup
	if len(group) == 0 {
		group = []wire.Comment{*s.Expanded}
	}
	w := cols - 8
	if w > 90 {
		w = 90
	}
	if w < 20 {
		w = 20
	}
	if w > cols-2 {
		w = cols - 2
	}
	h := bodyH - 2
	if h > 20 {
		h = 20
	}
	if h < 4 {
		h = 4
	}
	if h > bodyH {
		h = bodyH
	}
	// One row per root comment: folded rows keep the anchor and a preview,
	// unfolded rows carry the body and its replies.
	lines := make([]string, 0, len(group)*4)
	for i, c := range group {
		marker := " "
		if i == s.ExpandedCursor {
			marker = "▸"
		}
		head := fmt.Sprintf("%s [%s] %s · %s", marker, c.State, commentScope(c), commentLocation(c))
		if isReply(c) {
			head += " · reply"
		}
		if !s.ExpandedOpen[c.ID] {
			head += " · " + firstBodyLine(c.Body)
			lines = append(lines, fit(head, w-4))
			continue
		}
		lines = append(lines, t.bold(cHunk).Render(fit(head, w-4)), "")
		for _, line := range wrapEditorText(c.Body, w-4) {
			lines = append(lines, line)
		}
		for _, reply := range repliesUnder(s.Comments, c.ID) {
			head := fit(fmt.Sprintf(" ↳ %s reply", commentAuthor(reply)), w-4)
			if isAgentComment(reply) {
				head = t.fg(cAgent).Render(head)
			} else {
				head = t.fg(cBorder).Render(head)
			}
			lines = append(lines, "", head)
			for _, line := range wrapEditorText(reply.Body, w-4) {
				lines = append(lines, line)
			}
		}
		if i < len(group)-1 {
			lines = append(lines, "")
		}
	}
	title := "Comment"
	if len(group) > 1 {
		title = fmt.Sprintf("Comments · %d", len(group))
	}
	box := paneBoxTitle(lines, w, h, true, title, t)
	placeBox(box, body, cols, bodyH)
}

// commentLocation names where a comment is anchored, without the line for a
// whole-file comment.
func commentLocation(c wire.Comment) string {
	if commentScope(c) == wire.ScopeFile {
		return c.Path
	}
	return fmt.Sprintf("%s:%d", c.Path, c.StartLine)
}

// firstBodyLine is the folded-row preview: the first line of the body only.
func firstBodyLine(body string) string {
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[:i]
	}
	body = strings.ReplaceAll(body, "\t", " ")
	if len([]rune(body)) > 40 {
		body = string([]rune(body)[:39]) + "…"
	}
	if body == "" {
		return "(empty)"
	}
	return body
}

func pickerShort(short string) string {
	if short == "" {
		return "???????"
	}
	if len(short) > 10 {
		short = short[:10]
	}
	for len(short) < 7 {
		short += " "
	}
	return short
}

func pickerDate(ts int64) string {
	if ts <= 0 {
		return "          "
	}
	return time.Unix(ts, 0).UTC().Format("2006-01-02")
}

// overlayCoverage places the requirement coverage matrix over the body without
// shrinking the explorer or the diff pane. It is a reading surface, not a modal.
func overlayCoverage(s State, body []string, cols, bodyH int, t theme) {
	w := cols - 8
	if w > 110 {
		w = 110
	}
	if w < 24 {
		w = 24
	}
	h := bodyH - 2
	if h > 20 {
		h = 20
	}
	if h < 4 {
		h = 4
	}
	if h > bodyH {
		h = bodyH
	}
	lines := coverageLines(s, w-4)
	box := paneBoxTitle(lines, w, h, false, "Tests", t)
	x := maxInt(0, (cols-w)/2)
	y := maxInt(0, (bodyH-h)/2)
	for i, line := range box {
		row := y + i
		if row < 0 || row >= len(body) {
			continue
		}
		left := ansi.Truncate(body[row], x, "")
		right := ansi.TruncateLeft(body[row], x+ansi.StringWidth(line), "")
		body[row] = fit(left+line+right, cols)
	}
}

func coverageLines(s State, width int) []string {
	rep := s.Coverage
	if rep == nil {
		msg := s.CoverageError
		if msg == "" {
			msg = "no coverage loaded: press T"
		}
		return []string{fit(" "+msg, width)}
	}
	out := []string{fit(fmt.Sprintf(" %d total · %d covered · %d partial · %d missing",
		rep.Summary.Total, rep.Summary.Covered, rep.Summary.Partial, rep.Summary.Missing), width)}
	for i, row := range rep.Rows {
		names := make([]string, 0, len(row.Tests))
		for _, tc := range row.Tests {
			names = append(names, tc.Name)
		}
		suffix := ""
		if len(names) > 0 {
			suffix = " → " + strings.Join(names, ", ")
		}
		mark := "✗"
		switch row.Verdict {
		case wire.VerdictCovered:
			mark = "✓"
		case wire.VerdictPartial:
			mark = "~"
		}
		out = append(out, fit(fmt.Sprintf(" %s %d. %s%s", mark, i+1, row.Text, suffix), width))
	}
	return out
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

// renderTitleBar builds one segmented bar: a coloured scope chip, the scope
// totals, the layout, the replies toggle and then whatever status the cockpit has
// to report. The session id is not status: it sits alone at the right edge.
// Segments are styled before the join, so no inner reset can cancel the style
// of what follows.
func renderTitleBar(s State, cols int, t theme) string {
	sep := t.fg(cBorder).Render("  ·  ")
	parts := []string{scopeChip(s, t)}
	if add, del := scopeTotals(s.View.Files); add+del > 0 {
		parts = append(parts, t.bold(cAdd).Render(fmt.Sprintf("+%d", add))+" "+t.bold(cDel).Render(fmt.Sprintf("-%d", del)))
	}
	parts = append(parts, layoutSegment(s, t))
	parts = append(parts, repliesSegment(s, t))
	if s.SearchEditing {
		parts = append(parts, t.fg(cQueue).Render("/"+s.SearchInput+"▏"))
	} else if s.SearchActive {
		parts = append(parts, t.fg(cQueue).Render("/"+s.SearchQuery))
	}
	if s.Message != "" {
		parts = append(parts, t.bold(cQueue).Render("! "+s.Message))
	}
	return titleBarLine(strings.Join(parts, sep), sessionBadge(s, t), cols)
}

// titleBarLine lays the left segments out and pins the session badge to the
// right edge. A bar too narrow for both keeps the left segments and drops the
// badge: the session id is the least useful thing on the line.
func titleBarLine(left, right string, cols int) string {
	left = " " + left
	rightWidth := ansi.StringWidth(right)
	if right == "" || cols-rightWidth-1 < 20 {
		return fit(left, cols)
	}
	line := fit(left, cols-rightWidth-1) + " " + right
	if pad := cols - ansi.StringWidth(line); pad > 0 {
		line += strings.Repeat(" ", pad)
	}
	return line
}

// sessionBadge is the short session id pinned to the right edge.
func sessionBadge(s State, t theme) string {
	if s.Session == "" || s.Session == "default" {
		return ""
	}
	id := s.Session
	if len([]rune(id)) > 8 {
		id = string([]rune(id)[:8])
	}
	return t.fg(cDim).Render(id)
}

// scopeChip colours the scope itself: pink for a turn, blue for a session,
// amber for the working tree and violet for commit ranges.
func scopeChip(s State, t theme) string {
	color := cAgent
	switch s.Scope {
	case "", "turn":
		color = cActive
	case "session":
		color = cHunk
	case "workingtree", "workspace":
		color = cQueue
	}
	return t.bold(color).Render("[" + scopeTitle(s) + "]")
}

// scopeTitle renders the scope chip, including the short commit id or the
// inclusive range endpoints.
func scopeTitle(s State) string {
	switch s.Scope {
	case "workingtree", "workspace":
		return "WORKING TREE"
	case "commit":
		id := s.ScopeRev
		if id == "" {
			id = s.View.Refs.To
		}
		return "COMMIT " + shortCommit(id)
	case "commits":
		from, to := s.ScopeFrom, s.ScopeTo
		if from == "" {
			from = s.View.Refs.From
		}
		if to == "" {
			to = s.View.Refs.To
		}
		return "COMMITS " + shortCommit(from) + ".." + shortCommit(to)
	case "", "turn":
		return "TURN"
	default:
		return strings.ToUpper(s.Scope)
	}
}

// shortCommit shortens a commit object id to eight characters and leaves
// other refs to shortRef.
func shortCommit(ref string) string {
	if ref == "" {
		return "-"
	}
	if len(ref) == 40 && isHex(ref) {
		return ref[:8]
	}
	return shortRef(ref)
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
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

// layoutSegment is the layout chip in the title bar. The name and its colour
// carry the state together, so the bar reads as one word instead of a label
// plus a value.
func layoutSegment(s State, t theme) string {
	return t.bold(layoutColor(s.Layout)).Render(layoutTitle(s.Layout))
}

// layoutTitle is the human name of one layout value. none reads as a file view
// because that is what it shows.
func layoutTitle(layout string) string {
	switch layout {
	case LayoutNone, "file":
		return "File view"
	case LayoutSplit:
		return "Split view"
	case LayoutAuto:
		return "Auto view"
	default: // "", stacked and the legacy unified value
		return "Stacked view"
	}
}

// layoutColor maps a layout onto the palette so each view is recognisable at a
// glance: stacked reuses the hunk colour, split the file colour.
func layoutColor(layout string) string {
	switch layout {
	case LayoutNone, "file":
		return cAdd
	case LayoutSplit:
		return cFile
	case LayoutAuto:
		return cAgent
	default:
		return cHunk
	}
}

// repliesSegment is the agent-reply toggle: an open eye when agent-authored
// comments are shown in the diff, a struck-through eye when they are hidden.
// The icon carries the state so the bar does not need the word "hidden".
func repliesSegment(s State, t theme) string {
	icon, color := "\uf06e", cAdd
	if !s.AgentReplies {
		icon, color = "\uf070", cDim
	}
	return t.fg(cDim).Render("replies ") + t.fg(color).Render(icon)
}

type keybind struct {
	key  string
	desc string
}

func keybindContextEntries(s State) []keybind {
	if s.TaskID != "" {
		entries := keybindContextEntriesNoTests(s)
		return append(entries, keybind{"T", "tests"})
	}
	return keybindContextEntriesNoTests(s)
}

func keybindContextEntriesNoTests(s State) []keybind {
	switch {
	case s.Expanded != nil:
		return []keybind{{"j/k", "move"}, {"space", "fold"}, {"enter", "fold"}, {"esc", "close"}}
	case s.SubmenuOpen:
		entries := submenuEntriesOf(s.SubmenuKind)
		out := make([]keybind, 0, len(entries))
		for _, e := range entries {
			out = append(out, keybind{e.key, e.desc})
		}
		return out
	case s.PickerOpen:
		return []keybind{
			{"j/k", "move"}, {"space", "mark range"}, {"enter", "review"},
			{"esc", "close"},
		}
	case s.Editor:
		return []keybind{{"enter", "save"}, {"esc", "cancel"}, {"ctrl-j", "newline"}}
	case s.SearchEditing:
		return []keybind{{"type", "pattern"}, {"enter", "search"}, {"esc", "cancel"}}
	case s.Focus == PaneFiles:
		return []keybind{
			{"j/k", "move"}, {"enter", "open"}, {"esc", "back"}, {"{/}", "file"},
			{"c", "comment file"}, {"e", "explorer"},
			{"E", "edit"}, {"C", "comments"}, {"/ n/N", "search"},
			{"v", "Visuals"}, {"tab", "scope"},
		}
	case s.Focus == PaneQueue:
		return []keybind{
			{"j/k", "move"}, {"enter", "jump"}, {"space", "thread"}, {"esc", "close"}, {"x", "delete"},
			{"c", "comment"}, {"C", "comments"},
			{"e", "explorer"}, {"E", "edit"}, {"/ n/N", "search"},
			{"v", "Visuals"}, {"tab", "scope"},
		}
	default:
		return []keybind{
			{"j/k", "line"}, {"J/K ctrl-↑ ctrl-↓", "hunk"}, {"pgup/pgdn", "10 lines"}, {"c", "comment"}, {"C", "comments"},
			{"[/]", "comment"}, {"E", "edit"}, {"x", "del"},
			{"{/}", "file"}, {"g/G", "ends"}, {"e", "explorer"}, {"esc", "back"},
			{"/ n/N", "find"}, {"v", "Visuals"}, {"tab", "scope"},
		}
	}
}

// keybindGlobalEntries are the actions that stay available while the cockpit
// is in its normal key-driven mode. The editor and search input consume every
// printable key, so sending and quitting are not actions there.
func keybindGlobalEntries(s State) []keybind {
	if s.Editor || s.SearchEditing || s.PickerOpen || s.SubmenuOpen || s.Expanded != nil {
		return nil
	}
	return []keybind{{"ctrl-c", "Commit hashes"}, {"s", "send"}, {"q", "quit"}}
}

func keybindEntries(s State) []keybind {
	out := keybindContextEntries(s)
	return append(out, keybindGlobalEntries(s)...)
}

// keybindText is the plain-text projection of the bar, used by tests and by the
// single-line fallback on very short terminals.
func keybindText(s State) string {
	entries := keybindEntries(s)
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		parts = append(parts, e.key+" "+e.desc)
	}
	return strings.Join(parts, " · ")
}

const maxKeybindsPerRow = 7

func keybindRowWidth(entries []keybind) int {
	w := 0
	for i, e := range entries {
		if i > 0 {
			w += 3 // " · "
		}
		w += ansi.StringWidth(e.key) + 1 + ansi.StringWidth(e.desc)
	}
	return w
}

// packKeybinds wraps entries into rows of at most maxKeybindsPerRow items and
// never wider than width. A single over-wide entry gets its own row and is
// truncated at render time.
func packKeybinds(entries []keybind, width int) [][]keybind {
	var rows [][]keybind
	var row []keybind
	for _, e := range entries {
		candidate := append(append([]keybind(nil), row...), e)
		if len(row) > 0 && (len(row) >= maxKeybindsPerRow || keybindRowWidth(candidate) > width) {
			rows = append(rows, row)
			row = []keybind{e}
			continue
		}
		row = candidate
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	return rows
}

func keybindBarHeight(s State, cols int) int {
	if cols < 10 {
		return 1
	}
	rows := packKeybinds(keybindEntries(s), cols-2)
	if len(rows) == 0 {
		return 3
	}
	return 2 + len(rows)
}

func renderKeybindRow(entries []keybind, t theme) string {
	var b strings.Builder
	for i, e := range entries {
		if i > 0 {
			b.WriteString(t.fg(cBorder).Render(" · "))
		}
		b.WriteString(t.bold(cActive).Render(e.key))
		b.WriteString(" ")
		b.WriteString(t.fg(cDim).Render(e.desc))
	}
	return b.String()
}

func keybindTitle(s State) string {
	switch {
	case s.Expanded != nil:
		return "Keys · Comments"
	case s.SubmenuOpen:
		if s.SubmenuKind == SubmenuView {
			return "Keys · Visuals"
		}
		return "Keys · Comment menu"
	case s.PickerOpen:
		return "Keys · Commit hashes"
	case s.Editor:
		return "Keys · Editor"
	case s.Focus == PaneFiles:
		return "Keys · Explorer"
	case s.Focus == PaneQueue:
		return "Keys · Comments"
	default:
		return "Keys · Content"
	}
}

func renderKeybindsBar(s State, cols, h int, t theme) []string {
	entries := keybindEntries(s)
	if h < 3 || cols < 10 {
		return []string{fit(" "+keybindText(s)+" ", cols)}
	}
	rows := packKeybinds(entries, cols-2)
	avail := h - 2
	if avail < 1 {
		avail = 1
	}
	if len(rows) > avail {
		rows = rows[:avail]
	}
	title := keybindTitle(s)
	topFill := cols - 5 - ansi.StringWidth(title)
	if topFill < 0 {
		topFill = 0
	}
	top := "╭─ " + title + " " + strings.Repeat("─", topFill) + "╮"
	top = fit(top, cols)
	bottom := "╰" + strings.Repeat("─", maxInt(0, cols-2)) + "╯"
	border := t.fg(cBorder)
	out := []string{border.Render(top)}
	for _, row := range rows {
		out = append(out, border.Render("│")+fit(renderKeybindRow(row, t), cols-2)+border.Render("│"))
	}
	out = append(out, border.Render(bottom))
	return out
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
	tail := strings.Repeat("─", fill) + "╮"
	if !t.enabled {
		return "╭─" + text + tail
	}
	color := cBorder
	if focused {
		color = cActive
	}
	border := t.fg(color)
	// The title may carry its own colour (the file header does). Style the
	// border segments separately: one Render around the whole line would let
	// the title's final reset leave the remaining rule in the default colour,
	// which reads as a white stretch on a dark theme.
	if strings.ContainsRune(text, 0x1b) {
		return border.Render("╭─") + text + border.Render(tail)
	}
	return border.Render("╭─" + text + tail)
}

func paneBoxTitle(content []string, w, h int, focused bool, title string, t theme) []string {
	return paneBoxTitleFooters(content, w, h, focused, title, "", "", t)
}

func paneBoxTitleFooters(content []string, w, h int, focused bool, title, footerLeft, footerRight string, t theme) []string {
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
	if len(out) > 1 && (footerLeft != "" || footerRight != "") {
		out[len(out)-1] = paneBottomBorder(w, footerLeft, footerRight, focused, t)
	}
	for i := range out {
		out[i] = fit(out[i], w)
	}
	return out
}

// paneBottomBorder embeds footer labels in the bottom border itself, so the
// pane content never steals a row from the scrolling body.
func paneBottomBorder(w int, left, right string, focused bool, t theme) string {
	if w < 4 {
		w = 4
	}
	inner := w - 2
	leftText, rightText := "", ""
	if left != "" {
		leftText = " " + left + " "
	}
	if right != "" {
		rightText = " " + right + " "
	}
	if ansi.StringWidth(rightText) > inner-1 {
		rightText = ansi.Truncate(rightText, maxInt(0, inner-1), "…")
	}
	avail := inner - ansi.StringWidth(leftText) - ansi.StringWidth(rightText)
	if avail < 1 {
		leftText = ""
		avail = inner - ansi.StringWidth(rightText)
	}
	if avail < 1 {
		rightText = ""
		avail = inner
	}
	color := cBorder
	if focused {
		color = cActive
	}
	return t.fg(color).Render("╰") +
		t.fg(cDim).Render(leftText) +
		t.fg(color).Render(strings.Repeat("─", maxInt(0, avail))) +
		t.fg(cDim).Render(rightText) +
		t.fg(color).Render("╯")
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
	visible := innerH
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
			stats = " " + t.fg(cAdd).Render(fmt.Sprintf("+%d", st.add)) +
				" " + t.fg(cDel).Render(fmt.Sprintf("-%d", st.del))
		}
		badge := ""
		if contract, ok := contractFor(s.View, r.path); ok {
			badge = apiBadge(contract, t)
		}
		line := cursor + indent + t.fg(color).Render(glyph) + " " + t.fg(cText).Render(r.label) +
			badge + stats + t.fg(cDim).Render(marker)
		content = append(content, line)
	}
	return paneBoxTitle(content, w, h, s.Focus == PaneFiles, "Explorer", t)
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
	visible := visibleComments(s)
	commentCount := 0
	for _, c := range visible {
		if c.Path == s.File.Path {
			commentCount++
		}
	}
	footerRight := fmt.Sprintf("Total comments %d · this file %d", len(visible), commentCount)
	if s.LoadError != "" {
		return paneBoxTitleFooters([]string{
			t.bold(cFile).Render("file  " + s.File.Path),
			t.fg(cDel).Render("could not load: " + s.LoadError),
		}, w, h, s.Focus == PaneContent, "", "", footerRight, t)
	}
	if s.File.Path == "" {
		return paneBoxTitleFooters([]string{t.bold(cFile).Render("file"), t.fg(cDim).Render("select a file")}, w, h, s.Focus == PaneContent, "", "", footerRight, t)
	}
	if s.File.Binary {
		return paneBoxTitleFooters([]string{
			t.bold(cFile).Render("file  " + s.File.Path),
			t.fg(cDel).Render("binary file — content unavailable, comments disabled"),
		}, w, h, s.Focus == PaneContent, "", "", footerRight, t)
	}
	if s.File.TooLarge {
		return paneBoxTitleFooters([]string{
			t.bold(cFile).Render("file  " + s.File.Path),
			t.fg(cDel).Render("file exceeds 1 MiB — content unavailable, comments disabled"),
		}, w, h, s.Focus == PaneContent, "", "", footerRight, t)
	}

	diff, isDiff := findDiff(s.View, s.File.Path)
	title := "file  " + s.File.Path
	var lines []contentLine
	fileView := fileLayout(s) && (!isDiff || diff.Status != "deleted")
	if isDiff && len(diff.Hunks) > 0 && !fileView {
		title = fileHeaderText(s, diff, t)
		rule := t.fg(cRule).Render(strings.Repeat("─", maxInt(1, w-4)))
		lines = append([]contentLine{{text: rule}}, renderDiffLines(s, diff, t, w)...)
	} else {
		if isDiff {
			title = fileHeaderText(s, diff, t)
		}
		lines = fileLines(s, t)
	}
	if isDiff && diff.Status == "deleted" {
		title = "deleted  " + s.File.Path + t.fg(cDel).Render("  (old side)")
		lines = append([]contentLine{{text: t.fg(cDel).Render("deleted in this change — showing the old side"), bg: "52"}}, lines...)
	}
	if contract, ok := contractFor(s.View, s.File.Path); ok {
		if detail := apiDetailLines(contract, t); len(detail) > 0 {
			lines = append(detail, lines...)
		}
	}
	bodyH := innerH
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
	footerLeft := ""
	if len(lines) > bodyH && bodyH > 0 {
		footerLeft = fmt.Sprintf("%d-%d/%d", scroll+1, minInt(scroll+bodyH, len(lines)), len(lines))
	}
	if fc := fileComments(s, s.File.Path); len(fc) > 0 {
		if footerLeft != "" {
			footerLeft += "  "
		}
		// Every file comment is reachable with x, so the footer shows which
		// one is current instead of silently dropping the rest.
		idx := clamp(s.FileCommentCursor, 0, len(fc)-1)
		if s.Expanded != nil {
			// While the overlay is open its cursor owns the position.
			idx = clamp(s.ExpandedCursor, 0, len(fc)-1)
		}
		footerLeft += commentBadge(fc[idx], t)
		if len(fc) > 1 {
			footerLeft += t.fg(cDim).Render(fmt.Sprintf(" %d/%d", idx+1, len(fc)))
		}
	}
	content := make([]string, 0, bodyH)
	for i := scroll; i < len(lines) && len(content) < bodyH; i++ {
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
	return paneBoxTitleFooters(content, w, h, s.Focus == PaneContent, title, footerLeft, footerRight, t)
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

// scopeTotals sums the whole scope, so the title bar answers "how big is this
// review" for whichever scope is open: turn, session or workingtree.
func scopeTotals(files []wire.FileDiff) (add, del int) {
	for _, f := range files {
		add += f.Additions
		del += f.Deletions
	}
	return add, del
}

func fileHeaderText(s State, d wire.FileDiff, t theme) string {
	glyph, color := statusGlyph(d.Status)
	name := d.Path
	if d.Status == "renamed" && !strings.Contains(name, " -> ") {
		name = "a/" + name + " -> b/" + name
	}
	out := t.bold(cFile).Render(name) + " " + t.fg(color).Render(glyph) +
		" " + t.fg(cAdd).Render(fmt.Sprintf("+%d", d.Additions)) +
		" " + t.fg(cDel).Render(fmt.Sprintf("-%d", d.Deletions))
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

func fileLineText(lines []wire.FileLine, number int) string {
	if number <= 0 || number > len(lines) {
		return ""
	}
	return lines[number-1].Text
}

func diffLineRow(s State, d wire.FileDiff, t theme, lexer chroma.Lexer, l wire.DiffLine, fileIdx, hi int, matches []searchMatch, emph []span, oldLine, newLine int) contentLine {
	oldNum, newNum := "", ""
	cur := false
	sign := " "
	color, bg := cText, ""
	switch l.Kind {
	case "add":
		if newLine > 0 {
			newNum = fmt.Sprintf("%d", newLine)
		}
		sign = "+"
		color = cAdd
		cur = newLine > 0 && newLine == s.LineCursor+1
	case "del":
		if oldLine > 0 {
			oldNum = fmt.Sprintf("%d", oldLine)
		}
		sign = "-"
		color = cDel
		cur = oldLine > 0 && oldLine == s.LineCursor+1
	default:
		if oldLine > 0 {
			oldNum = fmt.Sprintf("%d", oldLine)
		}
		if newLine > 0 {
			newNum = fmt.Sprintf("%d", newLine)
		}
		color = cText
		cur = newLine > 0 && newLine == s.LineCursor+1
	}
	marker := " "
	if cur {
		marker = "▸"
	}
	gutter := t.fg(color).Render(fmt.Sprintf("%s %4s %4s %s", marker, oldNum, newNum, sign))
	text := highlightLine(t, lexer, l.Text)
	if len(matches) > 0 {
		ln, side := l.NewLine, wire.SideNew
		if l.Kind == "del" {
			ln, side = l.OldLine, wire.SideOld
		}
		if highlighted, ok := searchHighlightLine(t, l.Text, s, matches, fileIdx, hi, ln, side); ok {
			text = highlighted
		}
	}
	if t.enabled && len(emph) > 0 {
		emphBg := ""
		switch l.Kind {
		case "add":
			emphBg = cAddEmph
		case "del":
			emphBg = cDelEmph
		}
		text = overlayEmphBg(text, emph, emphBg, bg)
	}
	inline := ""
	ln, side := l.NewLine, wire.SideNew
	if l.Kind == "del" {
		ln, side = l.OldLine, wire.SideOld
	}
	if ln > 0 && (!s.Editor || s.LineCursor+1 != ln) {
		inline = inlineComments(s, d.Path, ln, side, t)
	}
	return contentLine{text: gutter + " " + text, current: cur, bg: bg, inline: inline}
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
	deleted := d.Status == "deleted"
	var out []contentLine
	oldPos, newPos := 1, 1
	for hi, h := range d.Hunks {
		gap := h.OldStart - oldPos
		if !deleted {
			if gapNew := h.NewStart - newPos; gapNew < gap {
				gap = gapNew
			}
		}
		if gap < 0 {
			gap = 0
		}
		for k := 0; k < gap; k++ {
			oldLine, newLine := oldPos, newPos
			text := fileLineText(s.File.Lines, newLine)
			if deleted {
				text = fileLineText(s.File.Lines, oldLine)
			}
			out = append(out, diffLineRow(s, d, t, lexer, wire.DiffLine{
				Kind: "context", OldLine: oldLine, NewLine: newLine, Text: text,
			}, fileIdx, hi, searchMatches, nil, oldLine, newLine))
			if oldPos > 0 {
				oldPos++
			}
			if newPos > 0 {
				newPos++
			}
		}
		if hi > 0 {
			out = append(out, contentLine{text: ""})
		}
		decl := declarationAbove(s.File.Lines, h.NewStart)
		if deleted {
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
		emph := hunkEmphasis(h.Lines)
		for li, l := range h.Lines {
			if l.OldLine > 0 {
				oldLine = l.OldLine
			}
			if l.NewLine > 0 {
				newLine = l.NewLine
			}
			out = append(out, diffLineRow(s, d, t, lexer, l, fileIdx, hi, searchMatches, emph[li].spans, oldLine, newLine))
			switch l.Kind {
			case "add":
				newLine++
			case "del":
				oldLine++
			default:
				oldLine++
				newLine++
			}
		}
		oldPos, newPos = oldLine, newLine
	}
	totalLines := len(s.File.Lines)
	if deleted {
		for oldPos > 0 && oldPos <= totalLines {
			out = append(out, diffLineRow(s, d, t, lexer, wire.DiffLine{
				Kind: "context", OldLine: oldPos, Text: fileLineText(s.File.Lines, oldPos),
			}, fileIdx, len(d.Hunks)-1, searchMatches, nil, oldPos, 0))
			oldPos++
		}
	} else {
		for newPos > 0 && newPos <= totalLines {
			oldLine := oldPos
			if oldLine < 0 {
				oldLine = 0
			}
			out = append(out, diffLineRow(s, d, t, lexer, wire.DiffLine{
				Kind: "context", OldLine: oldLine, NewLine: newPos, Text: fileLineText(s.File.Lines, newPos),
			}, fileIdx, len(d.Hunks)-1, searchMatches, nil, oldLine, newPos))
			if oldPos > 0 {
				oldPos++
			}
			newPos++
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
	switch s.Layout {
	case LayoutSplit:
		return LayoutSplit
	case LayoutNone, "file":
		return LayoutNone
	case LayoutAuto:
		if s.Width >= 160 {
			return LayoutSplit
		}
		return LayoutStacked
	default: // "", stacked and the legacy unified value
		return LayoutStacked
	}
}

// fileLayout reports whether the content pane shows the whole file instead of
// the diff. "file" stays accepted as an alias for the v-cycle value none.
func fileLayout(s State) bool {
	return s.Layout == LayoutNone || s.Layout == "file"
}

func renderDiffLines(s State, d wire.FileDiff, t theme, w int) []contentLine {
	if effectiveLayout(s) == "split" {
		return splitLines(s, d, t, w)
	}
	return diffLines(s, d, t)
}

// splitSideLine is splitSide without needing the whole diff path.
func splitSideLine(s State, t theme, lexer chroma.Lexer, path string, l wire.DiffLine, number int, sign, color, side string, width int, matches []searchMatch, emph []span, fileIdx, hi int, withInline bool) (string, bool) {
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
	if t.enabled && len(emph) > 0 {
		emphBg := ""
		switch sign {
		case "+":
			emphBg = cAddEmph
		case "-":
			emphBg = cDelEmph
		}
		text = overlayEmphBg(text, emph, emphBg, "")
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
	deleted := d.Status == "deleted"
	var out []contentLine
	oldPos, newPos := 1, 1
	emitContext := func(oldLine, newLine, hi int) {
		text := fileLineText(s.File.Lines, newLine)
		if deleted {
			text = fileLineText(s.File.Lines, oldLine)
		}
		l := wire.DiffLine{Kind: "context", OldLine: oldLine, NewLine: newLine, Text: text}
		left, lc := strings.Repeat(" ", leftW), false
		right, rc := strings.Repeat(" ", rightW), false
		if oldLine > 0 {
			left, lc = splitSideLine(s, t, lexer, d.Path, l, oldLine, " ", cText, wire.SideOld, leftW, searchMatches, nil, fileIdx, hi, true)
		}
		if newLine > 0 {
			right, rc = splitSideLine(s, t, lexer, d.Path, l, newLine, " ", cText, wire.SideNew, rightW, searchMatches, nil, fileIdx, hi, true)
		}
		out = append(out, contentLine{text: left + sep + right, current: lc || rc})
	}
	for hi, h := range d.Hunks {
		if hi > 0 {
			out = append(out, contentLine{text: ""})
		}
		gap := h.OldStart - oldPos
		if !deleted {
			if gapNew := h.NewStart - newPos; gapNew < gap {
				gap = gapNew
			}
		}
		if gap < 0 {
			gap = 0
		}
		for k := 0; k < gap; k++ {
			emitContext(oldPos, newPos, hi)
			if oldPos > 0 {
				oldPos++
			}
			if newPos > 0 {
				newPos++
			}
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

		emph := hunkEmphasis(h.Lines)
		var dels, adds []int
		flush := func() {
			n := maxInt(len(dels), len(adds))
			for i := 0; i < n; i++ {
				left, lc := strings.Repeat(" ", leftW), false
				right, rc := strings.Repeat(" ", rightW), false
				if i < len(dels) {
					li := dels[i]
					l := h.Lines[li]
					left, lc = splitSideLine(s, t, lexer, d.Path, l, l.OldLine, "-", cDel, wire.SideOld, leftW, searchMatches, emph[li].spans, fileIdx, hi, true)
				}
				if i < len(adds) {
					li := adds[i]
					l := h.Lines[li]
					right, rc = splitSideLine(s, t, lexer, d.Path, l, l.NewLine, "+", cAdd, wire.SideNew, rightW, searchMatches, emph[li].spans, fileIdx, hi, true)
				}
				out = append(out, contentLine{text: left + sep + right, current: lc || rc})
			}
			dels, adds = nil, nil
		}
		for li, l := range h.Lines {
			switch l.Kind {
			case "del":
				dels = append(dels, li)
			case "add":
				adds = append(adds, li)
			default:
				flush()
				left, _ := splitSideLine(s, t, lexer, d.Path, l, l.OldLine, " ", cText, wire.SideOld, leftW, searchMatches, nil, fileIdx, hi, true)
				right, rc := splitSideLine(s, t, lexer, d.Path, l, l.NewLine, " ", cText, wire.SideNew, rightW, searchMatches, nil, fileIdx, hi, true)
				out = append(out, contentLine{text: left + sep + right, current: rc})
			}
		}
		flush()
		oldPos, newPos = h.OldStart, h.NewStart
		for _, l := range h.Lines {
			if l.Kind != "add" {
				oldPos++
			}
			if l.Kind != "del" {
				newPos++
			}
		}
	}
	totalLines := len(s.File.Lines)
	if deleted {
		for oldPos > 0 && oldPos <= totalLines {
			emitContext(oldPos, 0, len(d.Hunks)-1)
			oldPos++
		}
	} else {
		for newPos > 0 && newPos <= totalLines {
			emitContext(oldPos, newPos, len(d.Hunks)-1)
			if oldPos > 0 {
				oldPos++
			}
			newPos++
		}
	}
	return out
}

func queueTitle(s State) string {
	total, agent := 0, 0
	for _, c := range s.Comments {
		total++
		if isAgentComment(c) {
			agent++
		}
	}
	if agent > 0 {
		return fmt.Sprintf("Comments %d · agent %d", total, agent)
	}
	return fmt.Sprintf("Comments %d", total)
}

// queueRow is one rendered line of the comments overlay. root is the thread
// index the row belongs to, so scrolling follows the cursor thread even when
// its replies are expanded below it.
type queueRow struct {
	text string
	root int
}

// commentAuthor names who wrote the comment or reply.
func commentAuthor(c wire.Comment) string {
	if c.Author == "" {
		return wire.AuthorUser
	}
	return c.Author
}

// firstLine keeps one comment body on one row.
func firstLine(body string) string {
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		return body[:i]
	}
	return body
}

func commentStateColor(c wire.Comment) string {
	switch c.State {
	case wire.StateStale:
		return cStale
	case wire.StateSent, wire.StateResolved:
		return cSent
	}
	if isAgentComment(c) {
		return cAgent
	}
	return cPending
}

// queueLine renders one comment row, root or reply, with its author marker.
func queueLine(c wire.Comment, cursor, reply bool, t theme) string {
	marker := "  "
	if cursor {
		marker = t.fg(cMarker).Render("▸ ")
	}
	indent, arrow := "", ""
	if reply {
		indent, arrow = "  ", "↳ "
	}
	loc := fmt.Sprintf("%s:%d", c.Path, c.StartLine)
	if commentScope(c) == wire.ScopeFile {
		loc = c.Path
	}
	line := marker + indent + arrow + t.fg(commentStateColor(c)).Render("["+c.State+"]") +
		t.fg(cDim).Render(" ["+commentScope(c)+"] ") + t.fg(cText).Render(loc) +
		t.fg(cAgent).Render(" ◆ "+commentAuthor(c))
	if c.Body != "" {
		line += t.fg(cDim).Render(" " + firstLine(c.Body))
	}
	return line
}

// queueRows builds the overlay rows: one root row per thread, plus either its
// expanded replies or a collapsed reply count. Replies are read here or in the
// comment overlay, never as navigation stops of their own.
func queueRows(s State, t theme) []queueRow {
	roots := threadRoots(s)
	rows := make([]queueRow, 0, len(roots))
	for i, root := range roots {
		rows = append(rows, queueRow{text: queueLine(root, i == s.QueueCursor, false, t), root: i})
		replies := repliesUnder(s.Comments, root.ID)
		if len(replies) == 0 {
			continue
		}
		if s.OpenThread == root.ID {
			for _, r := range replies {
				rows = append(rows, queueRow{text: queueLine(r, false, true, t), root: i})
			}
			continue
		}
		count := fmt.Sprintf("↳ %d replies · space", len(replies))
		if len(replies) == 1 {
			count = "↳ 1 reply · space"
		}
		rows = append(rows, queueRow{text: "    " + t.fg(cDim).Render(count), root: i})
	}
	return rows
}

func renderQueuePane(s State, w, h int, t theme) []string {
	innerH := h - 2
	if innerH < 1 {
		innerH = 1
	}
	rows := queueRows(s, t)
	content := make([]string, 0, innerH)
	if len(rows) == 0 {
		content = append(content, t.fg(cDim).Render("(no comments)"))
	}
	// Scroll by row so the cursor thread and its expanded replies stay near
	// the middle of the pane.
	cursorRow := 0
	for i, r := range rows {
		if r.root == s.QueueCursor {
			cursorRow = i
			break
		}
	}
	scroll := cursorRow - innerH/2
	if max := len(rows) - innerH; scroll > max {
		scroll = max
	}
	if scroll < 0 {
		scroll = 0
	}
	for i := scroll; i < len(rows) && len(content) < innerH; i++ {
		content = append(content, rows[i].text)
	}
	return paneBoxTitle(content, w, h, s.Focus == PaneQueue, queueTitle(s), t)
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
	if len(s.Comments) == 0 {
		return ""
	}
	var out string
	for _, c := range visibleComments(s) {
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
	if len(s.Comments) == 0 {
		return nil
	}
	var out []wire.Comment
	for _, c := range visibleComments(s) {
		if c.Path == path && commentScope(c) == wire.ScopeHunk && c.HunkFingerprint == fingerprint {
			out = append(out, c)
		}
	}
	return out
}

func fileComments(s State, path string) []wire.Comment {
	if len(s.Comments) == 0 {
		return nil
	}
	var out []wire.Comment
	for _, c := range visibleComments(s) {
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
	if isReply(c) {
		marker = "↳ " + marker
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
