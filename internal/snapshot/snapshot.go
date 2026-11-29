// Package snapshot owns turn/workspace snapshot labels and resolves a review
// scope to immutable refs. The public scope is workingtree; workspace remains
// an alias for older clients and for the internal snapshot kind.
package snapshot

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/wire"
)

var (
	sessionRE = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	labelRE   = regexp.MustCompile(`^([tw])([0-9]{6})$`)
)

const (
	KindTurn      = "turn"
	KindWorkspace = "workspace"

	ScopeTurn        = "turn"
	ScopeSession     = "session"
	ScopeWorkingTree = "workingtree"
	ScopeWorkspace   = "workspace" // alias; snapshots keep the workspace kind
	ScopeCommit      = "commit"
	ScopeCommits     = "commits"
)

// Scope identifies a review scope and the revision endpoints commit and
// commits scopes need. Turn, session and workingtree ignore Rev/From/To.
type Scope struct {
	Kind string
	Rev  string // commit scope: the single commit to review
	From string // commits scope: oldest endpoint (inclusive)
	To   string // commits scope: newest endpoint (inclusive)
	// TurnStart is the ref that opened the current turn. Turn scope diffs it
	// against the newest snapshot; empty falls back to the newest two, which is
	// the pre-boundary behaviour. The service fills it from session state.
	TurnStart string
	// TurnOpen is true while the agent is still working on that turn. An open
	// turn without a snapshot of its own shows the previous finished turn, so
	// the cockpit never blanks out between agent_start and the first snapshot.
	TurnOpen bool
}

// String returns the scope kind, which is also the public wire value.
func (s Scope) String() string { return s.Kind }

type Manager struct {
	Repo    *gitx.Repo
	Session string
}

func New(repo *gitx.Repo, session string) (*Manager, error) {
	if !sessionRE.MatchString(session) {
		return nil, fmt.Errorf("invalid session %q", session)
	}
	return &Manager{Repo: repo, Session: session}, nil
}

func ValidSession(s string) bool { return sessionRE.MatchString(s) }

func TurnRef(session string, n int) string {
	return fmt.Sprintf("refs/review/%s/t%06d", session, n)
}

func WorkspaceRef(session string, n int) string {
	return fmt.Sprintf("refs/review/%s/w%06d", session, n)
}

func ParseLabel(label string) (kind string, n int, err error) {
	m := labelRE.FindStringSubmatch(label)
	if m == nil {
		return "", 0, fmt.Errorf("invalid snapshot label %q", label)
	}
	n, err = strconv.Atoi(m[2])
	if err != nil {
		return "", 0, err
	}
	if m[1] == "t" {
		return KindTurn, n, nil
	}
	return KindWorkspace, n, nil
}

type snapshotRef struct {
	Label  string
	Ref    string
	Commit string
	Tree   string
}

func (m *Manager) refs(prefix string, kind string) ([]snapshotRef, error) {
	infos, err := m.Repo.ListRefs(prefix)
	if err != nil {
		return nil, err
	}
	var out []snapshotRef
	for _, info := range infos {
		label := info.Name[strings.LastIndex(info.Name, "/")+1:]
		k, _, err := ParseLabel(label)
		if err != nil || k != kind {
			continue
		}
		out = append(out, snapshotRef{Label: label, Ref: info.Name, Commit: info.Commit, Tree: info.Tree})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out, nil
}

func (m *Manager) turnRefs() ([]snapshotRef, error) {
	_, err := New(m.Repo, m.Session)
	if err != nil {
		return nil, err
	}
	return m.refs("refs/review/"+m.Session+"/", KindTurn)
}

func (m *Manager) workspaceRefs() ([]snapshotRef, error) {
	return m.refs("refs/review/"+m.Session+"/", KindWorkspace)
}

func nextNumber(refs []snapshotRef) int {
	n := 0
	for _, ref := range refs {
		_, v, err := ParseLabel(ref.Label)
		if err == nil && v > n {
			n = v
		}
	}
	return n + 1
}

// CaptureTurn creates a turn snapshot unless the current tree is identical to
// the most recent turn snapshot, in which case that snapshot stays current.
func (m *Manager) CaptureTurn() (wire.Snapshot, error) {
	tree, err := m.Repo.TreeFromWorktree()
	if err != nil {
		return wire.Snapshot{}, err
	}
	turns, err := m.turnRefs()
	if err != nil {
		return wire.Snapshot{}, err
	}
	if len(turns) > 0 {
		last := turns[len(turns)-1]
		if last.Tree == tree {
			return wire.Snapshot{Session: m.Session, Label: last.Label, Kind: KindTurn, Ref: last.Ref, Commit: last.Commit, Tree: last.Tree, Skipped: true}, nil
		}
	}
	n := nextNumber(turns)
	label := fmt.Sprintf("t%06d", n)
	ref := TurnRef(m.Session, n)
	parent, _, _ := m.Repo.Head()
	commit, err := m.Repo.CommitTree(tree, parent, label, gitx.FixedTime(label))
	if err != nil {
		return wire.Snapshot{}, err
	}
	if err := m.Repo.UpdateRef(ref, commit); err != nil {
		return wire.Snapshot{}, err
	}
	return wire.Snapshot{Session: m.Session, Label: label, Kind: KindTurn, Ref: ref, Commit: commit, Tree: tree}, nil
}

// CaptureWorkspace always creates a new workspace snapshot. Opening workspace
// scope pays exactly one snapshot, and an already-open review keeps its ref.
func (m *Manager) CaptureWorkspace() (wire.Snapshot, error) {
	tree, err := m.Repo.TreeFromWorktree()
	if err != nil {
		return wire.Snapshot{}, err
	}
	refs, err := m.workspaceRefs()
	if err != nil {
		return wire.Snapshot{}, err
	}
	n := nextNumber(refs)
	label := fmt.Sprintf("w%06d", n)
	ref := WorkspaceRef(m.Session, n)
	parent, _, _ := m.Repo.Head()
	commit, err := m.Repo.CommitTree(tree, parent, label, gitx.FixedTime(label))
	if err != nil {
		return wire.Snapshot{}, err
	}
	if err := m.Repo.UpdateRef(ref, commit); err != nil {
		return wire.Snapshot{}, err
	}
	return wire.Snapshot{Session: m.Session, Label: label, Kind: KindWorkspace, Ref: ref, Commit: commit, Tree: tree}, nil
}

// Capture captures either kind.
func (m *Manager) Capture(kind string) (wire.Snapshot, error) {
	switch kind {
	case KindTurn, "":
		return m.CaptureTurn()
	case KindWorkspace, ScopeWorkingTree:
		return m.CaptureWorkspace()
	default:
		return wire.Snapshot{}, fmt.Errorf("unknown snapshot kind %q", kind)
	}
}

func (m *Manager) TurnSnapshots() ([]wire.Snapshot, error) {
	refs, err := m.turnRefs()
	if err != nil {
		return nil, err
	}
	out := make([]wire.Snapshot, 0, len(refs))
	for _, r := range refs {
		out = append(out, wire.Snapshot{Session: m.Session, Label: r.Label, Kind: KindTurn, Ref: r.Ref, Commit: r.Commit, Tree: r.Tree})
	}
	return out, nil
}

func (m *Manager) WorkspaceSnapshots() ([]wire.Snapshot, error) {
	refs, err := m.workspaceRefs()
	if err != nil {
		return nil, err
	}
	out := make([]wire.Snapshot, 0, len(refs))
	for _, r := range refs {
		out = append(out, wire.Snapshot{Session: m.Session, Label: r.Label, Kind: KindWorkspace, Ref: r.Ref, Commit: r.Commit, Tree: r.Tree})
	}
	return out, nil
}

// SessionsWithSnapshots lists the review sessions that own at least one ref.
func SessionsWithSnapshots(repo *gitx.Repo) ([]string, error) {
	refs, err := repo.ListRefs("refs/review/")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, ref := range refs {
		rest := strings.TrimPrefix(ref.Name, "refs/review/")
		parts := strings.Split(rest, "/")
		if len(parts) != 2 || !ValidSession(parts[0]) {
			continue
		}
		if _, _, err := ParseLabel(parts[1]); err != nil {
			continue
		}
		if !seen[parts[0]] {
			seen[parts[0]] = true
			out = append(out, parts[0])
		}
	}
	sort.Strings(out)
	return out, nil
}

// MostRecentSession picks the session owning the highest snapshot label. Labels
// are monotonic within a session, so this is the best available "most recent"
// signal without wall-clock state in refs.
func MostRecentSession(repo *gitx.Repo, sessions []string) string {
	best, bestN := "", -1
	for _, session := range sessions {
		refs, err := repo.ListRefs("refs/review/" + session + "/")
		if err != nil {
			continue
		}
		for _, ref := range refs {
			label := ref.Name[strings.LastIndex(ref.Name, "/")+1:]
			_, n, err := ParseLabel(label)
			if err != nil {
				continue
			}
			if n > bestN || (n == bestN && session > best) {
				best, bestN = session, n
			}
		}
	}
	return best
}

// ResolveScope maps a scope kind to two immutable refs.
func (m *Manager) ResolveScope(scope string) (wire.Refs, error) {
	return m.ResolveScopeSpec(Scope{Kind: scope})
}

// ResolveScopeSpec maps a scope to two immutable refs. Commit and commits
// scopes read existing git objects only: no checkout, no reset, no temporary
// worktree, and no mutation of the index, HEAD, worktree or user refs.
func (m *Manager) ResolveScopeSpec(sp Scope) (wire.Refs, error) {
	switch sp.Kind {
	case ScopeCommit:
		return m.resolveCommit(sp.Rev)
	case ScopeCommits:
		return m.resolveCommits(sp.From, sp.To)
	}
	switch sp.Kind {
	case ScopeTurn:
		turns, err := m.turnRefs()
		if err != nil {
			return wire.Refs{}, err
		}
		if len(turns) == 0 {
			return wire.Refs{}, errors.New("no turn snapshots")
		}
		to := turns[len(turns)-1]
		// A recorded turn boundary wins over the newest pair: a snapshot taken
		// inside the turn (ctrl+g, /review) must not cut the turn in half, and a
		// turn that changed nothing must read as empty instead of replaying the
		// previous one.
		for _, turn := range turns {
			if sp.TurnStart == "" || turn.Ref != sp.TurnStart {
				continue
			}
			from := turn.Ref
			// The turn is open and has not written a snapshot yet: keep showing
			// the last finished turn instead of an empty diff.
			if sp.TurnOpen && turn.Ref == to.Ref && len(turns) > 1 {
				from = turns[len(turns)-2].Ref
			}
			return wire.Refs{From: from, To: to.Ref}, nil
		}
		from := gitx.EmptyTree
		if len(turns) > 1 {
			from = turns[len(turns)-2].Ref
		} else if parent, ok, _ := m.Repo.ParentOf(to.Commit); ok {
			from = parent
		}
		return wire.Refs{From: from, To: to.Ref}, nil
	case ScopeSession:
		turns, err := m.turnRefs()
		if err != nil {
			return wire.Refs{}, err
		}
		if len(turns) == 0 {
			return wire.Refs{}, errors.New("no session snapshots")
		}
		return wire.Refs{From: turns[0].Ref, To: turns[len(turns)-1].Ref}, nil
	case ScopeWorkingTree, ScopeWorkspace:
		snap, err := m.CaptureWorkspace()
		if err != nil {
			return wire.Refs{}, err
		}
		head, ok, err := m.Repo.Head()
		if err != nil {
			return wire.Refs{}, err
		}
		from := gitx.EmptyTree
		if ok {
			from = head
		}
		return wire.Refs{From: from, To: snap.Ref}, nil
	default:
		return wire.Refs{}, fmt.Errorf("unknown scope %q", sp.Kind)
	}
}

// resolveCommit diffs one commit against its first parent. A root commit
// diffs against the empty tree, so its diff is exactly what it introduced.
func (m *Manager) resolveCommit(rev string) (wire.Refs, error) {
	if strings.TrimSpace(rev) == "" {
		return wire.Refs{}, errors.New("commit scope needs a revision (--rev)")
	}
	commit, err := m.Repo.ResolveCommit(rev)
	if err != nil {
		return wire.Refs{}, fmt.Errorf("unknown revision %q", rev)
	}
	return wire.Refs{From: m.firstParentOrEmpty(commit), To: commit}, nil
}

// resolveCommits diffs the newest endpoint against the first parent of the
// oldest endpoint, so every selected commit is included exactly once. The
// range is inclusive and merge commits compare against their first parent.
func (m *Manager) resolveCommits(from, to string) (wire.Refs, error) {
	if strings.TrimSpace(from) == "" || strings.TrimSpace(to) == "" {
		return wire.Refs{}, errors.New("commits scope needs --from and --to")
	}
	oldest, err := m.Repo.ResolveCommit(from)
	if err != nil {
		return wire.Refs{}, fmt.Errorf("unknown revision %q", from)
	}
	newest, err := m.Repo.ResolveCommit(to)
	if err != nil {
		return wire.Refs{}, fmt.Errorf("unknown revision %q", to)
	}
	ok, err := m.Repo.IsAncestor(oldest, newest)
	if err != nil {
		return wire.Refs{}, err
	}
	if !ok {
		return wire.Refs{}, fmt.Errorf("%s is not an ancestor of %s: a commit range must be contiguous and oldest-first", from, to)
	}
	return wire.Refs{From: m.firstParentOrEmpty(oldest), To: newest}, nil
}

// firstParentOrEmpty returns the first parent of commit, or the empty tree
// when commit is a root commit.
func (m *Manager) firstParentOrEmpty(commit string) string {
	if parent, ok, _ := m.Repo.ParentOf(commit); ok {
		return parent
	}
	return gitx.EmptyTree
}
