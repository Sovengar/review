// Package tui is the cockpit: render and input only. It renders one State
// struct and reaches tree/file/comment content through review.Service. It must
// never import gitx, store or snapshot, and it never runs git itself.
package tui

import (
	"fmt"
	"regexp"
	"sort"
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
	Scope        string
	Session      string
	View         wire.View
	Tree         wire.Tree
	File         wire.File
	Comments     []wire.Comment
	Focus        Pane
	FileCursor   int
	LineCursor   int
	QueueCursor  int
	Editor       bool
	EditorText   string
	Message      string
	LoadError    string
	HunkCursor   int
	CursorHeader bool

	// Width and Height are the terminal size the frame must fill exactly.
	Width  int
	Height int
	// Color is false under NO_COLOR or TERM=dumb; the frame stays aligned.
	Color bool

	// Hidden panes zero-value to visible, so a bare State renders everything.
	HiddenFiles   bool
	HiddenContent bool
	HiddenQueue   bool
	Layout        string
	// AgentReplies shows agent-authored comments in the diff pane. The
	// comments overlay ignores it, so a reply stays readable there.
	AgentReplies bool
	// OpenThread is the thread id whose replies the comments overlay lists
	// under their root. Empty means every thread is collapsed.
	OpenThread string

	// TaskID is the tsk task whose requirements the Tests overlay maps.
	TaskID        string
	Coverage      *wire.CoverageReport
	CoverageError string
	ShowCoverage  bool

	SearchEditing bool
	SearchActive  bool
	SearchQuery   string
	SearchInput   string
	SearchIndex   int

	// SubmenuOpen shows the key menu of the last c or v press. It lists the
	// keys behind that prefix, so one key never guesses the action.
	SubmenuOpen bool
	// SubmenuKind names the open menu: the comment menu c opens or the view
	// menu v opens. It is empty while SubmenuOpen is false.
	SubmenuKind string
	// Expanded is the comment shown full-body in a read-only overlay, or nil.
	Expanded *wire.Comment
	// FileCommentCursor walks the file-level comments of the open file, so x
	// can reach all of them and not only the first or the last.
	FileCommentCursor int
	// ExpandedGroup is the list the comment overlay browses: every comment that
	// shares the anchor of the one x opened.
	ExpandedGroup []wire.Comment
	// ExpandedCursor is the entry the overlay cursor sits on.
	ExpandedCursor int
	// ExpandedOpen records the entries whose body is unfolded.
	ExpandedOpen map[string]bool

	// PickerOpen shows the repository commit picker as a modal overlay.
	PickerOpen    bool
	PickerCommits []wire.Commit
	PickerCursor  int
	// PickerStart is the index of the marked oldest range endpoint, or -1
	// when no endpoint is marked (enter then reviews a single commit).
	PickerStart int

	// ScopeRev, ScopeFrom and ScopeTo are the selected commit endpoints shown
	// in the title. They are empty for turn, session and workingtree.
	ScopeRev  string
	ScopeFrom string
	ScopeTo   string
}

type KeyMsg struct{ Key string }

type Service interface {
	OpenScope(scope string) (wire.View, error)
	ListTree(ref string) (wire.Tree, error)
	OpenFile(ref, path, side string) (wire.File, error)
	AddComment(in review.CommentInput) (wire.Comment, error)
	DeleteComment(id string) error
	MarkSent(ids []string) error
	Coverage(scope, task string) (wire.CoverageReport, error)
}

// ScopeOpener is the optional capability to open a parameterised scope. A
// Service that only implements OpenScope keeps working for the three plain
// kinds.
type ScopeOpener interface {
	OpenScopeSpec(review.Scope) (wire.View, error)
}

// RepliesPrefs is the optional capability that remembers the agent-reply
// toggle across cockpit restarts. Without it the toggle starts hidden.
type RepliesPrefs interface {
	AgentRepliesPref() bool
	SaveAgentRepliesPref(on bool) error
}

// CommitLister is the optional capability behind the commit picker.
type CommitLister interface {
	ListCommits(limit int) ([]wire.Commit, error)
}

// pickerLimit bounds the commit picker so one screen stays cheap to load.
const pickerLimit = 200

type Model struct {
	State       State
	Service     Service
	HandoffPath string
	Delivery    string
	// Finish writes the handoff. It receives the scope the cockpit is on
	// now, which can differ from the requested one (see NewModelScope).
	Finish func(action string, sp review.Scope) error

	// keepOpen makes send a non-terminal action: the cockpit writes the
	// handoff, reloads the comments and stays on screen. The side-pane
	// variant of the Pi extension polls the handoff file, so the cockpit may
	// outlive one send.
	keepOpen bool
	// sent records that a send already happened, so a later quit writes no
	// second handoff (the extension consumed the first one).
	sent bool

	cache            map[string]wire.File
	pendingSelection bool
	commentScope     string
	commentNav       bool
	searchSaved      searchCursor
	scope            review.Scope
	// fallbackFrom is the turn or session kind whose empty view pushed the
	// cockpit to the working tree. A live update returns to it as soon as it
	// has content again.
	fallbackFrom string
	// liveTokens memoises the watched scope tokens, so a poll reloads only
	// when a snapshot or a turn boundary actually moved.
	liveTokens map[string]string
	// commentToken memoises the session comment state for the same poll.
	commentToken string
	commentSeen  bool
}

// Option customises a Model without growing the positional signature.
type Option func(*Model)

// WithTask names the tsk task behind the requirement coverage overlay.
func WithTask(id string) Option { return func(m *Model) { m.State.TaskID = id } }

// WithKeepOpen makes send keep the cockpit running. It is the side-pane mode:
// the handoff consumer polls the file, so the process does not have to exit.
func WithKeepOpen() Option { return func(m *Model) { m.keepOpen = true } }

func NewModel(svc Service, session, scope, handoffPath, delivery string, opts ...Option) (*Model, error) {
	return NewModelScope(svc, session, review.ScopeOf(scope), handoffPath, delivery, opts...)
}

// NewModelScope opens a parameterised scope (commit or commits included).
// A turn or session scope with nothing in it falls back to the working tree:
// an empty session is common (a new session has one snapshot), and a cockpit
// with no files cannot take a comment at all.
func NewModelScope(svc Service, session string, sp review.Scope, handoffPath, delivery string, opts ...Option) (*Model, error) {
	view, err := openScope(svc, sp)
	if err != nil {
		return nil, err
	}
	emptyScope, fellBack := "", false
	fallbackFrom := ""
	if len(view.Files) == 0 && (sp.Kind == review.ScopeTurn || sp.Kind == review.ScopeSession) {
		if wt, werr := openScope(svc, review.ScopeOf(review.ScopeWorkingTree)); werr == nil && len(wt.Files) > 0 {
			emptyScope, fellBack = sp.Kind, true
			fallbackFrom = sp.Kind
			sp, view = review.ScopeOf(review.ScopeWorkingTree), wt
		}
	}
	sort.SliceStable(view.Files, func(i, j int) bool { return view.Files[i].Path < view.Files[j].Path })
	tree, err := svc.ListTree(view.Refs.To)
	if err != nil {
		return nil, err
	}
	m := &Model{
		Service:      svc,
		HandoffPath:  handoffPath,
		Delivery:     delivery,
		cache:        make(map[string]wire.File),
		scope:        sp,
		fallbackFrom: fallbackFrom,
		State: State{
			Scope:       sp.Kind,
			Session:     session,
			View:        view,
			Tree:        tree,
			Comments:    view.Comments,
			Focus:       PaneFiles,
			HiddenQueue: true,
			PickerStart: -1,
			ScopeRev:    sp.Rev,
			ScopeFrom:   sp.From,
			ScopeTo:     sp.To,
		},
	}
	for _, opt := range opts {
		opt(m)
	}
	if len(view.Files) > 0 {
		_ = m.openPath(view.Files[0].Path)
	}
	// Restore the stored reply toggle before anything reads it.
	if prefs, ok := svc.(RepliesPrefs); ok && prefs.AgentRepliesPref() {
		m.State.AgentReplies = true
	}
	// openPath clears the footer, so the fallback note is set last.
	if fellBack {
		m.State.Message = emptyScope + " scope empty · showing working tree"
	}
	return m, nil
}

// openScope opens sp through the optional parameterised capability, falling
// back to a plain kind for services and fakes that predate commit scopes.
func openScope(svc Service, sp review.Scope) (wire.View, error) {
	if opener, ok := svc.(ScopeOpener); ok {
		return opener.OpenScopeSpec(sp)
	}
	return svc.OpenScope(sp.Kind)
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
	if m.State.PickerOpen {
		m.updatePicker(k)
		return false
	}
	if m.State.SubmenuOpen {
		if m.updateSubmenu(k) {
			return false
		}
		// A key outside the menu cancels it and keeps its normal meaning.
	}
	if m.State.Expanded != nil {
		if m.updateExpanded(k) {
			return false
		}
		// A key outside the overlay closes it and keeps its normal meaning.
	}
	if m.State.SearchEditing {
		m.updateSearchInput(k)
		return false
	}
	if k == "esc" {
		m.abort()
		return false
	}
	switch k {
	case "q":
		if m.keepOpen && m.sent {
			// The sent handoff was already consumed: quitting writes nothing,
			// so the poller never reports a cancel after a delivery.
			return true
		}
		if m.Finish != nil {
			if err := m.Finish(wire.ActionCancel, m.scope); err != nil {
				m.State.Message = err.Error()
				return false
			}
		}
		return true
	case "s":
		if m.Finish != nil {
			if err := m.Finish(wire.ActionSend, m.scope); err != nil {
				m.State.Message = err.Error()
				return false
			}
		}
		if !m.keepOpen {
			return true
		}
		m.sent = true
		m.reloadComments()
		m.State.Message = "sent; cockpit stays open, q closes it"
		return false
	case "tab":
		m.cycleScope()
	case "ctrl-c":
		m.openPicker()
	case "e":
		m.toggleExplorer()
	case "C":
		m.toggleComments()
	case "T":
		m.toggleCoverage()
	case "v":
		m.openViewSubmenu()
	case "space":
		m.toggleThread()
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
	case "J", "ctrl-down":
		m.gotoHunk(1)
	case "K", "ctrl-up":
		m.gotoHunk(-1)
	case "}":
		m.gotoFile(1)
	case "{":
		m.gotoFile(-1)
	case "enter":
		switch m.State.Focus {
		case PaneFiles:
			m.openSelectedFile()
		case PaneQueue:
			m.openQueuedComment()
		}
	case "c":
		// The explorer only holds files, so c has one honest meaning there.
		if m.State.Focus == PaneFiles {
			if err := m.beginComment(wire.ScopeFile); err != nil {
				m.State.Message = err.Error()
			}
			break
		}
		m.openSubmenu()
	case "/":
		m.startSearch()
	case "n":
		m.nextSearch(1)
	case "N":
		m.nextSearch(-1)
	case "]":
		m.gotoComment(1)
	case "[":
		m.gotoComment(-1)
	case "x", "delete":
		if m.State.Focus == PaneQueue && len(threadRoots(m.State)) > 0 {
			comments := threadRoots(m.State)
			idx := clamp(m.State.QueueCursor, 0, len(comments)-1)
			c := comments[idx]
			if err := m.Service.DeleteComment(c.ID); err != nil {
				m.State.Message = err.Error()
			} else {
				m.reloadComments()
			}
		}
	}
	return false
}

// The four values the v key cycles through. LayoutNone drops the diff and
// shows the whole file at the to ref; a deleted file keeps the diff because
// only its old side exists.
const (
	LayoutStacked = "stacked"
	LayoutSplit   = "split"
	LayoutNone    = "none"
	LayoutAuto    = "auto"
)

// cycleLayout moves stacked -> split -> none -> auto -> stacked. The layout is
// global to the run: it survives a file and a scope switch.
func (m *Model) cycleLayout() {
	switch m.State.Layout {
	case LayoutSplit:
		m.State.Layout = LayoutNone
	case LayoutNone:
		m.State.Layout = LayoutAuto
	case LayoutAuto:
		m.State.Layout = LayoutStacked
	default: // "", stacked, and the legacy unified value
		m.State.Layout = LayoutSplit
	}
	m.State.Message = "layout: " + layoutTitle(m.State.Layout)
}

func (m *Model) switchScope(sp review.Scope) {
	view, err := openScope(m.Service, sp)
	if err != nil {
		m.State.Message = err.Error()
		return
	}
	sort.SliceStable(view.Files, func(i, j int) bool { return view.Files[i].Path < view.Files[j].Path })
	tree, err := m.Service.ListTree(view.Refs.To)
	if err != nil {
		m.State.Message = err.Error()
		return
	}
	m.scope = sp
	m.fallbackFrom = ""
	m.liveTokens = nil
	m.State.Scope = sp.Kind
	m.State.ScopeRev = sp.Rev
	m.State.ScopeFrom = sp.From
	m.State.ScopeTo = sp.To
	m.State.SubmenuOpen = false
	m.State.SubmenuKind = ""
	m.State.Expanded = nil
	m.State.ExpandedGroup = nil
	m.State.ExpandedCursor = 0
	m.State.ExpandedOpen = nil
	m.State.PickerOpen = false
	m.State.PickerCommits = nil
	m.State.PickerStart = -1
	m.State.View = view
	m.State.Tree = tree
	m.State.Comments = view.Comments
	m.State.FileCursor = 0
	m.State.LineCursor = 0
	m.State.FileCommentCursor = 0
	m.State.HunkCursor = 0
	m.State.QueueCursor = 0
	m.State.CursorHeader = false
	m.State.LoadError = ""
	m.State.Message = ""
	m.cache = make(map[string]wire.File)
	m.pendingSelection = false
	m.State.SearchEditing = false
	m.State.SearchActive = false
	m.State.SearchQuery = ""
	m.State.SearchInput = ""
	m.State.SearchIndex = 0
	if len(view.Files) == 0 {
		m.State.File = wire.File{}
		return
	}
	if err := m.openPath(view.Files[0].Path); err != nil {
		m.State.LoadError = err.Error()
	}
}

// refreshScope re-opens the active scope against the newest refs, keeping the
// cursor on the same file and line while they still exist. It is the live mode
// of the side pane: a finished agent turn must appear without a keypress.
func (m *Model) refreshScope() {
	path := m.State.File.Path
	line := m.State.LineCursor
	focus := m.State.Focus
	m.switchScope(m.scope)
	if len(m.State.View.Files) == 0 && (m.scope.Kind == review.ScopeTurn || m.scope.Kind == review.ScopeSession) {
		kind := m.scope.Kind
		if wt, err := openScope(m.Service, review.ScopeOf(review.ScopeWorkingTree)); err == nil && len(wt.Files) > 0 {
			m.switchScope(review.ScopeOf(review.ScopeWorkingTree))
			m.fallbackFrom = kind
			m.State.Message = kind + " scope empty · showing working tree"
			return
		}
	}
	if len(m.State.View.Files) == 0 {
		m.State.Focus = focus
		return
	}
	for i, f := range m.State.View.Files {
		if f.Path != path {
			continue
		}
		m.State.FileCursor = i
		if err := m.openPath(path); err != nil {
			m.State.LoadError = err.Error()
		}
		if n := len(m.State.File.Lines); n > 0 {
			m.State.LineCursor = clamp(line, 0, n-1)
		}
		break
	}
	m.State.Focus = focus
}

// Follow re-reads the live scopes on one poll. It reloads the active turn or
// session scope when its token moved and returns from the working-tree
// fallback once the empty kind has files again. It returns true when the frame
// changed.
func (m *Model) Follow() bool {
	if m.State.Editor || m.State.SearchEditing || m.State.PickerOpen {
		return false
	}
	changed := m.followScope()
	// An agent reply can arrive from another process (the agent itself, a
	// script, another pane). Comments ride the same poll so the note shows up
	// without a keypress.
	if watcher, ok := m.Service.(CommentWatcher); ok {
		token := watcher.CommentsToken()
		if m.commentSeen && token != m.commentToken {
			m.reloadComments()
			changed = true
		}
		m.commentSeen, m.commentToken = true, token
	}
	return changed
}

// followScope reloads the active scope when a snapshot or the turn boundary
// moved, and returns from the working-tree fallback once its kind has files.
func (m *Model) followScope() bool {
	watcher, ok := m.Service.(ScopeWatcher)
	if !ok {
		return false
	}
	kinds := []string{review.ScopeTurn, review.ScopeSession}
	tokens := make(map[string]string, len(kinds))
	for _, kind := range kinds {
		tokens[kind] = watcher.ScopeToken(review.ScopeOf(kind))
	}
	previous := m.liveTokens
	m.liveTokens = tokens
	if previous == nil {
		return false
	}
	active := m.State.Scope
	if active == review.ScopeTurn || active == review.ScopeSession {
		if tokens[active] == "" || tokens[active] == previous[active] {
			return false
		}
		m.refreshScope()
		if m.fallbackFrom == "" {
			// refreshScope keeps the fallback note when the turn went empty.
			m.State.Message = active + " updated"
		}
		return true
	}
	kind := m.fallbackFrom
	if kind == "" || active != review.ScopeWorkingTree || tokens[kind] == "" || tokens[kind] == previous[kind] {
		return false
	}
	view, err := openScope(m.Service, review.ScopeOf(kind))
	if err != nil || len(view.Files) == 0 {
		return false
	}
	m.switchScope(review.ScopeOf(kind))
	m.State.Message = kind + " updated"
	return true
}

func (m *Model) cycleScope() {
	order := []string{review.ScopeTurn, review.ScopeSession, review.ScopeWorkingTree}
	next := 0
	for i, scope := range order {
		if m.State.Scope == scope {
			next = (i + 1) % len(order)
			break
		}
	}
	m.switchScope(review.ScopeOf(order[next]))
}

// openPicker loads the repository history into the modal picker. It is a
// no-op with a footer message when the service cannot list commits.
func (m *Model) openPicker() {
	lister, ok := m.Service.(CommitLister)
	if !ok {
		m.State.Message = "commit picker unavailable"
		return
	}
	commits, err := lister.ListCommits(pickerLimit)
	if err != nil {
		m.State.Message = err.Error()
		return
	}
	if len(commits) == 0 {
		m.State.Message = "no commits in this repository"
		return
	}
	m.State.PickerOpen = true
	m.State.PickerCommits = commits
	m.State.PickerCursor = 0
	m.State.PickerStart = -1
	m.State.Message = ""
}

// updatePicker handles the modal picker keys. Every key is consumed so the
// underlying panes never move while the overlay is open.
func (m *Model) updatePicker(k string) {
	n := len(m.State.PickerCommits)
	switch k {
	case "esc", "q", "ctrl-c":
		m.State.PickerOpen = false
		m.State.PickerCommits = nil
		m.State.PickerStart = -1
		m.State.Message = ""
	case "j", "down":
		m.State.PickerCursor = clamp(m.State.PickerCursor+1, 0, maxInt(0, n-1))
	case "k", "up":
		m.State.PickerCursor = clamp(m.State.PickerCursor-1, 0, maxInt(0, n-1))
	case "home", "g":
		m.State.PickerCursor = 0
	case "end", "G":
		m.State.PickerCursor = maxInt(0, n-1)
	case " ":
		if m.State.PickerStart == m.State.PickerCursor {
			m.State.PickerStart = -1
			m.State.Message = ""
			return
		}
		if m.State.PickerStart < 0 {
			m.State.PickerStart = m.State.PickerCursor
			m.State.Message = "range start marked; move and press enter"
			return
		}
		// A second space on another commit keeps the older mark as the start.
		m.State.Message = "range start already marked; press enter to review"
	case "enter":
		m.selectPickedCommit()
	}
}

// selectPickedCommit reviews the commit under the cursor, or the inclusive
// range between the marked endpoint and the cursor.
func (m *Model) selectPickedCommit() {
	commits := m.State.PickerCommits
	if len(commits) == 0 {
		return
	}
	cur := clamp(m.State.PickerCursor, 0, len(commits)-1)
	if m.State.PickerStart < 0 {
		commit := commits[cur]
		m.State.PickerOpen = false
		m.State.PickerCommits = nil
		m.switchScope(review.Scope{Kind: review.ScopeCommit, Rev: commit.Hash})
		return
	}
	start := clamp(m.State.PickerStart, 0, len(commits)-1)
	// The list is newest first, so the higher index is the older endpoint.
	oldest, newest := commits[maxInt(start, cur)], commits[minInt(start, cur)]
	m.State.PickerOpen = false
	m.State.PickerCommits = nil
	m.switchScope(review.Scope{Kind: review.ScopeCommits, From: oldest.Hash, To: newest.Hash})
}

// openSelectedFile collapses the explorer and gives the diff pane the focus.
func (m *Model) openSelectedFile() {
	if m.selectedPath() == "" {
		return
	}
	m.LoadSelection()
	m.State.HiddenFiles = true
	m.State.HiddenContent = false
	m.State.Focus = PaneContent
}

// toggleExplorer expands the explorer from the diff pane and focuses it, or
// collapses it when the explorer already owns the focus.
func (m *Model) toggleExplorer() {
	if m.State.Focus != PaneFiles {
		m.State.HiddenFiles = false
		m.State.HiddenContent = false
		m.State.Focus = PaneFiles
		return
	}
	m.State.HiddenFiles = true
	m.State.HiddenContent = false
	m.State.Focus = PaneContent
}

// toggleCoverage shows or hides the requirement coverage overlay. It loads the
// matrix on first use and never takes the diff pane away.
func (m *Model) toggleCoverage() {
	if m.State.ShowCoverage {
		m.State.ShowCoverage = false
		return
	}
	m.State.ShowCoverage = true
	if m.State.Coverage != nil {
		return
	}
	if m.State.TaskID == "" {
		m.State.CoverageError = "no task: start review with --task <id>"
		return
	}
	rep, err := m.Service.Coverage(m.State.Scope, m.State.TaskID)
	if err != nil {
		m.State.CoverageError = err.Error()
		return
	}
	m.State.Coverage = &rep
	m.State.CoverageError = ""
}

// submenuEntry is one row of a key submenu.
type submenuEntry struct {
	key  string
	desc string
}

// The two menus a key prefix opens. c is the comment menu and v the view menu.
const (
	SubmenuComment = "comment"
	SubmenuView    = "view"
)

// commentSubmenuEntries lists the actions behind c. It is the single source of
// the rendered menu and of the keys updateSubmenu accepts.
func commentSubmenuEntries() []submenuEntry {
	return []submenuEntry{
		{"c", "line/hunk"},
		{"f", "file"},
		{"x", "expand"},
		{"esc", "cancel"},
	}
}

// viewSubmenuEntries lists the actions behind v.
func viewSubmenuEntries() []submenuEntry {
	return []submenuEntry{
		{"v", "layout config"},
		{"r", "reply visibility"},
		{"esc", "cancel"},
	}
}

// submenuEntriesOf returns the entries of the open menu kind.
func submenuEntriesOf(kind string) []submenuEntry {
	if kind == SubmenuView {
		return viewSubmenuEntries()
	}
	return commentSubmenuEntries()
}

// openSubmenu opens the comment menu instead of starting a comment directly:
// c never guesses the scope, the menu names it.
func (m *Model) openSubmenu() {
	if m.State.File.Path == "" {
		m.State.Message = "open a file first"
		return
	}
	m.State.SubmenuOpen = true
	m.State.SubmenuKind = SubmenuComment
	m.State.Message = ""
}

// openViewSubmenu opens the view menu: v never guesses whether the reviewer
// wants the layout or the reply visibility.
func (m *Model) openViewSubmenu() {
	m.State.SubmenuOpen = true
	m.State.SubmenuKind = SubmenuView
	m.State.Message = ""
}

// toggleReplies shows or hides the agent-authored comments and saves the
// choice, so the next open starts the same way.
func (m *Model) toggleReplies() {
	m.State.AgentReplies = !m.State.AgentReplies
	if prefs, ok := m.Service.(RepliesPrefs); ok {
		_ = prefs.SaveAgentRepliesPref(m.State.AgentReplies)
	}
	if m.State.AgentReplies {
		m.State.Message = "agent replies: shown"
	} else {
		m.State.Message = "agent replies: hidden"
	}
	m.clampQueueCursor()
}

// updateSubmenu handles one key while the menu is open. It reports whether the
// key belonged to the menu; a key outside it cancels the menu and keeps its
// normal meaning, so the cockpit never waits for a second keystroke.
func (m *Model) updateSubmenu(k string) bool {
	kind := m.State.SubmenuKind
	m.State.SubmenuOpen = false
	m.State.SubmenuKind = ""
	if k == "esc" {
		m.State.Message = ""
		return true
	}
	if kind == SubmenuView {
		switch k {
		case "v":
			m.cycleLayout()
		case "r":
			m.toggleReplies()
		default:
			return false
		}
		return true
	}
	switch k {
	case "c":
		scope := wire.ScopeLine
		if m.State.Focus == PaneContent && m.State.CursorHeader {
			scope = wire.ScopeHunk
		}
		if err := m.beginComment(scope); err != nil {
			m.State.Message = err.Error()
		}
	case "f":
		if err := m.beginComment(wire.ScopeFile); err != nil {
			m.State.Message = err.Error()
		}
	case "x":
		m.expandComment()
	default:
		return false
	}
	return true
}

// toggleThread expands the conversation under the selected root in the
// comments overlay. Replies are read there, never as navigation stops.
func (m *Model) toggleThread() {
	if m.State.Focus != PaneQueue {
		return
	}
	roots := threadRoots(m.State)
	if len(roots) == 0 {
		m.State.Message = "no comments"
		return
	}
	root := roots[clamp(m.State.QueueCursor, 0, len(roots)-1)]
	if m.State.OpenThread == root.ID {
		m.State.OpenThread = ""
		m.State.Message = "thread collapsed"
		return
	}
	m.State.OpenThread = root.ID
	m.State.Message = fmt.Sprintf("thread open · %d replies", len(repliesUnder(m.State.Comments, root.ID)))
}

// expandComment opens the comment under the cursor in a read-only overlay.
// The queue cursor wins; otherwise the comment anchored to the current line,
// hunk or file is used.
func (m *Model) expandComment() {
	c, ok := m.commentAtCursor()
	if !ok {
		m.State.Message = "no comment under the cursor"
		return
	}
	group := anchorGroup(m.State, c)
	cursor := 0
	for i, g := range group {
		if g.ID == c.ID {
			cursor = i
			break
		}
	}
	m.State.Expanded = &c
	m.State.ExpandedGroup = group
	m.State.ExpandedCursor = cursor
	m.State.ExpandedOpen = map[string]bool{}
	if len(group) == 1 {
		// A single anchor is one conversation: show it whole.
		m.State.ExpandedOpen[c.ID] = true
	} else {
		m.State.ExpandedOpen[group[cursor].ID] = true
	}
	m.State.Message = ""
}

// anchorGroup returns every root comment that shares the anchor of c. A file
// carries several file-level comments, and a line or a hunk can carry more than
// one, so the overlay browses them instead of showing a single body.
func anchorGroup(s State, c wire.Comment) []wire.Comment {
	var out []wire.Comment
	switch commentScope(c) {
	case wire.ScopeFile:
		out = fileComments(s, c.Path)
	case wire.ScopeHunk:
		for _, r := range threadRoots(s) {
			if r.Path == c.Path && commentScope(r) == wire.ScopeHunk && r.HunkFingerprint == c.HunkFingerprint {
				out = append(out, r)
			}
		}
	case wire.ScopeLine:
		for _, r := range threadRoots(s) {
			if r.Path == c.Path && commentScope(r) == wire.ScopeLine && r.StartLine == c.StartLine {
				out = append(out, r)
			}
		}
	}
	if len(out) == 0 {
		return []wire.Comment{c}
	}
	return out
}

// updateExpanded handles one key while the comment overlay is open. It reports
// whether the key belonged to the overlay.
func (m *Model) updateExpanded(k string) bool {
	last := maxInt(0, len(m.State.ExpandedGroup)-1)
	switch k {
	case "esc":
		m.closeExpanded()
	case "j", "down":
		m.State.ExpandedCursor = clamp(m.State.ExpandedCursor+1, 0, last)
	case "k", "up":
		m.State.ExpandedCursor = clamp(m.State.ExpandedCursor-1, 0, last)
	case " ", "enter":
		m.toggleExpanded()
	default:
		m.closeExpanded()
		return false
	}
	m.State.Message = ""
	return true
}

// toggleExpanded folds or unfolds the entry under the overlay cursor.
func (m *Model) toggleExpanded() {
	if len(m.State.ExpandedGroup) == 0 {
		return
	}
	if m.State.ExpandedOpen == nil {
		m.State.ExpandedOpen = map[string]bool{}
	}
	c := m.State.ExpandedGroup[clamp(m.State.ExpandedCursor, 0, len(m.State.ExpandedGroup)-1)]
	if m.State.ExpandedOpen[c.ID] {
		delete(m.State.ExpandedOpen, c.ID)
		return
	}
	m.State.ExpandedOpen[c.ID] = true
}

// closeExpanded drops the overlay and everything it remembered.
func (m *Model) closeExpanded() {
	m.State.Expanded = nil
	m.State.ExpandedGroup = nil
	m.State.ExpandedCursor = 0
	m.State.ExpandedOpen = nil
	m.State.Message = ""
}

// commentAtCursor resolves the comment the expanded view shows.
func (m *Model) commentAtCursor() (wire.Comment, bool) {
	if m.State.Focus == PaneQueue {
		comments := threadRoots(m.State)
		if len(comments) == 0 {
			return wire.Comment{}, false
		}
		return comments[clamp(m.State.QueueCursor, 0, len(comments)-1)], true
	}
	path := m.State.File.Path
	if path == "" {
		return wire.Comment{}, false
	}
	line := m.State.LineCursor + 1
	hunk := ""
	if d, ok := m.currentDiff(); ok && m.State.HunkCursor < len(d.Hunks) {
		hunk = d.Hunks[m.State.HunkCursor].Fingerprint
	}
	var fileComment wire.Comment
	haveFile := false
	for _, c := range threadRoots(m.State) {
		if c.Path != path {
			continue
		}
		switch commentScope(c) {
		case wire.ScopeLine:
			if c.StartLine == line {
				return c, true
			}
		case wire.ScopeHunk:
			if m.State.CursorHeader && hunk != "" && c.HunkFingerprint == hunk {
				return c, true
			}
		case wire.ScopeFile:
			fileComment, haveFile = c, true
		}
	}
	if haveFile {
		// A file can carry several comments: walk them instead of always
		// resolving to the last one.
		list := fileComments(m.State, path)
		if len(list) > 0 {
			fileComment = list[clamp(m.State.FileCommentCursor, 0, len(list)-1)]
		}
	}
	return fileComment, haveFile
}

func (m *Model) toggleComments() {
	if m.State.HiddenQueue {
		m.State.HiddenQueue = false
		m.State.Focus = PaneQueue
		m.clampQueueCursor()
		return
	}
	m.State.HiddenQueue = true
	if m.State.Focus == PaneQueue {
		m.focusVisiblePane()
	}
}

func (m *Model) focusVisiblePane() {
	if !m.State.HiddenContent {
		m.State.Focus = PaneContent
		return
	}
	if !m.State.HiddenFiles {
		m.State.Focus = PaneFiles
		return
	}
	m.State.HiddenContent = false
	m.State.Focus = PaneContent
}

// isAgentComment reports whether the agent wrote this comment or reply.
func isAgentComment(c wire.Comment) bool { return c.Author == wire.AuthorAgent }

// isReply reports whether the comment answers another comment.
func isReply(c wire.Comment) bool { return c.ParentID != "" }

// commentVisible reports whether the diff pane shows this comment. The
// comments overlay ignores the toggle, so a hidden reply stays readable there.
func commentVisible(s State, c wire.Comment) bool {
	return s.AgentReplies || !isAgentComment(c)
}

// visibleComments returns the comments the diff pane shows, in stored order. A
// reply whose thread is hidden is hidden too, so a visible reply never dangles
// without the comment it answers.
func visibleComments(s State) []wire.Comment {
	known := make(map[string]wire.Comment, len(s.Comments))
	for _, c := range s.Comments {
		if c.ID != "" {
			known[c.ID] = c
		}
	}
	memo := make(map[string]bool, len(s.Comments))
	var visible func(c wire.Comment, depth int) bool
	visible = func(c wire.Comment, depth int) bool {
		if c.ID != "" {
			if v, ok := memo[c.ID]; ok {
				return v
			}
		}
		allow := commentVisible(s, c)
		if allow && isReply(c) {
			if parent, ok := known[c.ParentID]; ok {
				allow = depth < 32 && visible(parent, depth+1)
			}
		}
		if c.ID != "" {
			memo[c.ID] = allow
		}
		return allow
	}
	out := make([]wire.Comment, 0, len(s.Comments))
	for _, c := range s.Comments {
		if visible(c, 0) {
			out = append(out, c)
		}
	}
	return out
}

// repliesUnder returns every reply below root, depth first, in stored order.
// The caller chooses the visibility by the slice it passes in.
func repliesUnder(comments []wire.Comment, rootID string) []wire.Comment {
	var out []wire.Comment
	if rootID == "" {
		return out
	}
	seen := map[string]bool{rootID: true}
	frontier := []string{rootID}
	for len(frontier) > 0 {
		id := frontier[0]
		frontier = frontier[1:]
		for _, c := range comments {
			if c.ParentID != id || c.ID == "" || seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			out = append(out, c)
			frontier = append(frontier, c.ID)
		}
	}
	return out
}

// threadRoots returns the visible comments that open a thread, in their
// original order. Navigation walks these: a reply is never a stop of its own,
// it is read inside the thread it answers.
func threadRoots(s State) []wire.Comment {
	visible := visibleComments(s)
	known := make(map[string]bool, len(visible))
	for _, c := range visible {
		known[c.ID] = true
	}
	roots := make([]wire.Comment, 0, len(visible))
	for _, c := range visible {
		if isReply(c) && known[c.ParentID] {
			continue
		}
		roots = append(roots, c)
	}
	return roots
}

func (m *Model) clampQueueCursor() {
	n := len(threadRoots(m.State))
	if n == 0 {
		m.State.QueueCursor = 0
		return
	}
	if m.State.QueueCursor >= n {
		m.State.QueueCursor = n - 1
	}
}

func (m *Model) gotoComment(d int) {
	comments := threadRoots(m.State)
	n := len(comments)
	if n == 0 {
		m.State.Message = "no comments"
		return
	}
	next := 0
	if d < 0 {
		next = n - 1
	}
	// When the queue cursor already points at a comment, continue from it.
	if m.State.QueueCursor >= 0 && m.State.QueueCursor < n && m.commentNav {
		next = ((m.State.QueueCursor+d)%n + n) % n
	}
	m.commentNav = true
	m.jumpToComment(next)
}

// openQueuedComment is the enter action of the comments queue: it takes the
// cursor to the file and line of the comment it points at, closes the overlay
// and gives the diff the focus back, so the code is readable.
func (m *Model) openQueuedComment() {
	comments := threadRoots(m.State)
	if len(comments) == 0 {
		m.State.Message = "no comments"
		return
	}
	m.commentNav = true
	m.jumpToComment(clamp(m.State.QueueCursor, 0, len(comments)-1))
	m.State.HiddenQueue = true
	m.State.HiddenContent = false
	m.State.Focus = PaneContent
}

// abort is the esc action: it closes the topmost open surface, then steps back
// to the diff pane. Only q quits, so esc never ends the cockpit.
func (m *Model) abort() {
	switch {
	case m.State.SubmenuOpen:
		m.State.SubmenuOpen = false
		m.State.SubmenuKind = ""
		m.State.Message = ""
	case m.State.SearchActive:
		m.clearSearch(true)
	case m.State.ShowCoverage:
		m.State.ShowCoverage = false
		m.State.Message = ""
	case !m.State.HiddenQueue:
		m.State.HiddenQueue = true
		if m.State.Focus == PaneQueue {
			m.focusVisiblePane()
		}
		m.State.Message = ""
	case m.State.Focus == PaneFiles:
		m.State.HiddenFiles = true
		m.State.HiddenContent = false
		m.State.Focus = PaneContent
		m.State.Message = ""
	default:
		m.State.Message = "nothing to abort · q quits"
	}
}

// jumpToComment moves the cursor to the comment at index next of the queue
// order, keeps the queue cursor on it and reports the position.
func (m *Model) jumpToComment(next int) {
	comments := threadRoots(m.State)
	n := len(comments)
	if n == 0 {
		m.State.Message = "no comments"
		return
	}
	next = clamp(next, 0, n-1)
	m.State.QueueCursor = next
	c := comments[next]
	for i, f := range m.State.View.Files {
		if f.Path != c.Path {
			continue
		}
		m.State.FileCursor = i
		if err := m.openPath(c.Path); err != nil {
			m.State.Message = fmt.Sprintf("comment %d/%d: %s", next+1, n, err.Error())
			return
		}
		m.pendingSelection = false
		break
	}
	scope := commentScope(c)
	m.State.CursorHeader = scope == wire.ScopeHunk
	m.State.HunkCursor = 0
	if scope == wire.ScopeHunk {
		if diff, ok := findDiff(m.State.View, c.Path); ok {
			for i, h := range diff.Hunks {
				if h.Fingerprint == c.HunkFingerprint {
					m.State.HunkCursor = i
					break
				}
			}
		}
	}
	line := c.StartLine - 1
	if scope == wire.ScopeFile || line < 0 {
		line = 0
	}
	m.State.LineCursor = clamp(line, 0, maxInt(0, len(m.State.File.Lines)-1))
	m.State.Message = fmt.Sprintf("comment %d/%d", next+1, n)
}

type searchMatch struct {
	file, hunk int
	line       int
	side       string
	text       string
	start, end int
	ordinal    int
}

// searchRanges returns match offsets for a Go regexp, falling back to a literal
// substring when the pattern is not a valid regular expression.
func searchRanges(text, query string) ([][2]int, bool) {
	if query == "" {
		return nil, false
	}
	re, err := regexp.Compile(query)
	invalid := err != nil
	var out [][2]int
	if err == nil {
		for _, m := range re.FindAllStringIndex(text, -1) {
			if m[0] != m[1] {
				out = append(out, [2]int{m[0], m[1]})
			}
		}
		return out, false
	}
	for from := 0; from <= len(text); {
		i := strings.Index(text[from:], query)
		if i < 0 {
			break
		}
		start := from + i
		out = append(out, [2]int{start, start + len(query)})
		from = start + len(query)
	}
	return out, invalid
}

func buildSearchMatches(view wire.View, query string) ([]searchMatch, bool) {
	var out []searchMatch
	invalid := false
	for fi, f := range view.Files {
		for hi, h := range f.Hunks {
			for _, l := range h.Lines {
				line, side := l.NewLine, wire.SideNew
				if l.Kind == "del" {
					line, side = l.OldLine, wire.SideOld
				}
				if line <= 0 {
					continue
				}
				text := strings.ReplaceAll(l.Text, "\t", "    ")
				ranges, bad := searchRanges(text, query)
				invalid = invalid || bad
				for _, r := range ranges {
					out = append(out, searchMatch{file: fi, hunk: hi, line: line, side: side, text: text, start: r[0], end: r[1], ordinal: len(out)})
				}
			}
		}
	}
	return out, invalid
}

func (m *Model) startSearch() {
	m.searchSaved = searchCursor{file: m.State.FileCursor, line: m.State.LineCursor, hunk: m.State.HunkCursor, header: m.State.CursorHeader}
	m.State.SearchEditing = true
	m.State.SearchActive = false
	m.State.SearchQuery = ""
	m.State.SearchInput = ""
	m.State.Message = ""
}

type searchCursor struct {
	file, line, hunk int
	header           bool
}

func (m *Model) updateSearchInput(k string) {
	switch k {
	case "esc", "ctrl-c":
		m.clearSearch(true)
	case "enter":
		m.finishSearch()
	case "backspace":
		r := []rune(m.State.SearchInput)
		if len(r) > 0 {
			m.State.SearchInput = string(r[:len(r)-1])
		}
	default:
		if len([]rune(k)) == 1 && k >= " " {
			m.State.SearchInput += k
		}
	}
}

func (m *Model) clearSearch(restore bool) {
	m.State.SearchEditing = false
	m.State.SearchActive = false
	m.State.SearchQuery = ""
	m.State.SearchInput = ""
	m.State.SearchIndex = 0
	m.State.Message = ""
	if restore {
		m.State.FileCursor = m.searchSaved.file
		if path := m.selectedPath(); path != "" {
			_ = m.openPath(path)
			m.pendingSelection = false
		}
		m.State.LineCursor = m.searchSaved.line
		m.State.HunkCursor = m.searchSaved.hunk
		m.State.CursorHeader = m.searchSaved.header
		m.State.Message = ""
	}
}

func (m *Model) finishSearch() {
	query := m.State.SearchInput
	if query == "" {
		m.State.Message = "empty search"
		return
	}
	m.State.SearchEditing = false
	m.State.SearchActive = true
	m.State.SearchQuery = query
	matches, invalid := buildSearchMatches(m.State.View, query)
	hint := ""
	if invalid {
		hint = " (invalid regex; searched literally)"
	}
	if len(matches) == 0 {
		m.State.Message = "no match" + hint
		return
	}
	m.State.SearchIndex = 0
	m.jumpToSearchMatch(matches[0])
	m.State.Message = fmt.Sprintf("match 1/%d%s", len(matches), hint)
}

func (m *Model) nextSearch(d int) {
	if !m.State.SearchActive || m.State.SearchQuery == "" {
		m.State.Message = "press / to search"
		return
	}
	matches, invalid := buildSearchMatches(m.State.View, m.State.SearchQuery)
	hint := ""
	if invalid {
		hint = " (invalid regex; searched literally)"
	}
	if len(matches) == 0 {
		m.State.Message = "no match" + hint
		return
	}
	m.State.SearchIndex = ((m.State.SearchIndex+d)%len(matches) + len(matches)) % len(matches)
	m.jumpToSearchMatch(matches[m.State.SearchIndex])
	m.State.Message = fmt.Sprintf("match %d/%d%s", m.State.SearchIndex+1, len(matches), hint)
}

func (m *Model) jumpToSearchMatch(match searchMatch) {
	for i, f := range m.State.View.Files {
		if i != match.file {
			continue
		}
		m.State.FileCursor = i
		if err := m.openPath(f.Path); err != nil {
			m.State.Message = err.Error()
			return
		}
		m.pendingSelection = false
		break
	}
	m.State.HunkCursor = match.hunk
	m.State.CursorHeader = false
	m.State.LineCursor = maxInt(0, match.line-1)
}

func (m *Model) currentDiff() (wire.FileDiff, bool) {
	return findDiff(m.State.View, m.State.File.Path)
}

func (m *Model) gotoFile(d int) {
	n := len(m.State.View.Files)
	if n == 0 {
		return
	}
	if n == 1 {
		m.State.Message = "only one changed file"
		return
	}
	order := fileRowOrder(m.State)
	pos := rowPos(order, m.State.FileCursor)
	if pos < 0 {
		m.State.FileCursor = ((m.State.FileCursor+d)%n + n) % n
	} else {
		m.State.FileCursor = order[((pos+d)%len(order)+len(order))%len(order)]
	}
	if err := m.openPath(m.selectedPath()); err != nil {
		m.State.LoadError = err.Error()
		return
	}
	m.pendingSelection = false
	m.State.HunkCursor = 0
	m.State.CursorHeader = false
}

type hunkPos struct{ file, hunk int }

// hunkPositions is the reading-order list of every hunk in every file. Hunk
// navigation is a single index into it, so a full cycle visits each hunk
// exactly once and wraps across file boundaries.
func (m *Model) hunkPositions() []hunkPos {
	var out []hunkPos
	for fi, f := range m.State.View.Files {
		for hi := range f.Hunks {
			out = append(out, hunkPos{file: fi, hunk: hi})
		}
	}
	return out
}

func (m *Model) currentHunkIndex(positions []hunkPos) int {
	for i, p := range positions {
		if p.file == m.State.FileCursor && p.hunk == m.State.HunkCursor {
			return i
		}
	}
	return -1
}

func (m *Model) gotoHunk(d int) {
	positions := m.hunkPositions()
	if len(positions) == 0 {
		m.State.Message = "no hunks in this scope"
		return
	}
	cur := m.currentHunkIndex(positions)
	next := 0
	if cur >= 0 {
		next = ((cur+d)%len(positions) + len(positions)) % len(positions)
	} else if d < 0 {
		next = len(positions) - 1
	}
	p := positions[next]
	if p.file != m.State.FileCursor {
		m.State.FileCursor = p.file
		if err := m.openPath(m.selectedPath()); err != nil {
			m.State.LoadError = err.Error()
			return
		}
		m.pendingSelection = false
	}
	m.State.HunkCursor = p.hunk
	h := m.State.View.Files[p.file].Hunks[p.hunk]
	m.State.LineCursor = maxInt(0, h.NewStart-1)
	m.State.CursorHeader = true
	m.State.Message = ""
}

func (m *Model) View() string { return Render(m.State) }

func (m *Model) move(d int) {
	switch m.State.Focus {
	case PaneFiles:
		if len(m.State.View.Files) == 0 {
			return
		}
		order := fileRowOrder(m.State)
		pos := rowPos(order, m.State.FileCursor)
		if pos < 0 {
			m.State.FileCursor = clamp(m.State.FileCursor+d, 0, len(m.State.View.Files)-1)
		} else {
			m.State.FileCursor = order[clamp(pos+d, 0, len(order)-1)]
		}
		m.markSelection()
	case PaneContent:
		m.State.CursorHeader = false
		m.State.LineCursor = clamp(m.State.LineCursor+d, 0, maxInt(0, len(m.State.File.Lines)-1))
	case PaneQueue:
		if n := len(threadRoots(m.State)); n > 0 {
			m.State.QueueCursor = clamp(m.State.QueueCursor+d, 0, n-1)
		}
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
	m.State.FileCommentCursor = 0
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
	// A deleted file only exists on the old side, so its comment anchors to the
	// from ref; the to ref would reject the path as missing.
	ref := m.State.View.Refs.To
	if m.State.File.Side == wire.SideOld {
		ref = m.State.View.Refs.From
	}
	in := review.CommentInput{
		Path: m.State.File.Path, Side: m.State.File.Side,
		Scope: scope, SnapshotRef: ref, Body: m.State.EditorText,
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
	view, err := openScope(m.Service, m.scope)
	if err != nil {
		m.State.Message = err.Error()
		return
	}
	sort.SliceStable(view.Files, func(i, j int) bool { return view.Files[i].Path < view.Files[j].Path })
	m.State.View = view
	m.State.Comments = view.Comments
	m.clampQueueCursor()
}
