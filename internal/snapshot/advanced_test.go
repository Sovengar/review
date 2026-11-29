package snapshot

import (
	"os"
	"path/filepath"
	"testing"

	"reviewcli.dev/review/internal/gitx"
)

func TestSessionAndLabelValidation(t *testing.T) {
	for _, s := range []string{"abc", "A_b-9", "x"} {
		if !ValidSession(s) {
			t.Fatalf("session %q should be valid", s)
		}
	}
	for _, s := range []string{"", "a/b", "a b", "a.b"} {
		if ValidSession(s) {
			t.Fatalf("session %q should be invalid", s)
		}
		if _, err := New(&gitx.Repo{}, s); err == nil {
			t.Fatalf("New accepted invalid session %q", s)
		}
	}
	cases := []struct {
		label string
		kind  string
		n     int
		ok    bool
	}{
		{"t000001", KindTurn, 1, true},
		{"w000042", KindWorkspace, 42, true},
		{"t1", "", 0, false},
		{"x000001", "", 0, false},
		{"t0000001", "", 0, false},
	}
	for _, c := range cases {
		kind, n, err := ParseLabel(c.label)
		if c.ok && (err != nil || kind != c.kind || n != c.n) {
			t.Fatalf("ParseLabel(%s)=%q,%d,%v", c.label, kind, n, err)
		}
		if !c.ok && err == nil {
			t.Fatalf("ParseLabel(%s) should fail", c.label)
		}
	}
	if TurnRef("s", 7) != "refs/review/s/t000007" || WorkspaceRef("s", 12) != "refs/review/s/w000012" {
		t.Fatal("ref naming wrong")
	}
}

func TestCaptureKindsAndSnapshotLists(t *testing.T) {
	dir := newRepo(t)
	m, _ := New(repo(t, dir), "s")
	if _, err := m.Capture("bogus"); err == nil {
		t.Fatal("invalid kind accepted")
	}
	if _, err := m.Capture("turn"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Capture("workspace"); err != nil {
		t.Fatal(err)
	}
	turns, err := m.TurnSnapshots()
	if err != nil || len(turns) != 1 || turns[0].Kind != KindTurn {
		t.Fatalf("turns=%+v err=%v", turns, err)
	}
	workspaces, err := m.WorkspaceSnapshots()
	if err != nil || len(workspaces) != 1 || workspaces[0].Kind != KindWorkspace {
		t.Fatalf("workspaces=%+v err=%v", workspaces, err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed\n"), 0o644)
	if _, err := m.Capture(""); err != nil {
		t.Fatal(err)
	}
	turns, _ = m.TurnSnapshots()
	if len(turns) != 2 || turns[0].Ref != TurnRef("s", 1) || turns[1].Ref != TurnRef("s", 2) {
		t.Fatalf("turn refs=%+v", turns)
	}
}

func TestResolveTurnSessionAndWorkspaceScopes(t *testing.T) {
	dir := newRepo(t)
	m, _ := New(repo(t, dir), "s")
	t1, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed\n"), 0o644)
	t2, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	head := git(t, dir, "rev-parse", "HEAD")

	turn, err := m.ResolveScope(ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	if turn.From != t1.Ref || turn.To != t2.Ref {
		t.Fatalf("turn refs=%+v", turn)
	}
	session, err := m.ResolveScope(ScopeSession)
	if err != nil {
		t.Fatal(err)
	}
	if session.From != t1.Ref || session.To != t2.Ref {
		t.Fatalf("session refs=%+v", session)
	}
	workingtree, err := m.ResolveScope(ScopeWorkingTree)
	if err != nil {
		t.Fatal(err)
	}
	if workingtree.From != head || workingtree.To != WorkspaceRef("s", 1) {
		t.Fatalf("workingtree refs=%+v", workingtree)
	}
	alias, err := m.ResolveScope(ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if alias.From != head || alias.To != WorkspaceRef("s", 2) {
		t.Fatalf("workspace alias refs=%+v", alias)
	}
	if _, err := m.ResolveScope("bogus"); err == nil {
		t.Fatal("unknown scope accepted")
	}
}

func TestResolveSingleTurnUsesParentAndNoSnapshotsFails(t *testing.T) {
	dir := newRepo(t)
	m, _ := New(repo(t, dir), "s")
	if _, err := m.ResolveScope(ScopeTurn); err == nil {
		t.Fatal("turn scope with no snapshots should fail")
	}
	if _, err := m.ResolveScope(ScopeSession); err == nil {
		t.Fatal("session scope with no snapshots should fail")
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644)
	t1, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	refs, err := m.ResolveScope(ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	parent := git(t, dir, "rev-parse", "HEAD")
	if refs.From != parent || refs.To != t1.Ref {
		t.Fatalf("single-turn refs=%+v parent=%s", refs, parent)
	}
}

func TestResolveWorkspaceOnUnbornHead(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "first.txt"), []byte("first\n"), 0o644)
	m, _ := New(repo(t, dir), "s")
	refs, err := m.ResolveScope(ScopeWorkingTree)
	if err != nil {
		t.Fatal(err)
	}
	if refs.From != gitx.EmptyTree || refs.To != WorkspaceRef("s", 1) {
		t.Fatalf("unborn workingtree refs=%+v", refs)
	}
}

func TestResolveTurnScopeOpenWithoutSnapshotShowsPreviousTurn(t *testing.T) {
	dir := newRepo(t)
	m, _ := New(repo(t, dir), "s")
	t1, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed\n"), 0o644)
	t2, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	// A fresh turn opens on t2 and writes nothing yet: the previous turn stays.
	refs, err := m.ResolveScopeSpec(Scope{Kind: ScopeTurn, TurnStart: t2.Ref, TurnOpen: true})
	if err != nil {
		t.Fatal(err)
	}
	if refs.From != t1.Ref || refs.To != t2.Ref {
		t.Fatalf("open turn refs=%+v, want the finished pair", refs)
	}
	// Once settled, the same boundary is an empty turn.
	refs, err = m.ResolveScopeSpec(Scope{Kind: ScopeTurn, TurnStart: t2.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if refs.From != t2.Ref || refs.To != t2.Ref {
		t.Fatalf("settled turn refs=%+v, want empty", refs)
	}
}

func TestResolveTurnScopeHonorsTurnStart(t *testing.T) {
	dir := newRepo(t)
	m, _ := New(repo(t, dir), "s")
	t1, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed\n"), 0o644)
	t2, err := m.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	refs, err := m.ResolveScopeSpec(Scope{Kind: ScopeTurn, TurnStart: t1.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if refs.From != t1.Ref || refs.To != t2.Ref {
		t.Fatalf("boundary refs=%+v", refs)
	}
	// A boundary that no longer exists falls back to the newest pair.
	refs, err = m.ResolveScopeSpec(Scope{Kind: ScopeTurn, TurnStart: "refs/review/s/t000099"})
	if err != nil {
		t.Fatal(err)
	}
	if refs.From != t1.Ref || refs.To != t2.Ref {
		t.Fatalf("fallback refs=%+v", refs)
	}
	// A boundary at the newest snapshot is an empty diff, not a replay of the
	// previous turn.
	refs, err = m.ResolveScopeSpec(Scope{Kind: ScopeTurn, TurnStart: t2.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if refs.From != t2.Ref || refs.To != t2.Ref {
		t.Fatalf("empty-turn refs=%+v", refs)
	}
}
