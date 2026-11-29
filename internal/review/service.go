// Package review implements the non-interactive use-cases behind every client.
// It composes gitx, snapshot, store, anchor and bundle; none of those packages
// import review.
package review

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"reviewcli.dev/review/internal/anchor"
	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/snapshot"
	"reviewcli.dev/review/internal/store"
	"reviewcli.dev/review/internal/wire"
)

type Service struct {
	Repo      *gitx.Repo
	Snapshots *snapshot.Manager
	Store     *store.Store
	Session   string

	// apiMu guards apiCache, which memoises the API contract diff by
	// from|to|path for the lifetime of the process.
	apiMu    sync.Mutex
	apiCache map[string]wire.APIContract
}

func New(repo *gitx.Repo, session string) (*Service, error) {
	m, err := snapshot.New(repo, session)
	if err != nil {
		return nil, err
	}
	return &Service{
		Repo:      repo,
		Snapshots: m,
		Store:     store.Open(repo.Root),
		Session:   session,
		apiCache:  make(map[string]wire.APIContract),
	}, nil
}

// WorktreeFingerprint is the tree hash of the current worktree without
// creating a snapshot. --watch polls it to detect changes.
func (s *Service) WorktreeFingerprint() (string, error) {
	return s.Repo.TreeFromWorktree()
}

// Scope identifies a review scope and its optional revision endpoints. It is
// an alias of snapshot.Scope so clients never import snapshot directly.
type Scope = snapshot.Scope

// ScopeOf builds a plain kind-only scope.
func ScopeOf(kind string) Scope { return Scope{Kind: kind} }

// Public scope kinds, re-exported so clients never import snapshot.
const (
	ScopeTurn        = snapshot.ScopeTurn
	ScopeSession     = snapshot.ScopeSession
	ScopeWorkingTree = snapshot.ScopeWorkingTree
	ScopeWorkspace   = snapshot.ScopeWorkspace
	ScopeCommit      = snapshot.ScopeCommit
	ScopeCommits     = snapshot.ScopeCommits
)

func (s *Service) OpenScope(scope string) (wire.View, error) {
	return s.OpenScopeSpec(ScopeOf(scope))
}

// OpenScopeSpec resolves a parameterised scope and projects it as one view.
func (s *Service) OpenScopeSpec(sp Scope) (wire.View, error) {
	refs, err := s.Snapshots.ResolveScopeSpec(s.withTurnStart(sp))
	if err != nil {
		return wire.View{}, err
	}
	files, err := s.Repo.DiffFiles(refs.From, refs.To)
	if err != nil {
		return wire.View{}, err
	}
	comments, err := s.RefreshComments(refs.To)
	if err != nil {
		return wire.View{}, err
	}
	return wire.View{
		Scope:        sp.Kind,
		Session:      s.Session,
		Refs:         refs,
		Files:        files,
		Comments:     comments,
		APIContracts: s.apiContracts(files, refs), Capabilities: map[string]bool{
			"tree": true, "file": true, "comment": true, "send": true,
		},
	}, nil
}

func (s *Service) ListTree(ref string) (wire.Tree, error) {
	if _, err := s.Repo.ResolveCommit(ref); err != nil {
		return wire.Tree{}, fmt.Errorf("resolve tree ref %q: %w", ref, err)
	}
	files, err := s.Repo.TreeFiles(ref)
	if err != nil {
		return wire.Tree{}, err
	}
	entries := make([]wire.TreeEntry, 0, len(files))
	for _, f := range files {
		kind := "file"
		if f.TooLarge {
			kind = "tooLarge"
		} else if f.Binary {
			kind = "binary"
		}
		entries = append(entries, wire.TreeEntry{Path: f.Path, Kind: kind, Size: f.Size})
	}
	return wire.Tree{Ref: ref, Entries: entries}, nil
}

func (s *Service) OpenFile(ref, path, side string) (wire.File, error) {
	if _, err := s.Repo.ResolveCommit(ref); err != nil {
		return wire.File{}, fmt.Errorf("resolve file ref %q: %w", ref, err)
	}
	if !s.Repo.PathExists(ref, path) {
		return wire.File{}, fmt.Errorf("path %q does not exist at %s", path, ref)
	}
	f, err := s.Repo.ReadFileLines(ref, path)
	if err != nil {
		return wire.File{}, err
	}
	if side == wire.SideOld {
		f.Side = wire.SideOld
	}
	return f, nil
}

type CommentInput struct {
	ID              string
	Session         string
	Author          string
	ParentID        string
	Path            string
	Side            string
	Scope           string
	StartLine       int
	EndLine         int
	SnapshotRef     string
	HunkFingerprint string
	ContextBefore   string
	SelectedText    string
	ContextAfter    string
	Body            string
	State           string
}

func (s *Service) AddComment(in CommentInput) (wire.Comment, error) {
	if strings.TrimSpace(in.Body) == "" {
		return wire.Comment{}, errors.New("comment body must not be empty")
	}
	session := in.Session
	if session == "" {
		session = s.Session
	}
	if in.Author == "" {
		in.Author = wire.AuthorUser
	}
	if in.Author != wire.AuthorUser && in.Author != wire.AuthorAgent {
		return wire.Comment{}, fmt.Errorf("invalid comment author %q", in.Author)
	}
	if in.ParentID != "" {
		parent, err := s.Store.GetComment(in.ParentID)
		if err != nil {
			return wire.Comment{}, fmt.Errorf("reply parent %q: %w", in.ParentID, err)
		}
		if parent.Session != session {
			return wire.Comment{}, fmt.Errorf("reply parent %q belongs to another session", in.ParentID)
		}
		parentScope := parent.Scope
		if parentScope == "" {
			parentScope = wire.ScopeLine
		}
		if in.Scope != "" && in.Scope != parentScope {
			return wire.Comment{}, fmt.Errorf("reply scope %q does not match parent scope %q", in.Scope, parentScope)
		}
		in.Scope = parentScope
		if in.Path == "" {
			in.Path = parent.Path
		}
		if in.Side == "" {
			in.Side = parent.Side
		}
		if in.SnapshotRef == "" {
			in.SnapshotRef = parent.SnapshotRef
		}
		if in.HunkFingerprint == "" {
			in.HunkFingerprint = parent.HunkFingerprint
		}
		if in.StartLine == 0 && in.EndLine == 0 && parentScope != wire.ScopeFile {
			in.StartLine, in.EndLine = parent.StartLine, parent.EndLine
		}
		if parentScope == wire.ScopeFile {
			in.StartLine, in.EndLine = 0, 0
		}
	}
	side := in.Side
	if side == "" {
		side = wire.SideNew
	}
	scope := in.Scope
	if scope == "" {
		scope = wire.ScopeLine
	}
	switch scope {
	case wire.ScopeLine, wire.ScopeHunk, wire.ScopeFile:
	default:
		return wire.Comment{}, fmt.Errorf("invalid comment scope %q", scope)
	}
	if in.SnapshotRef == "" {
		return wire.Comment{}, errors.New("comment needs a snapshot ref")
	}
	if in.Path == "" {
		return wire.Comment{}, errors.New("comment needs a path")
	}
	if !s.Repo.PathExists(in.SnapshotRef, in.Path) {
		return wire.Comment{}, fmt.Errorf("path %q does not exist at %s", in.Path, in.SnapshotRef)
	}
	f, err := s.Repo.ReadFileLines(in.SnapshotRef, in.Path)
	if err != nil {
		return wire.Comment{}, err
	}
	if f.Binary || f.TooLarge {
		kind := "binary"
		if f.TooLarge {
			kind = "oversized"
		}
		return wire.Comment{}, fmt.Errorf("%s file %q is not commentable", kind, in.Path)
	}
	if scope == wire.ScopeFile {
		return s.Store.SaveComment(wire.Comment{
			ID: in.ID, Session: session, Author: in.Author, ParentID: in.ParentID,
			Path: in.Path, Side: side,
			Scope: wire.ScopeFile, SnapshotRef: in.SnapshotRef,
			Body: in.Body, State: in.State,
		})
	}
	if in.StartLine <= 0 || in.StartLine > len(f.Lines) {
		return wire.Comment{}, fmt.Errorf("line %d outside %s at %s", in.StartLine, in.Path, in.SnapshotRef)
	}
	if in.EndLine == 0 {
		in.EndLine = in.StartLine
	}
	if in.EndLine < in.StartLine || in.EndLine > len(f.Lines) {
		return wire.Comment{}, fmt.Errorf("line range %d-%d outside %s", in.StartLine, in.EndLine, in.Path)
	}
	if scope == wire.ScopeHunk && in.HunkFingerprint == "" {
		return wire.Comment{}, errors.New("hunk comment needs a hunk fingerprint")
	}
	if scope == wire.ScopeLine {
		in.HunkFingerprint = ""
	}
	if in.SelectedText == "" {
		parts := make([]string, 0, in.EndLine-in.StartLine+1)
		for i := in.StartLine; i <= in.EndLine; i++ {
			parts = append(parts, f.Lines[i-1].Text)
		}
		in.SelectedText = strings.Join(parts, "\n")
	}
	if in.ContextBefore == "" && in.StartLine > 1 {
		in.ContextBefore = f.Lines[in.StartLine-2].Text
	}
	if in.ContextAfter == "" && in.EndLine < len(f.Lines) {
		in.ContextAfter = f.Lines[in.EndLine].Text
	}
	c := wire.Comment{
		ID:              in.ID,
		Session:         session,
		Author:          in.Author,
		ParentID:        in.ParentID,
		Path:            in.Path,
		Side:            side,
		Scope:           scope,
		StartLine:       in.StartLine,
		EndLine:         in.EndLine,
		SnapshotRef:     in.SnapshotRef,
		HunkFingerprint: in.HunkFingerprint,
		ContextBefore:   in.ContextBefore,
		SelectedText:    in.SelectedText,
		ContextAfter:    in.ContextAfter,
		Body:            in.Body,
		State:           in.State,
	}
	return s.Store.SaveComment(c)
}

// RawDiff resolves the scope kind to immutable refs and returns the patch.
func (s *Service) RawDiff(scope string) (string, error) {
	return s.RawDiffScope(ScopeOf(scope))
}

// ScopeToken is a cheap change token for a scope that never creates a
// snapshot: the cockpit polls it so an open turn or session pane follows the
// agent. An empty token means the scope cannot be watched this way.
func (s *Service) ScopeToken(sp Scope) string {
	turns, err := s.Snapshots.TurnSnapshots()
	if err != nil || len(turns) == 0 {
		return ""
	}
	newest := turns[len(turns)-1].Ref
	switch sp.Kind {
	case snapshot.ScopeTurn:
		ref, open := s.Store.TurnState(s.Session)
		return fmt.Sprintf("%s|%t|%s", ref, open, newest)
	case snapshot.ScopeSession:
		return newest
	}
	return ""
}

// AgentRepliesPref is the stored agent-reply toggle for this session.
func (s *Service) AgentRepliesPref() bool { return s.Store.AgentReplies(s.Session) }

// SaveAgentRepliesPref stores the reply toggle so a reopen keeps it.
func (s *Service) SaveAgentRepliesPref(on bool) error { return s.Store.SaveAgentReplies(s.Session, on) }

// CommentsToken is a cheap change token for this session's comments, so an
// open cockpit can show a reply the moment the agent writes it.
func (s *Service) CommentsToken() string {
	comments, err := s.Store.ListComments(s.Session)
	if err != nil || len(comments) == 0 {
		return "0"
	}
	last := comments[len(comments)-1]
	return fmt.Sprintf("%d|%s|%s", len(comments), last.ID, last.State)
}

// withTurnStart fills the current turn boundary from session state. It is the
// single reader of that state, so the TUI, the raw diff, the bundle, the API
// report and coverage all resolve the same turn.
func (s *Service) withTurnStart(sp Scope) Scope {
	if sp.Kind == snapshot.ScopeTurn && sp.TurnStart == "" {
		sp.TurnStart, sp.TurnOpen = s.Store.TurnState(s.Session)
	}
	return sp
}

// RawDiffScope resolves a parameterised scope and returns its unified patch.
func (s *Service) RawDiffScope(sp Scope) (string, error) {
	refs, err := s.Snapshots.ResolveScopeSpec(s.withTurnStart(sp))
	if err != nil {
		return "", err
	}
	return s.Repo.RawDiff(refs.From, refs.To)
}

// ListCommits returns the repository history for the commit picker, newest
// first. It never mutates the repository.
func (s *Service) ListCommits(limit int) ([]wire.Commit, error) {
	infos, err := s.Repo.Commits(limit)
	if err != nil {
		return nil, err
	}
	out := make([]wire.Commit, 0, len(infos))
	for _, c := range infos {
		out = append(out, wire.Commit{Hash: c.Hash, Short: c.Short, Time: c.Time, Subject: c.Subject})
	}
	return out, nil
}

func (s *Service) ListComments(ref string) ([]wire.Comment, error) {
	if ref != "" {
		return s.RefreshComments(ref)
	}
	comments, err := s.Store.ListComments(s.Session)
	if err != nil {
		return nil, err
	}
	return comments, nil
}

// RefreshComments reanchors only pending comments against ref. A pending
// comment that cannot be placed uniquely is projected as stale without moving
// its stored anchor.
func (s *Service) RefreshComments(ref string) ([]wire.Comment, error) {
	comments, err := s.Store.ListComments(s.Session)
	if err != nil {
		return nil, err
	}
	out := make([]wire.Comment, 0, len(comments))
	for _, c := range comments {
		if c.State != wire.StatePending {
			out = append(out, c)
			continue
		}
		if !s.Repo.PathExists(ref, c.Path) {
			c.State = wire.StateStale
			out = append(out, c)
			continue
		}
		f, err := s.Repo.ReadFileLines(ref, c.Path)
		if err != nil || f.Binary || f.TooLarge {
			c.State = wire.StateStale
			out = append(out, c)
			continue
		}
		if c.Scope == "" {
			c.Scope = wire.ScopeLine
		}
		if c.Scope == wire.ScopeFile {
			// File comments reanchor by path only.
			if c.SnapshotRef != ref {
				c.SnapshotRef = ref
				if saved, err := s.Store.SaveComment(c); err == nil {
					c = saved
				}
			}
			out = append(out, c)
			continue
		}
		content := joinLines(f.Lines)
		start, end, ok := anchor.Reanchor(c, content)
		if !ok {
			c.State = wire.StateStale
			out = append(out, c)
			continue
		}
		if start != c.StartLine || end != c.EndLine || c.SnapshotRef != ref {
			c.StartLine, c.EndLine, c.SnapshotRef = start, end, ref
			if saved, err := s.Store.SaveComment(c); err == nil {
				c = saved
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func joinLines(lines []wire.FileLine) string {
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l.Text)
	}
	if len(lines) > 0 {
		b.WriteByte('\n')
	}
	return b.String()
}

func (s *Service) UpdateComment(id, body, state string) (wire.Comment, error) {
	c, err := s.Store.GetComment(id)
	if err != nil {
		return wire.Comment{}, err
	}
	if body != "" {
		c.Body = body
	}
	if state != "" {
		switch state {
		case wire.StatePending, wire.StateSent, wire.StateResolved, wire.StateStale:
			c.State = state
		default:
			return wire.Comment{}, fmt.Errorf("invalid comment state %q", state)
		}
	}
	return s.Store.SaveComment(c)
}

func (s *Service) DeleteComment(id string) error { return s.Store.DeleteComment(id) }

func (s *Service) Settle(kind string) (wire.Snapshot, []wire.Comment, error) {
	snap, err := s.Snapshots.Capture(kind)
	if err != nil {
		return wire.Snapshot{}, nil, err
	}
	comments, err := s.RefreshComments(snap.Ref)
	return snap, comments, err
}

func (s *Service) Clean() (int, int, error) {
	refs, err := s.Repo.PruneReviewRefs(s.Session)
	if err != nil {
		return 0, 0, err
	}
	temp, err := s.Repo.PruneTempIndexes()
	return refs, temp, err
}
