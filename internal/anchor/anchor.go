// Package anchor is a pure reanchoring function: it takes a comment and file
// content and decides whether the comment can be placed uniquely.
package anchor

import (
	"strings"

	"reviewcli.dev/review/internal/wire"
)

// Reanchor returns the new line range and whether the comment was placed.
// Ambiguity (more than one candidate) is never resolved by picking one.
func Reanchor(c wire.Comment, content string) (start, end int, ok bool) {
	if c.SelectedText == "" {
		return 0, 0, false
	}
	before := strings.TrimSuffix(c.ContextBefore, "\n")
	after := strings.TrimSuffix(c.ContextAfter, "\n")
	var candidates [][2]int
	for off := 0; ; {
		i := strings.Index(content[off:], c.SelectedText)
		if i < 0 {
			break
		}
		i += off
		if matchesContext(content, i, len(c.SelectedText), before, after) {
			s := lineAt(content, i)
			e := s + strings.Count(c.SelectedText, "\n")
			candidates = append(candidates, [2]int{s, e})
		}
		off = i + len(c.SelectedText)
	}
	if len(candidates) == 1 {
		return candidates[0][0], candidates[0][1], true
	}
	if len(candidates) > 1 {
		return 0, 0, false
	}
	if before == "" || after == "" {
		return 0, 0, false
	}
	// The commented text changed, but the surrounding context still identifies
	// one equivalent region.
	var contexts [][2]int
	for off := 0; ; {
		i := strings.Index(content[off:], before)
		if i < 0 {
			break
		}
		i += off
		rest := i + len(before)
		j := strings.Index(content[rest:], after)
		if j >= 0 {
			j += rest
			// If the region vanished entirely, the two context lines become
			// adjacent. That is a deletion, not a movable equivalent region.
			if strings.TrimSpace(content[rest:j]) != "" {
				contexts = append(contexts, [2]int{i, j})
			}
		}
		off = i + len(before)
	}
	if len(contexts) != 1 {
		return 0, 0, false
	}
	pair := contexts[0]
	s := lineAt(content, pair[0]+len(before))
	if pair[0]+len(before) < len(content) && content[pair[0]+len(before)] == '\n' {
		s++
	}
	e := lineAt(content, pair[1]) - 1
	if e < s {
		e = s
	}
	return s, e, true
}

func lineAt(content string, off int) int {
	if off > len(content) {
		off = len(content)
	}
	return strings.Count(content[:off], "\n") + 1
}

func matchesContext(content string, at, selLen int, before, after string) bool {
	if before != "" {
		prefix := strings.TrimSuffix(content[:at], "\n")
		if prefix != before && !strings.HasSuffix(prefix, "\n"+before) {
			return false
		}
	}
	if after != "" {
		rest := strings.TrimPrefix(content[at+selLen:], "\n")
		if rest != after && !strings.HasPrefix(rest, after+"\n") {
			return false
		}
	}
	return true
}
