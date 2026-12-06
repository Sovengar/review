package store

import (
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestVerdictRoundTripAndValidation(t *testing.T) {
	s := Open(t.TempDir())
	v := wire.Verdict{Session: "s", Scope: "commits", Refs: wire.Refs{From: "b", To: "h"}, Decision: wire.VerdictFix, Summary: "needs work", Severity: map[string]int{"high": 2, "medium": 1}}
	saved, err := s.SaveVerdict(v)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" || saved.TS == "" || saved.Author != wire.AuthorAgent {
		t.Fatalf("not filled: %+v", saved)
	}
	if _, err := s.SaveVerdict(wire.Verdict{Session: "s", Scope: "commits", Decision: wire.VerdictPass}); err != nil {
		t.Fatal(err)
	}
	latest, err := s.LatestVerdict("s")
	if err != nil || latest.Decision != wire.VerdictPass {
		t.Fatalf("latest=%+v err=%v", latest, err)
	}
	list, err := s.ListVerdicts("s")
	if err != nil || len(list) != 2 {
		t.Fatalf("list len=%d err=%v", len(list), err)
	}
	other, _ := s.ListVerdicts("other")
	if len(other) != 0 {
		t.Fatalf("session filter leaked: %d", len(other))
	}
	if _, err := s.LatestVerdict("empty"); err == nil {
		t.Fatal("missing verdict did not error")
	}
	bad := []wire.Verdict{
		{Session: "s", Decision: "maybe"},
		{Session: "", Decision: wire.VerdictPass},
		{Session: "s", Decision: wire.VerdictPass, Severity: map[string]int{"major": 1}},
		{Session: "s", Decision: wire.VerdictPass, Severity: map[string]int{"high": -1}},
		{Session: "s", Decision: wire.VerdictPass, Author: "robot"},
	}
	for _, b := range bad {
		if _, err := s.SaveVerdict(b); err == nil {
			t.Fatalf("invalid verdict accepted: %+v", b)
		}
	}
}
