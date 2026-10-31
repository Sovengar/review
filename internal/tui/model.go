// Package tui is the cockpit: render and input only. It renders one State
// struct and reaches tree/file/comment content through review.Service. It must
// never import gitx, store or snapshot, and it never runs git itself.
package tui

import (
	"fmt"
	"strings"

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
}

func NewModel(svc Service, session, scope, handoffPath, delivery string) (*Model, error) {
	view, err := svc.OpenScope(scope)
	if err != nil {
		return nil, err
	}
	tree, err := svc.ListTree(view.Refs.To)
	if err != nil {
		return nil, err
	}
	m := &Model{
		Service:     svc,
		HandoffPath: handoffPath,
		Delivery:    delivery,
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
	} else if len(tree.Entries) > 0 {
		_ = m.openPath(tree.Entries[0].Path)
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
	case "enter":
		if m.State.Focus == PaneFiles {
			if p := m.selectedPath(); p != "" {
				if err := m.openPath(p); err != nil {
					m.State.Message = err.Error()
				}
			}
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
		if len(m.State.Tree.Entries) == 0 {
			return
		}
		m.State.FileCursor = clamp(m.State.FileCursor+d, 0, len(m.State.Tree.Entries)-1)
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
	if len(m.State.Tree.Entries) == 0 {
		return ""
	}
	return m.State.Tree.Entries[m.State.FileCursor].Path
}

func (m *Model) openPath(path string) error {
	file, err := m.Service.OpenFile(m.State.View.Refs.To, path, wire.SideNew)
	if err != nil {
		return err
	}
	m.State.File = file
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
	m.State.View = view
	m.State.Comments = view.Comments
	if m.State.QueueCursor >= len(m.State.Comments) {
		m.State.QueueCursor = maxInt(0, len(m.State.Comments)-1)
	}
}

// Render is a pure projection of State.
func Render(s State) string {
	var b strings.Builder
	fmt.Fprintf(&b, "review  scope=%s  session=%s\n", s.Scope, s.Session)
	fmt.Fprintf(&b, "%s -> %s\n\n", s.View.Refs.From, s.View.Refs.To)
	b.WriteString(renderScope(s))
	b.WriteString("\n")
	b.WriteString(renderFiles(s))
	b.WriteString("\n")
	b.WriteString(renderContent(s))
	b.WriteString("\n")
	b.WriteString(renderQueue(s))
	if s.Editor {
		fmt.Fprintf(&b, "\ncomment (%s:%d): %s\n", s.File.Path, s.LineCursor+1, s.EditorText)
	}
	if s.Message != "" {
		fmt.Fprintf(&b, "\n%s\n", s.Message)
	}
	b.WriteString("\nkeys: tab focus  j/k move  enter open  c comment  x delete  s send  q cancel\n")
	return b.String()
}

func paneTitle(name string, s State, pane Pane) string {
	if s.Focus == pane {
		return "[" + name + "]"
	}
	return name
}

func renderScope(s State) string {
	var b strings.Builder
	b.WriteString(paneTitle("scope", s, PaneScopes) + "\n")
	for _, scope := range []string{"turn", "session", "workspace"} {
		mark := "  "
		if scope == s.Scope {
			mark = "› "
		}
		b.WriteString(mark + scope + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func renderFiles(s State) string {
	var b strings.Builder
	b.WriteString(paneTitle("files", s, PaneFiles) + "\n")
	if len(s.Tree.Entries) == 0 {
		b.WriteString("(no files)\n")
	}
	changed := map[string]wire.FileDiff{}
	for _, f := range s.View.Files {
		changed[f.Path] = f
	}
	for i, e := range s.Tree.Entries {
		mark := "  "
		if i == s.FileCursor {
			mark = "› "
		}
		status := ""
		if f, ok := changed[e.Path]; ok {
			status = " [" + f.Status + "]"
		}
		kind := ""
		if e.Kind != "file" {
			kind = " <" + e.Kind + ">"
		}
		b.WriteString(fmt.Sprintf("%s%s%s%s\n", mark, e.Path, status, kind))
	}
	return strings.TrimRight(b.String(), "\n")
}

func renderContent(s State) string {
	var b strings.Builder
	b.WriteString(paneTitle("content", s, PaneContent) + "\n")
	if s.File.Path == "" {
		b.WriteString("select a file\n")
		return strings.TrimRight(b.String(), "\n")
	}
	if s.File.Binary {
		b.WriteString("binary file — content unavailable, comments disabled\n")
		return strings.TrimRight(b.String(), "\n")
	}
	if s.File.TooLarge {
		b.WriteString("file exceeds 1 MiB — content unavailable, comments disabled\n")
		return strings.TrimRight(b.String(), "\n")
	}
	diff, isDiff := findDiff(s.View, s.File.Path)
	if isDiff && len(diff.Hunks) > 0 {
		for _, h := range diff.Hunks {
			b.WriteString(h.Header + "\n")
			for _, l := range h.Lines {
				prefix := " "
				switch l.Kind {
				case "add":
					prefix = "+"
				case "del":
					prefix = "-"
				}
				b.WriteString(prefix + l.Text + "\n")
			}
		}
		return strings.TrimRight(b.String(), "\n")
	}
	for i, line := range s.File.Lines {
		mark := " "
		if i == s.LineCursor {
			mark = "›"
		}
		b.WriteString(fmt.Sprintf("%s%4d %s\n", mark, line.N, line.Text))
	}
	return strings.TrimRight(b.String(), "\n")
}

func findDiff(v wire.View, path string) (wire.FileDiff, bool) {
	for _, f := range v.Files {
		if f.Path == path {
			return f, true
		}
	}
	return wire.FileDiff{}, false
}

func renderQueue(s State) string {
	var b strings.Builder
	b.WriteString(paneTitle(fmt.Sprintf("queue (%d)", len(s.Comments)), s, PaneQueue) + "\n")
	if len(s.Comments) == 0 {
		b.WriteString("(no comments)\n")
		return strings.TrimRight(b.String(), "\n")
	}
	for i, c := range s.Comments {
		mark := "  "
		if i == s.QueueCursor {
			mark = "› "
		}
		b.WriteString(fmt.Sprintf("%s[%s] %s:%d-%d %s\n", mark, c.State, c.Path, c.StartLine, c.EndLine, c.Body))
	}
	return strings.TrimRight(b.String(), "\n")
}
