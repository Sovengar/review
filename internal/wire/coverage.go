package wire

// Coverage report records: which tests pin each acceptance criterion of a task.
// This is semantic coverage. A line-coverage number is a separate signal and
// travels in LineCoverage only when the caller measured one.

const (
	VerdictCovered = "covered"
	VerdictPartial = "partial"
	VerdictMissing = "missing"
)

// CoverageTest is one test matched to a requirement.
type CoverageTest struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	New      bool   `json:"new,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// CoverageRow is one requirement and its verdict.
type CoverageRow struct {
	ID       string         `json:"id"`
	Text     string         `json:"text"`
	Detail   string         `json:"detail,omitempty"`
	Verdict  string         `json:"verdict"`
	Tests    []CoverageTest `json:"tests"`
	Evidence []string       `json:"evidence"`
	Gap      string         `json:"gap,omitempty"`
}

// CoverageSummary counts verdicts.
type CoverageSummary struct {
	Total   int `json:"total"`
	Covered int `json:"covered"`
	Partial int `json:"partial"`
	Missing int `json:"missing"`
}

// CoverageReport is the full matrix for one task and one review scope.
type CoverageReport struct {
	Envelope
	TaskID       string          `json:"taskId"`
	TaskTitle    string          `json:"taskTitle,omitempty"`
	Goal         string          `json:"goal,omitempty"`
	Scope        string          `json:"scope"`
	Refs         Refs            `json:"refs"`
	Rows         []CoverageRow   `json:"rows"`
	Summary      CoverageSummary `json:"summary"`
	LineCoverage string          `json:"lineCoverage,omitempty"`
	Notes        []string        `json:"notes,omitempty"`
}

func (CoverageReport) RecordType() string { return "coverage" }
