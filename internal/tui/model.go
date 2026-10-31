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
	LoadError   string
	HunkCursor  int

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
	case "home":
		if m.State.Focus == PaneContent {
			m.State.LineCursor = 0
		}
	case "end":
		if m.State.Focus == PaneContent {
			m.State.LineCursor = maxInt(0, len(m.State.File.Lines)-1)
		}
	case "enter":
		if m.State.Focus == PaneFiles {
			m.LoadSelection()
		}
	case "c":
		if err := m.beginComment(); err != nil {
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
	if file.Binary {
		m.State.Message = "binary file: listed but not commentable"
	} else if file.TooLarge {
		m.State.Message = "file is larger than 1 MiB: not commentable"
	} else {
		m.State.Message = ""
	}
	return nil
}

func (m *Model) beginComment() error {
	if m.State.File.Path == "" {
		return fmt.Errorf("open a file first")
	}
	if m.State.File.Binary || m.State.File.TooLarge {
		return fmt.Errorf("this file is not commentable")
	}
	if len(m.State.File.Lines) == 0 {
		return fmt.Errorf("file is empty")
	}
	m.State.Editor = true
	m.State.EditorText = ""
	return nil
}

func (m *Model) commitEditor() error {
	line := m.State.LineCursor + 1
	if line < 1 {
		line = 1
	}
	_, err := m.Service.AddComment(review.CommentInput{
		Path: m.State.File.Path, Side: wire.SideNew,
		StartLine: line, EndLine: line,
		SnapshotRef: m.State.View.Refs.To, Body: m.State.EditorText,
	})
	if err != nil {
		return err
	}
	m.reloadComments()
	return nil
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
