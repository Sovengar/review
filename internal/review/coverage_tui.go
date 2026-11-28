package review

import "reviewcli.dev/review/internal/wire"

// Coverage builds the semantic requirement coverage matrix for a tsk task,
// using the tests visible in the current scope.
func (s *Service) Coverage(scope, task string) (wire.CoverageReport, error) {
	return s.CoverageTask(scope, task, nil)
}
