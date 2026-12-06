package review

import (
	"reviewcli.dev/review/internal/bundle"
	"reviewcli.dev/review/internal/wire"
)

func (s *Service) BuildBundle(scope string) (wire.Bundle, error) {
	return s.BuildBundleScope(ScopeOf(scope))
}

// BuildBundleScope builds the bundle for a parameterised scope.
func (s *Service) BuildBundleScope(sp Scope) (wire.Bundle, error) {
	view, err := s.OpenScopeSpec(sp)
	if err != nil {
		return wire.Bundle{}, err
	}
	comments := make([]wire.Comment, 0, len(view.Comments))
	for _, c := range view.Comments {
		if c.State == wire.StatePending || c.State == wire.StateStale {
			comments = append(comments, c)
		}
	}
	var v *wire.Verdict
	if latest, err := s.Store.LatestVerdict(s.Session); err == nil {
		v = &latest
	}
	return bundle.BuildWithVerdict(sp.Kind, view.Refs, comments, view.APIContracts, v), nil
}

// BuildBundleWithCoverage appends the requirement coverage matrix to the
// bundle markdown.
func (s *Service) BuildBundleWithCoverage(scope string, cov *wire.CoverageReport) (wire.Bundle, error) {
	view, err := s.OpenScope(scope)
	if err != nil {
		return wire.Bundle{}, err
	}
	comments := make([]wire.Comment, 0, len(view.Comments))
	for _, c := range view.Comments {
		if c.State == wire.StatePending || c.State == wire.StateStale {
			comments = append(comments, c)
		}
	}
	var v *wire.Verdict
	if latest, err := s.Store.LatestVerdict(s.Session); err == nil {
		v = &latest
	}
	return bundle.BuildWithVerdictAndCoverage(scope, view.Refs, comments, view.APIContracts, cov, v), nil
}

func (s *Service) MarkSent(ids []string) error {
	for _, id := range ids {
		if _, err := s.UpdateComment(id, "", wire.StateSent); err != nil {
			return err
		}
	}
	return nil
}
