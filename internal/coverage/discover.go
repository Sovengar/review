package coverage

import (
	"regexp"
	"strconv"
	"strings"

	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/wire"
)

var testFuncRe = regexp.MustCompile(`(?m)^func (Test[A-Za-z0-9_]*)\s*\(`)
var nextFuncRe = regexp.MustCompile(`(?m)^func `)
var identRe = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]{2,}`)

// DiscoverTests lists the Go tests visible at ref whose package or body has a
// relation to the change: a changed test file, a test in a package that the
// diff touched, or a test that mentions an identifier added by the diff.
// changedFiles maps a path to its diff.
func DiscoverTests(repo *gitx.Repo, ref string, changedFiles map[string]wire.FileDiff) ([]Test, error) {
	files, err := repo.TreeFiles(ref)
	if err != nil {
		return nil, err
	}
	changedDirs := map[string]bool{}
	for path := range changedFiles {
		changedDirs[dirOf(path)] = true
	}
	idents := ChangedIdentifiers(changedFiles)

	var tests []Test
	for _, f := range files {
		if f.Binary || f.TooLarge || !strings.HasSuffix(f.Path, "_test.go") {
			continue
		}
		data, err := repo.ReadBlob(ref, f.Path)
		if err != nil {
			continue
		}
		src := string(data)
		touchesChange := changedDirs[dirOf(f.Path)] || changedFiles[f.Path].Path != ""
		for _, t := range parseTests(f.Path, src) {
			t.Changed = touchesChange && changedFiles[f.Path].Path != ""
			if !touchesChange && !sharesIdentifier(t, idents) {
				continue
			}
			tests = append(tests, t)
		}
	}
	return tests, nil
}

func dirOf(path string) string {
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[:i]
	}
	return "."
}

func parseTests(path, src string) []Test {
	matches := testFuncRe.FindAllStringSubmatchIndex(src, -1)
	out := make([]Test, 0, len(matches))
	for i, m := range matches {
		end := len(src)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		} else if next := nextFuncRe.FindStringIndex(src[m[0]+1:]); next != nil {
			end = m[0] + 1 + next[0]
		}
		name := src[m[2]:m[3]]
		line := 1 + strings.Count(src[:m[0]], "\n")
		out = append(out, Test{
			Name: name,
			Path: path,
			Kind: "unit",
			Line: line,
			Body: src[m[0]:end],
		})
	}
	return out
}

// ChangedIdentifiers collects the identifiers that the added lines of the diff
// introduce. They are one more piece of evidence a test can share.
func ChangedIdentifiers(files map[string]wire.FileDiff) map[string]bool {
	out := map[string]bool{}
	for _, f := range files {
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.Kind == "-" {
					continue
				}
				for _, id := range identRe.FindAllString(l.Text, -1) {
					for _, tok := range Tokens(id) {
						out[tok] = true
					}
				}
			}
		}
	}
	return out
}

func sharesIdentifier(t Test, idents map[string]bool) bool {
	for _, tok := range Tokens(t.Name + " " + t.Body) {
		if idents[tok] {
			return true
		}
	}
	return false
}

// CoverageOfProfile returns the total statement percentage of a Go cover
// profile, or "" when the profile cannot be read. Line coverage is reported
// beside the semantic matrix, never as a verdict.
func CoverageOfProfile(data []byte) string {
	total, covered := 0, 0
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		stmts, err1 := strconv.Atoi(fields[len(fields)-2])
		count, err2 := strconv.Atoi(fields[len(fields)-1])
		if err1 != nil || err2 != nil {
			continue
		}
		total += stmts
		if count > 0 {
			covered += stmts
		}
	}
	if total == 0 {
		return ""
	}
	pct := float64(covered) * 100 / float64(total)
	return strconv.FormatFloat(pct, 'f', 1, 64) + "% of statements"
}
