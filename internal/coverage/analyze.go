package coverage

import (
	"errors"
	"fmt"
	"time"

	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/wire"
)

// ErrNoCriteria marks a task whose description has no ACCEPTANCE CRITERIA
// bullets. Callers turn it into a clear message, never a panic.
var ErrNoCriteria = errors.New("no acceptance criteria bullets found")

// Options is everything Analyze needs. Refs and ChangedFiles come from the
// review scope, so the matrix always describes the diff under review.
type Options struct {
	TaskID       string
	TaskTitle    string
	Description  string
	Scope        string
	Refs         wire.Refs
	ChangedFiles map[string]wire.FileDiff
	CoverProfile []byte
	// Spec marks a swe-workflow spec as the source: Gherkin scenarios or a
	// markdown plan, instead of a tsk task description.
	Spec bool
}

// Analyze builds the semantic coverage report for one task and one scope.
func Analyze(repo *gitx.Repo, opts Options) (wire.CoverageReport, error) {
	goal, rows := ParseRequirements(opts.Description)
	if opts.Spec {
		goal, rows = ParseSpec(opts.Description)
	}
	report := wire.CoverageReport{
		Envelope:  wire.Envelope{V: wire.Version, Type: "coverage", TS: time.Now().UTC().Format(time.RFC3339)},
		TaskID:    opts.TaskID,
		TaskTitle: opts.TaskTitle,
		Goal:      goal,
		Scope:     opts.Scope,
		Refs:      opts.Refs,
		Rows:      rows,
		Notes: []string{
			"Semantic coverage: each verdict says whether a test names and asserts the criterion. Line coverage is a separate signal.",
			"Heuristic links: confirm each verdict against the cited test name, evidence and assertion line.",
		},
	}
	if len(rows) == 0 {
		return report, ErrNoCriteria
	}

	tests, err := DiscoverTests(repo, opts.Refs.To, opts.ChangedFiles)
	if err != nil {
		return report, fmt.Errorf("discover tests: %w", err)
	}
	if len(tests) == 0 {
		report.Notes = append(report.Notes, "No Go tests were found that relate to this change.")
	}
	report.Rows = Match(rows, tests, ChangedIdentifiers(opts.ChangedFiles))
	for _, row := range report.Rows {
		report.Summary.Total++
		switch row.Verdict {
		case wire.VerdictCovered:
			report.Summary.Covered++
		case wire.VerdictPartial:
			report.Summary.Partial++
		default:
			report.Summary.Missing++
		}
	}
	if len(opts.CoverProfile) > 0 {
		if pct := CoverageOfProfile(opts.CoverProfile); pct != "" {
			report.LineCoverage = pct
			report.Notes = append(report.Notes, "Line coverage above is a separate measurement from the verdicts.")
		}
	}
	return report, nil
}
