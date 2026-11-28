package bundle

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestMarkdownWithCoverageAppendsTheMatrix(t *testing.T) {
	cov := &wire.CoverageReport{
		TaskID: "142",
		Rows: []wire.CoverageRow{
			{ID: "r1", Text: "Every visit shows its vet.", Verdict: wire.VerdictCovered,
				Tests: []wire.CoverageTest{{Name: "TestVisitDetailsShowVet"}}},
			{ID: "r2", Text: "Export the ledger as CSV.", Verdict: wire.VerdictMissing, Gap: "no test"},
		},
		Summary: wire.CoverageSummary{Total: 2, Covered: 1, Missing: 1},
	}
	md := MarkdownWithCoverage("turn", wire.Refs{From: "a", To: "b"}, nil, nil, cov)
	for _, want := range []string{
		"No comments.",
		"## Requirement coverage (semantic)",
		"Every visit shows its vet.",
		"TestVisitDetailsShowVet",
		"Export the ledger as CSV.",
		"2 total · 1 covered · 0 partial · 1 missing",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("bundle markdown misses %q:\n%s", want, md)
		}
	}
	plain := MarkdownWithCoverage("turn", wire.Refs{From: "a", To: "b"}, nil, nil, nil)
	if strings.Contains(plain, "Requirement coverage") {
		t.Fatalf("coverage section appeared without a report:\n%s", plain)
	}
	if b := BuildWithCoverage("turn", wire.Refs{From: "a", To: "b"}, nil, nil, cov); !strings.Contains(b.Markdown, "Requirement coverage") {
		t.Fatalf("bundle lost the coverage section: %+v", b)
	}
}
