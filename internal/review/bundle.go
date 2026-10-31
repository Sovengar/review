package review

import (
	"reviewcli.dev/review/internal/bundle"
	"reviewcli.dev/review/internal/wire"
)

func (s *Service) BuildBundle(scope string) (wire.Bundle, error) {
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
	return bundle.Build(scope, view.Refs, comments), nil
}

func (s *Service) MarkSent(ids []string) error {
	for _, id := range ids {
		if _, err := s.UpdateComment(id, "", wire.StateSent); err != nil {
			return err
		}
	}
	return nil
}
