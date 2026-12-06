// Package store owns the .review/ layout, flock-based operation locking and
// atomic persistence for comments and sessions. Snapshots stay in git refs.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"time"

	"reviewcli.dev/review/internal/wire"
)

const Version = "1"

type Store struct {
	Root string // repository root
	Dir  string // <root>/.review
}

func Open(repoRoot string) *Store {
	return &Store{Root: repoRoot, Dir: filepath.Join(repoRoot, ".review")}
}

func (s *Store) path(parts ...string) string {
	return filepath.Join(append([]string{s.Dir}, parts...)...)
}

func (s *Store) ensure() error {
	for _, dir := range []string{s.Dir, s.path("sessions"), s.path("comments"), s.path("turns"), s.path("verdicts")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	version := s.path("version")
	if _, err := os.Stat(version); errors.Is(err, os.ErrNotExist) {
		if err := atomicWrite(version, []byte(Version+"\n")); err != nil {
			return err
		}
	}
	return nil
}

// withLock holds flock only for the duration of fn (one store operation).
func (s *Store) withLock(exclusive bool, fn func() error) error {
	if err := s.ensure(); err != nil {
		return err
	}
	f, err := os.OpenFile(s.path("lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}

func atomicWrite(name string, data []byte) error {
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// SessionMeta is the per-session state kept next to the git refs. TurnStart is
// the ref that opened the current turn: turn scope diffs it against the newest
// snapshot, so a mid-turn snapshot can never split one turn into two.
type SessionMeta struct {
	Session   string `json:"session"`
	UpdatedAt string `json:"updatedAt"`
	TurnStart string `json:"turnStart,omitempty"`
	// AgentReplies remembers the cockpit's reply toggle, so reopening a review
	// does not hide the agent replies the reviewer was reading.
	AgentReplies *bool `json:"agentReplies,omitempty"`
	// AgentNotes is the legacy key written while replies were still called
	// notes. It is read, never written, so a session saved by an older build
	// keeps its toggle.
	AgentNotes *bool `json:"agentNotes,omitempty"`
	// TurnOpen is true between agent_start and agent_settled. An open turn
	// that has not written a snapshot yet still has its previous turn on
	// screen, so the boundary alone cannot tell "nothing yet" from "finished
	// and empty". Nil means "recorded by an older build", which only wrote a
	// boundary at agent_start, so it reads as open.
	TurnOpen *bool `json:"turnOpen,omitempty"`
}

// SaveSession refreshes the session record and keeps every existing field.
func (s *Store) SaveSession(session string) error {
	return s.withLock(true, func() error {
		meta := s.readSessionLocked(session)
		meta.Session = session
		meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		return s.writeSessionLocked(meta)
	})
}

// SaveTurnStart records the ref that opened the current turn.
func (s *Store) SaveTurnStart(session, ref string) error {
	return s.withLock(true, func() error {
		meta := s.readSessionLocked(session)
		meta.Session = session
		meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		meta.TurnStart = ref
		open := true
		meta.TurnOpen = &open
		return s.writeSessionLocked(meta)
	})
}

// SaveTurnEnd marks the current turn as settled, keeping its boundary.
func (s *Store) SaveTurnEnd(session string) error {
	return s.withLock(true, func() error {
		meta := s.readSessionLocked(session)
		meta.Session = session
		meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		closed := false
		meta.TurnOpen = &closed
		return s.writeSessionLocked(meta)
	})
}

// SaveAgentReplies records the agent-reply toggle for this session.
func (s *Store) SaveAgentReplies(session string, on bool) error {
	return s.withLock(true, func() error {
		meta := s.readSessionLocked(session)
		meta.Session = session
		meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		meta.AgentReplies = &on
		meta.AgentNotes = nil
		return s.writeSessionLocked(meta)
	})
}

// AgentReplies reports the stored agent-reply toggle; absent means hidden. The
// legacy notes key answers for a session saved before the rename.
func (s *Store) AgentReplies(session string) bool {
	var meta SessionMeta
	_ = s.withLock(false, func() error {
		meta = s.readSessionLocked(session)
		return nil
	})
	on := meta.AgentReplies
	if on == nil {
		on = meta.AgentNotes
	}
	return on != nil && *on
}

// TurnState returns the recorded boundary and whether the turn is still open.
func (s *Store) TurnState(session string) (ref string, open bool) {
	var meta SessionMeta
	_ = s.withLock(false, func() error {
		meta = s.readSessionLocked(session)
		return nil
	})
	open = meta.TurnOpen == nil || *meta.TurnOpen
	return meta.TurnStart, open
}

// TurnStart returns the recorded turn boundary, or "" when the session has
// none (an older session, or no agent turn has started yet).
func (s *Store) TurnStart(session string) string {
	var meta SessionMeta
	_ = s.withLock(false, func() error {
		meta = s.readSessionLocked(session)
		return nil
	})
	return meta.TurnStart
}

// readSessionLocked never fails: a missing or corrupt record is an empty one.
// The turn boundary is a hint, never a source of truth that can block a review.
func (s *Store) readSessionLocked(session string) SessionMeta {
	var meta SessionMeta
	data, err := os.ReadFile(s.path("sessions", session, "session.json"))
	if err != nil {
		return meta
	}
	_ = json.Unmarshal(data, &meta)
	return meta
}

func (s *Store) writeSessionLocked(meta SessionMeta) error {
	dir := s.path("sessions", meta.Session)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(dir, "session.json"), append(data, '\n'))
}

func (s *Store) SaveTurn(session string, n int, rec wire.Snapshot) error {
	return s.withLock(true, func() error {
		data, err := json.MarshalIndent(rec, "", "  ")
		if err != nil {
			return err
		}
		return atomicWrite(s.path("turns", fmt.Sprintf("%s-%06d.json", session, n)), append(data, '\n'))
	})
}

func normalizeAuthor(a string) string {
	if a == "" {
		return wire.AuthorUser
	}
	return a
}

func validComment(c wire.Comment) error {
	if c.Body == "" {
		return errors.New("comment body must not be empty")
	}
	switch normalizeAuthor(c.Author) {
	case wire.AuthorUser, wire.AuthorAgent:
	default:
		return fmt.Errorf("invalid comment author %q", c.Author)
	}
	if c.Session == "" || c.Path == "" {
		return errors.New("comment needs session and path")
	}
	switch c.Scope {
	case wire.ScopeFile:
		if c.StartLine != 0 || c.EndLine != 0 {
			return errors.New("file comment must not carry a line range")
		}
	case wire.ScopeHunk, wire.ScopeLine, "":
		if c.StartLine <= 0 || c.EndLine < c.StartLine {
			return errors.New("comment needs a valid line range")
		}
	default:
		return fmt.Errorf("invalid comment scope %q", c.Scope)
	}
	if c.Side != wire.SideNew && c.Side != wire.SideOld {
		return fmt.Errorf("invalid comment side %q", c.Side)
	}
	return nil
}

func (s *Store) SaveComment(c wire.Comment) (wire.Comment, error) {
	c.Author = normalizeAuthor(c.Author)
	if c.ID == "" {
		c.ID = wire.NewID()
	}
	if c.State == "" {
		c.State = wire.StatePending
	}
	if c.Scope == "" {
		c.Scope = wire.ScopeLine
	}
	if c.CreatedAt == "" {
		c.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if err := validComment(c); err != nil {
		return wire.Comment{}, err
	}
	err := s.withLock(true, func() error {
		data, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			return err
		}
		return atomicWrite(s.path("comments", c.ID+".json"), append(data, '\n'))
	})
	return c, err
}

func (s *Store) GetComment(id string) (wire.Comment, error) {
	var c wire.Comment
	err := s.withLock(false, func() error {
		data, err := os.ReadFile(s.path("comments", id+".json"))
		if err != nil {
			return err
		}
		return json.Unmarshal(data, &c)
	})
	return c, err
}

func (s *Store) ListComments(session string) ([]wire.Comment, error) {
	var out []wire.Comment
	err := s.withLock(false, func() error {
		entries, err := os.ReadDir(s.path("comments"))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
				continue
			}
			data, err := os.ReadFile(s.path("comments", e.Name()))
			if err != nil {
				return err
			}
			var c wire.Comment
			if err := json.Unmarshal(data, &c); err != nil {
				return fmt.Errorf("read comment %s: %w", e.Name(), err)
			}
			if c.Scope == "" {
				// Append-only wire change: records written before the scope
				// field existed are line comments.
				c.Scope = wire.ScopeLine
			}
			c.Author = normalizeAuthor(c.Author)
			if session == "" || c.Session == session {
				out = append(out, c)
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].TS == out[j].TS {
			return out[i].ID < out[j].ID
		}
		return out[i].TS < out[j].TS
	})
	return out, err
}

func (s *Store) DeleteComment(id string) error {
	return s.withLock(true, func() error {
		err := os.Remove(s.path("comments", id+".json"))
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("comment %s not found", id)
		}
		return err
	})
}

// validVerdict rejects decisions outside the gate vocabulary and severity
// keys outside the four swe classes, so a recorded verdict can drive the
// swe-pipeline cap by class without translation.
func validVerdict(v wire.Verdict) error {
	if v.Session == "" {
		return errors.New("verdict needs a session")
	}
	switch v.Decision {
	case wire.VerdictPass, wire.VerdictFix:
	default:
		return fmt.Errorf("invalid verdict decision %q (want pass or fix)", v.Decision)
	}
	switch v.Author {
	case wire.AuthorUser, wire.AuthorAgent:
	default:
		return fmt.Errorf("invalid verdict author %q", v.Author)
	}
	for key, n := range v.Severity {
		switch key {
		case "critical", "high", "medium", "low":
		default:
			return fmt.Errorf("invalid severity class %q", key)
		}
		if n < 0 {
			return fmt.Errorf("severity %q must not be negative", key)
		}
	}
	return nil
}

// SaveVerdict persists one agent-led review verdict. A missing author reads
// as the agent: verdicts are the agent-led review type's conclusion.
func (s *Store) SaveVerdict(v wire.Verdict) (wire.Verdict, error) {
	if v.Author == "" {
		v.Author = wire.AuthorAgent
	}
	if v.ID == "" {
		v.ID = wire.NewID()
	}
	if v.TS == "" {
		v.TS = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if err := validVerdict(v); err != nil {
		return wire.Verdict{}, err
	}
	err := s.withLock(true, func() error {
		data, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		return atomicWrite(s.path("verdicts", v.ID+".json"), append(data, '\n'))
	})
	return v, err
}

func (s *Store) ListVerdicts(session string) ([]wire.Verdict, error) {
	var out []wire.Verdict
	err := s.withLock(false, func() error {
		entries, err := os.ReadDir(s.path("verdicts"))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
				continue
			}
			data, err := os.ReadFile(s.path("verdicts", e.Name()))
			if err != nil {
				return err
			}
			var v wire.Verdict
			if err := json.Unmarshal(data, &v); err != nil {
				return fmt.Errorf("read verdict %s: %w", e.Name(), err)
			}
			if v.Author == "" {
				v.Author = wire.AuthorAgent
			}
			if session == "" || v.Session == session {
				out = append(out, v)
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].TS == out[j].TS {
			return out[i].ID < out[j].ID
		}
		return out[i].TS < out[j].TS
	})
	return out, err
}

// LatestVerdict returns the newest verdict of the session, or an error when
// none was recorded yet.
func (s *Store) LatestVerdict(session string) (wire.Verdict, error) {
	list, err := s.ListVerdicts(session)
	if err != nil {
		return wire.Verdict{}, err
	}
	if len(list) == 0 {
		return wire.Verdict{}, fmt.Errorf("no verdict recorded for session %q", session)
	}
	return list[len(list)-1], nil
}

func (s *Store) HandoffPath() string { return s.path("handoff.json") }
