package review

import (
	"fmt"

	"reviewcli.dev/review/internal/coverage"
	"reviewcli.dev/review/internal/wire"
)

// CoverageTask builds the semantic coverage matrix for a tsk task id read
// through `tsk show`. The tsk database is never opened.
func (s *Service) CoverageTask(scope, taskID string, profile []byte) (wire.CoverageReport, error) {
	task, err := coverage.LoadTask(taskID)
	if err != nil {
		return wire.CoverageReport{}, err
	}
	return s.CoverageText(scope, task.ID, task.Title, task.Description, profile)
}

// CoverageText builds the matrix from task text supplied by the caller.
func (s *Service) CoverageText(scope, taskID, title, description string, profile []byte) (wire.CoverageReport, error) {
	return s.coverageFrom(scope, taskID, title, description, profile, false)
}

// CoverageSpec builds the matrix from a swe-workflow spec: a Gherkin
// behavior.feature (one row per scenario) or a markdown plan.
func (s *Service) CoverageSpec(scope, id, title, text string, profile []byte) (wire.CoverageReport, error) {
	return s.coverageFrom(scope, id, title, text, profile, true)
}

// CoverageSpecRefs is CoverageSpec for an explicit commit range, which is what
// the swe pipeline has: a change base and its head, not a review snapshot.
func (s *Service) CoverageSpecRefs(from, to, id, title, text string, profile []byte) (wire.CoverageReport, error) {
	refs := wire.Refs{From: from, To: to}
	files, err := s.Repo.DiffFiles(from, to)
	if err != nil {
		return wire.CoverageReport{}, err
	}
	changed := make(map[string]wire.FileDiff, len(files))
	for _, f := range files {
		changed[f.Path] = f
	}
	return s.analyze("", id, title, text, refs, changed, profile, true)
}

func (s *Service) coverageFrom(scope, taskID, title, description string, profile []byte, spec bool) (wire.CoverageReport, error) {
	refs, err := s.Snapshots.ResolveScopeSpec(s.withTurnStart(ScopeOf(scope)))
	if err != nil {
		return wire.CoverageReport{}, err
	}
	files, err := s.Repo.DiffFiles(refs.From, refs.To)
	if err != nil {
		return wire.CoverageReport{}, err
	}
	changed := make(map[string]wire.FileDiff, len(files))
	for _, f := range files {
		changed[f.Path] = f
	}
	return s.analyze(scope, taskID, title, description, refs, changed, profile, spec)
}

func (s *Service) analyze(scope, taskID, title, description string, refs wire.Refs, changed map[string]wire.FileDiff, profile []byte, spec bool) (wire.CoverageReport, error) {
	report, err := coverage.Analyze(s.Repo, coverage.Options{
		TaskID:       taskID,
		TaskTitle:    title,
		Description:  description,
		Scope:        scope,
		Refs:         refs,
		ChangedFiles: changed,
		CoverProfile: profile,
		Spec:         spec,
	})
	if err == coverage.ErrNoCriteria {
		label := taskID
		if label == "" {
			label = "the supplied text"
		}
		return report, fmt.Errorf("task %s has no acceptance criteria bullets; add an ACCEPTANCE CRITERIA section with bullet lines", label)
	}
	return report, err
}
