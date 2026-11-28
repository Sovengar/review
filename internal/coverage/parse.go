// Package coverage maps the acceptance criteria of a task to the tests that
// exercise them. The pairing is heuristic: shared words of the requirement and
// the test name/body, plus identifiers from the changed lines. Every verdict
// carries the evidence it was made on, so a reader can reject a false link.
// No model call is required.
package coverage

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"

	"reviewcli.dev/review/internal/wire"
)

var bulletRe = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+(.+)$`)
var checklistRe = regexp.MustCompile(`^\s*\[[ xX]\]\s*`)
var mdHeadingRe = regexp.MustCompile(`^#{1,6}\s+(.+)$`)
var headingRe = regexp.MustCompile(`^[A-Z][A-Z0-9 /&_-]{2,}$`)
var emphasisRe = regexp.MustCompile("[`*_]+")

// ParseRequirements returns the ACCEPTANCE CRITERIA bullets of a task
// description, in order, each with a stable id derived from its own words.
// GOAL and VERIFICATION are context, not criteria.
func ParseRequirements(description string) (goal string, rows []wire.CoverageRow) {
	section := ""
	seenGoal := false
	for _, raw := range strings.Split(description, "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if m := mdHeadingRe.FindStringSubmatch(trimmed); m != nil {
			section = strings.ToUpper(strings.TrimSpace(m[1]))
			continue
		}
		if headingRe.MatchString(trimmed) {
			section = strings.ToUpper(trimmed)
			continue
		}
		switch section {
		case "GOAL":
			if !seenGoal {
				goal = trimmed
				seenGoal = true
			}
		case "ACCEPTANCE CRITERIA":
			m := bulletRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			text := cleanText(checklistRe.ReplaceAllString(m[1], ""))
			if text == "" {
				continue
			}
			rows = append(rows, wire.CoverageRow{
				ID:    requirementID(text),
				Text:  text,
				Tests: []wire.CoverageTest{},
			})
		}
	}
	return goal, rows
}

func cleanText(s string) string {
	s = emphasisRe.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(s), " ")
}

func requirementID(text string) string {
	sum := sha256.Sum256([]byte(strings.Join(Tokens(text), " ")))
	return "r" + hex.EncodeToString(sum[:])[:6]
}

var (
	featureRe  = regexp.MustCompile(`(?m)^\s*Feature:\s*(.+)$`)
	scenarioRe = regexp.MustCompile(`(?m)^\s*(Scenario Outline|Scenario|Example):\s*(.+)$`)
)

// ParseSpec reads a swe-workflow spec: a Gherkin behavior.feature (one
// requirement per scenario) or a markdown plan (bullets under ACCEPTANCE
// CRITERIA, or every bullet when that section is absent).
func ParseSpec(text string) (goal string, rows []wire.CoverageRow) {
	if looksGherkin(text) {
		return parseFeature(text)
	}
	goal, rows = ParseRequirements(text)
	if len(rows) > 0 {
		return goal, rows
	}
	return goal, bulletsAnywhere(text)
}

func looksGherkin(text string) bool {
	return featureRe.MatchString(text) && scenarioRe.MatchString(text)
}

func parseFeature(text string) (goal string, rows []wire.CoverageRow) {
	var current *wire.CoverageRow
	flush := func() {
		if current == nil {
			return
		}
		current.Detail = strings.TrimSpace(current.Detail)
		if current.Detail != "" {
			current.ID = requirementID(current.Text + " " + current.Detail)
		}
		rows = append(rows, *current)
		current = nil
	}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if m := featureRe.FindStringSubmatch(trimmed); m != nil {
			goal = cleanText(m[1])
			continue
		}
		if m := scenarioRe.FindStringSubmatch(trimmed); m != nil {
			flush()
			current = &wire.CoverageRow{
				Text:  cleanText(m[2]),
				Tests: []wire.CoverageTest{},
			}
			current.ID = requirementID(current.Text)
			continue
		}
		if current == nil || trimmed == "" {
			continue
		}
		if current.Detail != "" {
			current.Detail += " · "
		}
		current.Detail += trimmed
	}
	flush()
	return goal, rows
}

// bulletsAnywhere is the last resort for a markdown plan without an ACCEPTANCE
// CRITERIA heading: every bullet line becomes a requirement.
func bulletsAnywhere(text string) []wire.CoverageRow {
	var rows []wire.CoverageRow
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		m := bulletRe.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			continue
		}
		t := cleanText(checklistRe.ReplaceAllString(m[1], ""))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		rows = append(rows, wire.CoverageRow{ID: requirementID(t), Text: t, Tests: []wire.CoverageTest{}})
	}
	return rows
}
