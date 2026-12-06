package review

import (
	"reviewcli.dev/review/internal/store"
	"reviewcli.dev/review/internal/wire"
)

// VerdictInput is the agent-facing verdict payload. Decision and severity use
// the swe-pipeline gate vocabulary (pass|fix, critical/high/medium/low), so a
// recorded verdict feeds record-review without translation.
type VerdictInput struct {
	Session  string
	Author   string
	Scope    string
	Refs     wire.Refs
	Decision string
	Summary  string
	Severity map[string]int
}

// RecordVerdict stores one agent-led review verdict for the session. The
// reviewed refs are resolved from the scope when possible, so a recorded
// verdict can be matched back to the range it judged; a scope that cannot
// resolve (no snapshots yet) still records with the refs it was given.
func (s *Service) RecordVerdict(in VerdictInput) (wire.Verdict, error) {
	session := in.Session
	if session == "" {
		session = s.Session
	}
	author := in.Author
	if author == "" {
		author = wire.AuthorAgent
	}
	refs := in.Refs
	if refs.From == "" && refs.To == "" && in.Scope != "" {
		if resolved, err := s.Snapshots.ResolveScopeSpec(s.withTurnStart(ScopeOf(in.Scope))); err == nil {
			refs = resolved
		}
	}
	return s.Store.SaveVerdict(wire.Verdict{
		Session: session, Author: author, Scope: in.Scope, Refs: refs,
		Decision: in.Decision, Summary: in.Summary, Severity: in.Severity,
	})
}

// LatestVerdict returns the newest recorded verdict of the session.
func (s *Service) LatestVerdict() (wire.Verdict, error) {
	return s.Store.LatestVerdict(s.Session)
}

// ListVerdicts returns every recorded verdict of the session, oldest first.
func (s *Service) ListVerdicts() ([]wire.Verdict, error) {
	return s.Store.ListVerdicts(s.Session)
}

// VerdictStore narrows the store surface the verdict use-cases need, so the
// service stays testable against a store stub.
type VerdictStore interface {
	SaveVerdict(v wire.Verdict) (wire.Verdict, error)
	ListVerdicts(session string) ([]wire.Verdict, error)
	LatestVerdict(session string) (wire.Verdict, error)
}

var _ VerdictStore = (*store.Store)(nil)
