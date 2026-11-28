package coverage

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"reviewcli.dev/review/internal/wire"
)

var stopWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "from": true, "that": true,
	"this": true, "into": true, "when": true, "then": true, "than": true, "each": true,
	"must": true, "will": true, "shall": true, "does": true, "doesn": true, "not": true,
	"yields": true, "yield": true, "gives": true, "give": true, "make": true, "makes": true,
	"also": true, "only": true, "same": true, "such": true, "they": true, "them": true,
	"there": true, "their": true, "what": true, "which": true, "where": true, "have": true,
	"has": true, "can": true, "may": true, "its": true, "it's": true, "our": true,
	"new": true, "one": true, "two": true, "all": true, "any": true, "none": true,
	// Go syntax words are shared by every test and prove nothing.
	"func": true, "return": true, "string": true, "var": true, "const": true,
	"type": true, "struct": true, "interface": true, "chan": true, "defer": true,
	"package": true, "import": true, "range": true, "else": true, "nil": true,
	"true": true, "false": true, "int": true, "bool": true, "byte": true, "rune": true,
	// Words that appear in almost every test and in almost every ticket.
	"test": true, "tests": true, "testing": true, "are": true, "was": true,
	"were": true, "been": true, "being": true, "use": true, "uses": true,
	"used": true, "using": true, "get": true, "gets": true, "got": true,
	"want": true, "wants": true, "expect": true, "expects": true, "should": true,
	"would": true, "could": true, "like": true, "just": true, "very": true,
	"more": true, "most": true, "other": true, "others": true, "some": true,
	"about": true, "after": true, "before": true, "over": true, "under": true,
	"again": true, "because": true, "while": true, "without": true, "within": true,
}

// canonical folds inflections and near synonyms so a ticket's verb can meet a
// test's verb. A shared word is a candidate, not proof.
var canonical = map[string]string{
	"adds": "add", "added": "add", "adding": "add", "create": "add", "creates": "add",
	"insert": "add", "inserts": "add", "new": "add",
	"delete": "remove", "deletes": "remove", "deleted": "remove", "drop": "remove",
	"drops": "remove", "clear": "remove", "clears": "remove", "cleared": "remove",
	"show": "render", "shows": "render", "shown": "render", "display": "render",
	"displays": "render", "renders": "render", "rendered": "render",
	"edit": "update", "edits": "update", "edited": "update", "change": "update",
	"changes": "update", "changed": "update", "update": "update", "updates": "update",
	"list": "list", "lists": "list", "listing": "list",
	"error": "fail", "errors": "fail", "fails": "fail", "failure": "fail",
	"test": "test", "tests": "test", "testing": "test",
}

// Tokens splits text into comparable content words: camel case and snake case
// are split, words are lowercased, stop words dropped and inflections folded.
func Tokens(s string) []string {
	var raw []string
	var word strings.Builder
	flush := func() {
		if word.Len() > 0 {
			raw = append(raw, word.String())
			word.Reset()
		}
	}
	prevLower := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if unicode.IsUpper(r) && prevLower {
				flush()
			}
			word.WriteRune(unicode.ToLower(r))
			prevLower = unicode.IsLower(r)
		default:
			flush()
			prevLower = false
		}
	}
	flush()
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, w := range raw {
		w = fold(w)
		if len(w) < 3 || stopWords[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	sort.Strings(out)
	return out
}

func fold(w string) string {
	if c, ok := canonical[w]; ok {
		return c
	}
	switch {
	case len(w) > 5 && strings.HasSuffix(w, "ing"):
		w = w[:len(w)-3]
	case len(w) > 4 && strings.HasSuffix(w, "ed"):
		w = w[:len(w)-2]
	case len(w) > 4 && strings.HasSuffix(w, "es"):
		w = w[:len(w)-2]
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
		w = w[:len(w)-1]
	}
	if c, ok := canonical[w]; ok {
		return c
	}
	return w
}

// Test is one discovered test with its body.
type Test struct {
	Name    string
	Path    string
	Kind    string
	Line    int
	Body    string
	Changed bool
}

// Match pairs each requirement with the tests that share evidence with it.
// changed holds identifiers taken from the added lines of the diff.
func Match(rows []wire.CoverageRow, tests []Test, changed map[string]bool) []wire.CoverageRow {
	type prepared struct {
		test   Test
		name   map[string]bool
		body   map[string]bool
		idents map[string]bool
		lines  []string
	}
	prep := make([]prepared, 0, len(tests))
	df := map[string]int{}
	for _, t := range tests {
		p := prepared{test: t, name: set(Tokens(t.Name)), body: set(Tokens(t.Body)), idents: map[string]bool{}, lines: strings.Split(t.Body, "\n")}
		for tok := range changed {
			if p.name[tok] || p.body[tok] {
				p.idents[tok] = true
			}
		}
		for tok := range p.name {
			df[tok]++
		}
		for tok := range p.body {
			if !p.name[tok] {
				df[tok]++
			}
		}
		prep = append(prep, p)
	}
	// weight rewards a word that only a few tests share. "render" in 150 of 300
	// tests is weak evidence; "vet" in 2 of 300 is strong.
	// Normalised to 0..1 so a one-test repository and a three-hundred-test one
	// use the same thresholds: 1 is "only this test shares the word".
	denom := math.Log(1 + float64(len(prep)))
	weight := func(tok string) float64 {
		if denom == 0 {
			return 0
		}
		return math.Log(1+float64(len(prep))/float64(df[tok]+1)) / denom
	}

	out := make([]wire.CoverageRow, 0, len(rows))
	for _, row := range rows {
		reqTok := Tokens(row.Text + " " + row.Detail)
		covered := make([]wire.CoverageTest, 0, 3)
		partial := make([]wire.CoverageTest, 0, 3)
		evidence := make([]string, 0, 6)
		for _, p := range prep {
			var nameHits, bodyHits, identHits []string
			for _, tok := range reqTok {
				if p.name[tok] {
					nameHits = append(nameHits, tok)
				}
				if p.body[tok] {
					bodyHits = append(bodyHits, tok)
				}
				if p.idents[tok] {
					identHits = append(identHits, tok)
				}
			}
			if len(nameHits) == 0 && len(bodyHits) < 2 {
				continue
			}
			score := 0.0
			for _, tok := range nameHits {
				score += 2 * weight(tok)
			}
			for _, tok := range bodyHits {
				score += weight(tok)
			}
			for _, tok := range identHits {
				score += weight(tok)
			}
			if score < 0.6 {
				continue
			}
			ct := wire.CoverageTest{
				ID:   p.test.Path + ":" + p.test.Name,
				Name: p.test.Name,
				Path: p.test.Path,
				Kind: p.test.Kind,
				New:  p.test.Changed,
			}
			why := make([]string, 0, 3)
			if len(nameHits) > 0 {
				why = append(why, "name shares "+quoteList(nameHits))
			}
			if len(bodyHits) > 0 {
				why = append(why, "body shares "+quoteList(bodyHits))
			}
			if len(identHits) > 0 {
				why = append(why, "changed lines use "+quoteList(identHits))
			}
			assertLine := assertionEvidence(p.lines, bodyHits, weight)
			if assertLine != "" {
				why = append(why, assertLine)
			}
			ct.Evidence = strings.Join(why, "; ")
			if len(nameHits) > 0 && len(bodyHits) >= 2 && score >= 1.2 && assertLine != "" {
				covered = append(covered, ct)
				evidence = append(evidence, p.test.Name+": "+ct.Evidence)
			} else if len(covered) == 0 {
				partial = append(partial, ct)
				evidence = append(evidence, p.test.Name+": "+ct.Evidence)
			}
			if len(covered) >= 3 {
				break
			}
		}
		switch {
		case len(covered) > 0:
			row.Verdict = wire.VerdictCovered
			row.Tests = covered
		case len(partial) > 0:
			row.Verdict = wire.VerdictPartial
			row.Tests = partial
			row.Gap = "a test touches this, but none of the matched tests names it and asserts it at once"
		default:
			row.Verdict = wire.VerdictMissing
			row.Tests = []wire.CoverageTest{}
			row.Gap = "no test name or body shares: " + quoteList(reqTok)
		}
		row.Evidence = evidence
		out = append(out, row)
	}
	return out
}

// assertionEvidence finds a body line that both mentions one of the matched
// words and looks like an assertion. A requirement covered only by words that
// never reach an assertion is executed, not proven.
func assertionEvidence(lines, hits []string, weight func(string) float64) string {
	markers := []string{"if ", "==", "!=", "Fatal", "Errorf", "Error(", "Fatalf", "assert", "want", "reflect.", "require."}
	best := ""
	bestWeight := 0.0
	for i, line := range lines {
		marker := false
		for _, m := range markers {
			if strings.Contains(line, m) {
				marker = true
				break
			}
		}
		if !marker {
			continue
		}
		for _, tok := range hits {
			if !strings.Contains(strings.ToLower(line), tok) {
				continue
			}
			if w := weight(tok); w > bestWeight {
				bestWeight = w
				best = "asserts at line " + strconv.Itoa(i+1) + ": " + strings.TrimSpace(line)
			}
		}
	}
	return best
}

func set(words []string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

func quoteList(words []string) string {
	if len(words) > 6 {
		words = words[:6]
	}
	quoted := make([]string, 0, len(words))
	for _, w := range words {
		quoted = append(quoted, `"`+w+`"`)
	}
	return strings.Join(quoted, ", ")
}
