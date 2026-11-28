package coverage

import (
	"fmt"
	"strings"

	"reviewcli.dev/review/internal/wire"
)

// Markdown renders the matrix for the review bundle.
func Markdown(r wire.CoverageReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Requirement coverage (semantic)\n\n")
	title := r.TaskID
	if r.TaskTitle != "" {
		title += " · " + r.TaskTitle
	}
	if title != "" {
		fmt.Fprintf(&b, "Task: %s\n\n", title)
	}
	fmt.Fprintf(&b, "Refs: `%s` → `%s`\n\n", r.Refs.From, r.Refs.To)
	for _, note := range r.Notes {
		fmt.Fprintf(&b, "> %s\n", note)
	}
	b.WriteString("\n")
	b.WriteString("| # | Requirement | Verdict | Tests | Evidence |\n")
	b.WriteString("|---|---|---|---|---|\n")
	for i, row := range r.Rows {
		names := make([]string, 0, len(row.Tests))
		for _, t := range row.Tests {
			names = append(names, t.Name)
		}
		evidence := strings.Join(row.Evidence, "; ")
		if evidence == "" && row.Gap != "" {
			evidence = row.Gap
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %s | %s |\n",
			i+1, cell(row.Text), row.Verdict, cell(strings.Join(names, ", ")), cell(evidence))
	}
	fmt.Fprintf(&b, "\n**Summary**: %d total · %d covered · %d partial · %d missing\n",
		r.Summary.Total, r.Summary.Covered, r.Summary.Partial, r.Summary.Missing)
	if r.LineCoverage != "" {
		fmt.Fprintf(&b, "\nLine coverage (separate signal): %s\n", r.LineCoverage)
	}
	return b.String()
}

func cell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
