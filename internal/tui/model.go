// Package tui is the cockpit: render and input only. It renders one State
// struct and reaches tree/file/comment content through review.Service. It must
// never import gitx, store or snapshot, and it never runs git itself.
package tui

import (
	"fmt"
	"sort"

	"reviewcli.dev/review/internal/review"
	"reviewcli.dev/review/internal/wire"
)

type Pane int

const (
	PaneScopes Pane = iota
	PaneFiles
	PaneContent
	PaneQueue
)

type State struct {
	Scope       string
	Session     string
	View        wire.View
	Tree        wire.Tree
	File        wire.File
	Comments    []wire.Comment
	Focus       Pane
	FileCursor  int
	LineCursor  int
	QueueCursor int
	Editor      bool
	EditorText  string
	Message     string
	LoadError    string
	HunkCursor   int
	CursorHeader bool

	// Width and Height are the terminal size the frame must fill exactly.
	Width  int
	Height int
	// Color is false under NO_COLOR or TERM=dumb; the frame stays aligned.
	Color bool
}

type KeyMsg struct{ Key string }

type Service interface {
	OpenScope(scope string) (wire.View, error)
	ListTree(ref string) (wire.Tree, error)
	OpenFile(ref, path, side string) (wire.File, error)
	AddComment(in review.CommentInput) (wire.Comment, error)
	DeleteComment(id string) error
	MarkSent(ids []string) error
}

type Model struct {
	State       State
	Service     Service
	HandoffPath string
	Delivery    string
	Finish      func(action string) error

	cache            map[string]wire.File
	pendingSelection bool
	commentScope     string
}

func NewModel(svc Service, session, scope, handoffPath, delivery string) (*Model, error) {
	view, err := svc.OpenScope(scope)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(view.Files, func(i, j int) bool { return view.Files[i].Path < view.Files[j].Path })
	tree, err := svc.ListTree(view.Refs.To)
	if err != nil {
		return nil, err
	}
	m := &Model{
		Service:     svc,
		HandoffPath: handoffPath,
		Delivery:    delivery,
		cache:       make(map[string]wire.File),
		State: State{
			Scope:    scope,
			Session:  session,
			View:     view,
			Tree:     tree,
			Comments: view.Comments,
			Focus:    PaneFiles,
		},
	}
	if len(view.Files) > 0 {
		_ = m.openPath(view.Files[0].Path)
	}
	return m, nil
}

// Update applies one key. It returns true when the cockpit should exit.
func (m *Model) Update(msg KeyMsg) bool {
	k := msg.Key
	if m.State.Editor {
		switch k {
		case "esc":
			m.State.Editor = false
			m.State.EditorText = ""
		case "newline", "ctrl-j":
			m.State.EditorText += "\n"
		case "enter":
			if err := m.commitEditor(); err != nil {
				m.State.Message = err.Error()
			} else {
				m.State.Editor = false
				m.State.EditorText = ""
			}
		case "backspace":
			if len(m.State.EditorText) > 0 {
				m.State.EditorText = m.State.EditorText[:len(m.State.EditorText)-1]
			}
		default:
			if len([]rune(k)) == 1 && k >= " " {
				m.State.EditorText += k
			}
		}
		return false
	}
	switch k {
	case "q", "esc", "ctrl-c":
		if m.Finish != nil {
			if err := m.Finish(wire.ActionCancel); err != nil {
				m.State.Message = err.Error()
				return false
			}
		}
		return true
	case "s":
		if m.Finish != nil {
			if err := m.Finish(wire.ActionSend); err != nil {
				m.State.Message = err.Error()
				return false
			}
		}
		return true
	case "tab":
		m.State.Focus = (m.State.Focus + 1) % 4
	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "pageup":
		m.move(-10)
	case "pagedown":
		m.move(10)
	case "home", "g":
		if m.State.Focus == PaneContent || k == "g" {
			m.State.LineCursor = 0
			m.State.CursorHeader = false
		}
	case "end", "G":
		if m.State.Focus == PaneContent || k == "G" {
			m.State.LineCursor = maxInt(0, len(m.State.File.Lines)-1)
			m.State.CursorHeader = false
		}
	case "n":
		m.gotoHunk(1)
	case "p":
		m.gotoHunk(-1)
	case "J":
		m.gotoFile(1)
	case "K":
		m.gotoFile(-1)
	case "enter":
		if m.State.Focus == PaneFiles {
			m.LoadSelection()
		}
	case "c":
		scope := wire.ScopeLine
		if m.State.Focus == PaneContent && m.State.CursorHeader {
			scope = wire.ScopeHunk
		}
		if err := m.beginComment(scope); err != nil {
			m.State.Message = err.Error()
		}
	case "C":
		if err := m.beginComment(wire.ScopeFile); err != nil {
			m.State.Message = err.Error()
		}
	case "x", "delete":
		if m.State.Focus == PaneQueue && len(m.State.Comments) > 0 {
			c := m.State.Comments[m.State.QueueCursor]
			if err := m.Service.DeleteComment(c.ID); err != nil {
				m.State.Message = err.Error()
			} else {
				m.reloadComments()
			}
		}
	}
	return false
}


func (m *Model) currentDiff() (wire.FileDiff, bool) {
	return findDiff(m.State.View, m.State.File.Path)
}

func (m *Model) gotoFile(d int) {
	n := len(m.State.View.Files)
	if n == 0 {
		return
	}
	m.State.FileCursor = ((m.State.FileCursor+d)%n + n) % n
	if err := m.openPath(m.selectedPath()); err != nil {
		m.State.LoadError = err.Error()
		return
	}
	m.pendingSelection = false
	m.State.HunkCursor = 0
	m.State.CursorHeader = false
}

func (m *Model) fileWithHunks(from, step int) int {
	n := len(m.State.View.Files)
	if n == 0 {
		return -1
	}
	for i := 0; i < n; i++ {
		idx := ((from+step*i)%n + n) % n
		if len(m.State.View.Files[idx].Hunks) > 0 {
			return idx
		}
	}
	return -1
}

func (m *Model) gotoHunk(d int) {
	diff, ok := m.currentDiff()
	if !ok || len(diff.Hunks) == 0 {
		idx := m.fileWithHunks(m.State.FileCursor, d)
		if idx < 0 {
			return
		}
		m.State.FileCursor = idx
		if err := m.openPath(m.selectedPath()); err != nil {
			m.State.LoadError = err.Error()
			return
		}
		m.pendingSelection = false
		m.State.HunkCursor = 0
		diff, ok = m.currentDiff()
		if !ok || len(diff.Hunks) == 0 {
			return
		}
		m.State.LineCursor = maxInt(0, diff.Hunks[0].NewStart-1)
		m.State.CursorHeader = true
		return
	}
	next := m.State.HunkCursor + d
	if next >= 0 && next < len(diff.Hunks) {
		m.State.HunkCursor = next
		m.State.LineCursor = maxInt(0, diff.Hunks[next].NewStart-1)
		m.State.CursorHeader = true
		return
	}
	// Cross into the next/previous changed file with hunks.
	idx := m.fileWithHunks(m.State.FileCursor+d, d)
	if idx < 0 || idx == m.State.FileCursor {
		m.State.HunkCursor = clamp(m.State.HunkCursor+d, 0, len(diff.Hunks)-1)
		m.State.LineCursor = maxInt(0, diff.Hunks[m.State.HunkCursor].NewStart-1)
		m.State.CursorHeader = true
		return
	}
	m.State.FileCursor = idx
	if err := m.openPath(m.selectedPath()); err != nil {
		m.State.LoadError = err.Error()
		return
	}
	m.pendingSelection = false
	nd, ok := m.currentDiff()
	if !ok || len(nd.Hunks) == 0 {
		return
	}
	if d > 0 {
		m.State.HunkCursor = 0
	} else {
		m.State.HunkCursor = len(nd.Hunks) - 1
	}
	m.State.LineCursor = maxInt(0, nd.Hunks[m.State.HunkCursor].NewStart-1)
	m.State.CursorHeader = true
}

func (m *Model) View() string { return Render(m.State) }

func (m *Model) move(d int) {
	switch m.State.Focus {
	case PaneFiles:
		if len(m.State.View.Files) == 0 {
			return
		}
		m.State.FileCursor = clamp(m.State.FileCursor+d, 0, len(m.State.View.Files)-1)
		m.markSelection()
	case PaneContent:
		m.State.CursorHeader = false
		m.State.LineCursor = clamp(m.State.LineCursor+d, 0, maxInt(0, len(m.State.File.Lines)-1))
	case PaneQueue:
		if len(m.State.Comments) == 0 {
			return
		}
		m.State.QueueCursor = clamp(m.State.QueueCursor+d, 0, len(m.State.Comments)-1)
	}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (m *Model) selectedPath() string {
	if len(m.State.View.Files) == 0 {
		return ""
	}
	return m.State.View.Files[clamp(m.State.FileCursor, 0, len(m.State.View.Files)-1)].Path
}

func (m *Model) selectionTarget() (ref, side, key string) {
	path := m.selectedPath()
	ref, side = m.State.View.Refs.To, wire.SideNew
	if d, ok := findDiff(m.State.View, path); ok && d.Status == "deleted" {
		// Deleted paths have no new side; open the old side at the base ref.
		ref, side = m.State.View.Refs.From, wire.SideOld
	}
	return ref, side, ref + "\x00" + path + "\x00" + side
}

// markSelection records that the files-pane selection moved. The runner
// debounces the actual load so fast scrolling does not spawn a request per
// keystroke.
func (m *Model) markSelection() {
	if m.selectedPath() == "" {
		return
	}
	if m.State.File.Path == m.selectedPath() {
		m.pendingSelection = false
		return
	}
	m.pendingSelection = true
}

// SelectionPending reports whether a debounced load is still owed.
func (m *Model) SelectionPending() bool { return m.pendingSelection }

// LoadSelection loads the selected file, using the per (path, ref, side) cache.
func (m *Model) LoadSelection() {
	m.pendingSelection = false
	path := m.selectedPath()
	if path == "" {
		return
	}
	if err := m.openPath(path); err != nil {
		m.State.LoadError = err.Error()
		m.State.Message = ""
	}
}

func (m *Model) openPath(path string) error {
	ref, side, key := m.selectionTarget()
	if path != m.selectedPath() {
		ref, side = m.State.View.Refs.To, wire.SideNew
		if d, ok := findDiff(m.State.View, path); ok && d.Status == "deleted" {
			ref, side = m.State.View.Refs.From, wire.SideOld
		}
		key = ref + "\x00" + path + "\x00" + side
	}
	m.State.LoadError = ""
	if cached, ok := m.cache[key]; ok {
		m.State.File = cached
		m.State.LineCursor = 0
		m.State.CursorHeader = false
		m.State.Message = ""
		return nil
	}
	file, err := m.Service.OpenFile(ref, path, side)
	if err != nil {
		return err
	}
	m.State.File = file
	m.State.File.Side = side
	m.cache[key] = file
	m.State.LineCursor = 0
	m.State.CursorHeader = false
	if file.Binary {
		m.State.Message = "binary file: listed but not commentable"
	} else if file.TooLarge {
		m.State.Message = "file is larger than 1 MiB: not commentable"
	} else {
		m.State.Message = ""
	}
	return nil
}

// EditorTarget validates that the current file/line can be handed to the
// editor. Deleted, binary and oversized files are rejected in the footer.
func (m *Model) EditorTarget() (string, int, error) {
	if m.State.File.Path == "" {
		return "", 0, fmt.Errorf("open a file first")
	}
	if m.State.LoadError != "" {
		return "", 0, fmt.Errorf("file is not loaded: %s", m.State.LoadError)
	}
	if m.State.File.Binary {
		return "", 0, fmt.Errorf("binary file cannot be opened in the editor")
	}
	if m.State.File.TooLarge {
		return "", 0, fmt.Errorf("file larger than 1 MiB cannot be opened in the editor")
	}
	if d, ok := findDiff(m.State.View, m.State.File.Path); ok && d.Status == "deleted" {
		return "", 0, fmt.Errorf("deleted file does not exist at the current ref")
	}
	line := m.State.LineCursor + 1
	if line < 1 {
		line = 1
	}
	return m.State.File.Path, line, nil
}

func (m *Model) beginComment(scope string) error {
	if m.State.File.Path == "" {
		return fmt.Errorf("open a file first")
	}
	if m.State.File.Binary || m.State.File.TooLarge {
		return fmt.Errorf("this file is not commentable")
	}
	if scope != wire.ScopeFile && len(m.State.File.Lines) == 0 {
		return fmt.Errorf("file is empty")
	}
	m.commentScope = scope
	m.State.Editor = true
	m.State.EditorText = ""
	return nil
}

func (m *Model) commitEditor() error {
	scope := m.commentScope
	if scope == "" {
		scope = wire.ScopeLine
	}
	in := review.CommentInput{
		Path: m.State.File.Path, Side: m.State.File.Side,
		Scope: scope, SnapshotRef: m.State.View.Refs.To, Body: m.State.EditorText,
	}
	switch scope {
	case wire.ScopeFile:
		// A file comment has no line range and no hunk fingerprint.
	case wire.ScopeHunk:
		d, ok := m.currentDiff()
		if !ok || len(d.Hunks) == 0 || m.State.HunkCursor >= len(d.Hunks) {
			return fmt.Errorf("no hunk under the cursor")
		}
		h := d.Hunks[m.State.HunkCursor]
		in.HunkFingerprint = h.Fingerprint
		in.StartLine = h.NewStart
		in.EndLine = hunkEndLine(h)
	default:
		line := m.State.LineCursor + 1
		if line < 1 {
			line = 1
		}
		in.StartLine, in.EndLine = line, line
	}
	if _, err := m.Service.AddComment(in); err != nil {
		return err
	}
	m.reloadComments()
	return nil
}

func hunkEndLine(h wire.Hunk) int {
	end := h.NewStart
	for _, l := range h.Lines {
		if l.NewLine > end {
			end = l.NewLine
		}
	}
	return end
}

func (m *Model) reloadComments() {
	view, err := m.Service.OpenScope(m.State.Scope)
	if err != nil {
		m.State.Message = err.Error()
		return
	}
	sort.SliceStable(view.Files, func(i, j int) bool { return view.Files[i].Path < view.Files[j].Path })
	m.State.View = view
	m.State.Comments = view.Comments
	if m.State.QueueCursor >= len(m.State.Comments) {
		m.State.QueueCursor = maxInt(0, len(m.State.Comments)-1)
	}
}
