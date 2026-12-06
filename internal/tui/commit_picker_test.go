package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/review"
	"reviewcli.dev/review/internal/wire"
)

type pickerFake struct {
	*fakeService
	commits []wire.Commit
	opened  []review.Scope
}

func (p *pickerFake) ListCommits(limit int) ([]wire.Commit, error) { return p.commits, nil }

func (p *pickerFake) OpenScopeSpec(sp review.Scope) (wire.View, error) {
	p.opened = append(p.opened, sp)
	view := p.fakeService.view
	view.Scope = sp.Kind
	switch sp.Kind {
	case review.ScopeCommit:
		view.Refs = wire.Refs{From: "parentref", To: sp.Rev}
	case review.ScopeCommits:
		view.Refs = wire.Refs{From: "parentref", To: sp.To}
	}
	return view, nil
}

func pickerFixture(t *testing.T) (*pickerFake, *Model) {
	t.Helper()
	base, _ := fixture(t)
	svc := &pickerFake{fakeService: base, commits: []wire.Commit{
		{Hash: "1111111111111111111111111111111111111111", Short: "1111111", Time: 1700000300, Subject: "newest change"},
		{Hash: "2222222222222222222222222222222222222222", Short: "2222222", Time: 1700000200, Subject: "middle change"},
		{Hash: "3333333333333333333333333333333333333333", Short: "3333333", Time: 1700000100, Subject: "oldest change"},
	}}
	m, err := NewModelScope(svc, "s", review.ScopeOf(review.ScopeTurn), "", wire.DeliverySend)
	if err != nil {
		t.Fatal(err)
	}
	return svc, m
}

func TestPickerOpensListsAndClosesWithoutChangingScope(t *testing.T) {
	_, m := pickerFixture(t)
	m.Update(KeyMsg{Key: "ctrl-c"})
	if !m.State.PickerOpen {
		t.Fatal("picker did not open")
	}
	out := Render(m.State)
	for _, want := range []string{"Commit hashes", "newest change", "oldest change", "1111111"} {
		if !strings.Contains(out, want) {
			t.Fatalf("picker missing %q:\n%s", want, out)
		}
	}
	m.Update(KeyMsg{Key: "esc"})
	if m.State.PickerOpen {
		t.Fatal("esc did not close the picker")
	}
	if m.State.Scope != review.ScopeTurn {
		t.Fatalf("scope changed to %q", m.State.Scope)
	}
	if strings.Contains(Render(m.State), "oldest change") {
		t.Fatal("picker still rendered after esc")
	}
}

func TestPickerEnterReviewsSingleCommitAndAnchorsComments(t *testing.T) {
	svc, m := pickerFixture(t)
	m.Update(KeyMsg{Key: "ctrl-c"})
	m.Update(KeyMsg{Key: "j"})
	want := svc.commits[1]
	m.Update(KeyMsg{Key: "enter"})
	if m.State.PickerOpen {
		t.Fatal("picker still open after enter")
	}
	if m.State.Scope != review.ScopeCommit {
		t.Fatalf("scope=%q", m.State.Scope)
	}
	if len(svc.opened) == 0 || svc.opened[len(svc.opened)-1] != (review.Scope{Kind: review.ScopeCommit, Rev: want.Hash}) {
		t.Fatalf("opened=%+v", svc.opened)
	}
	if !strings.Contains(Render(m.State), "COMMIT "+want.Hash[:8]) {
		t.Fatalf("title does not show the selected commit:\n%s", Render(m.State))
	}
	// Commenting after a picker choice anchors against the reviewed commit.
	m.State.FileCursor = 0
	m.Update(KeyMsg{Key: "enter"})
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "c"})
	m.Update(KeyMsg{Key: "x"})
	m.Update(KeyMsg{Key: "enter"})
	if len(svc.added) != 1 {
		t.Fatalf("comment not added: %+v", svc.added)
	}
	if svc.added[0].SnapshotRef != want.Hash {
		t.Fatalf("comment anchored at %q, want %q", svc.added[0].SnapshotRef, want.Hash)
	}
}

func TestPickerSpaceMarkedRangeIsInclusiveOldestFirst(t *testing.T) {
	svc, m := pickerFixture(t)
	m.Update(KeyMsg{Key: "ctrl-c"})
	// Mark the newest commit, then move to the oldest and review the range.
	m.Update(KeyMsg{Key: " "})
	if m.State.PickerStart != 0 {
		t.Fatalf("mark=%d", m.State.PickerStart)
	}
	m.Update(KeyMsg{Key: "j"})
	m.Update(KeyMsg{Key: "j"})
	m.Update(KeyMsg{Key: "enter"})
	got := svc.opened[len(svc.opened)-1]
	if got.Kind != review.ScopeCommits || got.From != svc.commits[2].Hash || got.To != svc.commits[0].Hash {
		t.Fatalf("range scope=%+v", got)
	}
	out := Render(m.State)
	if !strings.Contains(out, "COMMITS "+svc.commits[2].Hash[:8]+".."+svc.commits[0].Hash[:8]) {
		t.Fatalf("range title missing:\n%s", out)
	}
}

func TestPickerConsumesGlobalKeys(t *testing.T) {
	_, m := pickerFixture(t)
	var finished []string
	m.Finish = func(action string, _ review.Scope) error { finished = append(finished, action); return nil }
	m.Update(KeyMsg{Key: "ctrl-c"})
	m.Update(KeyMsg{Key: "s"})
	m.Update(KeyMsg{Key: "q"})
	if len(finished) != 0 {
		t.Fatalf("picker leaked global keys: %v", finished)
	}
	if m.State.PickerOpen {
		t.Fatal("q should close the picker, not quit")
	}
}

func TestTabFromCommitScopeReturnsToTurn(t *testing.T) {
	svc, m := pickerFixture(t)
	m.Update(KeyMsg{Key: "ctrl-c"})
	m.Update(KeyMsg{Key: "enter"})
	if m.State.Scope != review.ScopeCommit {
		t.Fatalf("scope=%q", m.State.Scope)
	}
	m.Update(KeyMsg{Key: "tab"})
	if m.State.Scope != review.ScopeTurn {
		t.Fatalf("tab from commit scope went to %q", m.State.Scope)
	}
	_ = svc
}
