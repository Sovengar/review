// Package bundle assembles the deterministic review bundle and the handoff file
// that is the only process contract with the Pi extension.
package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"reviewcli.dev/review/internal/coverage"
	"reviewcli.dev/review/internal/wire"
)

func commentRank(c wire.Comment) int {
	switch c.Scope {
	case wire.ScopeFile:
		return 0
	case wire.ScopeHunk:
		return 1
	default:
		return 2
	}
}

func sortComments(comments []wire.Comment) {
	sort.SliceStable(comments, func(i, j int) bool {
		if comments[i].Path != comments[j].Path {
			return comments[i].Path < comments[j].Path
		}
		if commentRank(comments[i]) != commentRank(comments[j]) {
			return commentRank(comments[i]) < commentRank(comments[j])
		}
		if comments[i].HunkFingerprint != comments[j].HunkFingerprint {
			return comments[i].HunkFingerprint < comments[j].HunkFingerprint
		}
		if comments[i].StartLine != comments[j].StartLine {
			return comments[i].StartLine < comments[j].StartLine
		}
		return comments[i].ID < comments[j].ID
	})
}

func Build(scope string, refs wire.Refs, comments []wire.Comment, contracts []wire.APIContract) wire.Bundle {
	return BuildWithVerdictAndCoverage(scope, refs, comments, contracts, nil, nil)
}

// BuildWithCoverage appends the semantic requirement coverage matrix.
func BuildWithCoverage(scope string, refs wire.Refs, comments []wire.Comment, contracts []wire.APIContract, cov *wire.CoverageReport) wire.Bundle {
	return BuildWithVerdictAndCoverage(scope, refs, comments, contracts, cov, nil)
}

// BuildWithVerdict appends the session's agent verdict section.
func BuildWithVerdict(scope string, refs wire.Refs, comments []wire.Comment, contracts []wire.APIContract, v *wire.Verdict) wire.Bundle {
	return BuildWithVerdictAndCoverage(scope, refs, comments, contracts, nil, v)
}

// BuildWithVerdictAndCoverage is the single bundle sink: it renders the
// comments, the optional agent verdict section and the optional requirement
// coverage matrix, and derives the bundle id from the full markdown.
func BuildWithVerdictAndCoverage(scope string, refs wire.Refs, comments []wire.Comment, contracts []wire.APIContract, cov *wire.CoverageReport, v *wire.Verdict) wire.Bundle {
	comments = append([]wire.Comment(nil), comments...)
	sortComments(comments)
	md := MarkdownWithVerdictAndCoverage(scope, refs, comments, contracts, cov, v)
	sum := sha256.Sum256([]byte(scope + "\x00" + refs.From + "\x00" + refs.To + "\x00" + md))
	if comments == nil {
		comments = []wire.Comment{}
	}
	return wire.Bundle{
		BundleID: hex.EncodeToString(sum[:])[:16],
		Scope:    scope,
		Refs:     refs,
		Markdown: md,
		Comments: comments,
	}
}

func authorOf(c wire.Comment) string {
	if c.Author == "" {
		return wire.AuthorUser
	}
	return c.Author
}

func Markdown(scope string, refs wire.Refs, comments []wire.Comment, contracts []wire.APIContract) string {
	return MarkdownWithVerdictAndCoverage(scope, refs, comments, contracts, nil, nil)
}

// MarkdownWithCoverage renders the bundle and, when given, the requirement
// coverage matrix.
func MarkdownWithCoverage(scope string, refs wire.Refs, comments []wire.Comment, contracts []wire.APIContract, cov *wire.CoverageReport) string {
	return MarkdownWithVerdictAndCoverage(scope, refs, comments, contracts, cov, nil)
}

// MarkdownWithVerdict renders the bundle and, when given, the agent verdict.
func MarkdownWithVerdict(scope string, refs wire.Refs, comments []wire.Comment, contracts []wire.APIContract, v *wire.Verdict) string {
	return MarkdownWithVerdictAndCoverage(scope, refs, comments, contracts, nil, v)
}

// MarkdownWithVerdictAndCoverage is the single markdown sink.
func MarkdownWithVerdictAndCoverage(scope string, refs wire.Refs, comments []wire.Comment, contracts []wire.APIContract, cov *wire.CoverageReport, v *wire.Verdict) string {
	body := commentsMarkdown(scope, refs, comments, contracts, cov != nil, v)
	if cov != nil {
		body = strings.TrimRight(body, "\n") + "\n\n" + coverage.Markdown(*cov)
	}
	return body
}

func commentsMarkdown(scope string, refs wire.Refs, comments []wire.Comment, contracts []wire.APIContract, keepOpen bool, v *wire.Verdict) string {
	comments = append([]wire.Comment(nil), comments...)
	sortComments(comments)
	var b strings.Builder
	fmt.Fprintf(&b, "# Review bundle: %s\n\n", scope)
	fmt.Fprintf(&b, "Refs: `%s` → `%s`\n\n", refs.From, refs.To)
	writeAPIContract(&b, contracts)
	writeVerdict(&b, v)
	if len(comments) == 0 {
		b.WriteString("No comments.\n")
		if !keepOpen {
			return b.String()
		}
		return b.String() + "\n"
	}

	byID := make(map[string]wire.Comment, len(comments))
	children := make(map[string][]wire.Comment)
	for _, c := range comments {
		byID[c.ID] = c
	}
	for _, c := range comments {
		if c.ParentID != "" {
			if _, ok := byID[c.ParentID]; ok {
				children[c.ParentID] = append(children[c.ParentID], c)
				continue
			}
		}
	}
	rootOf := func(c wire.Comment) wire.Comment {
		seen := map[string]bool{}
		for c.ParentID != "" && !seen[c.ParentID] {
			seen[c.ParentID] = true
			parent, ok := byID[c.ParentID]
			if !ok {
				break
			}
			c = parent
		}
		return c
	}

	var userRoots, agentRoots []wire.Comment
	for _, c := range comments {
		if c.ParentID != "" {
			if _, ok := byID[c.ParentID]; ok {
				continue
			}
		}
		root := rootOf(c)
		if authorOf(root) == wire.AuthorAgent {
			agentRoots = append(agentRoots, root)
		} else {
			userRoots = append(userRoots, root)
		}
	}
	// De-duplicate roots while preserving the sorted order.
	dedupe := func(in []wire.Comment) []wire.Comment {
		seen := map[string]bool{}
		out := make([]wire.Comment, 0, len(in))
		for _, c := range in {
			key := c.ID
			if key == "" {
				key = c.Path + "\x00" + c.HunkFingerprint + "\x00" + fmt.Sprint(c.StartLine) + "\x00" + c.Body
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, c)
		}
		return out
	}
	userRoots, agentRoots = dedupe(userRoots), dedupe(agentRoots)

	var render func(c wire.Comment, depth int)
	render = func(c wire.Comment, depth int) {
		c.Author = authorOf(c)
		prefix := strings.Repeat("#", minInt(3+depth, 6))
		if depth == 0 {
			switch c.Scope {
			case wire.ScopeFile:
				fmt.Fprintf(&b, "%s file comment (scope: file)\n\n", prefix)
			case wire.ScopeHunk:
				fmt.Fprintf(&b, "%s hunk `%s` (scope: hunk)\n\n", prefix, c.HunkFingerprint)
			default:
				fmt.Fprintf(&b, "%s line %d-%d (scope: line, %s)\n\n", prefix, c.StartLine, c.EndLine, c.Side)
			}
		} else {
			fmt.Fprintf(&b, "%s ↳ reply\n\n", prefix)
		}
		fmt.Fprintf(&b, "Author: **%s**\n\n", c.Author)
		if c.State == wire.StateStale {
			b.WriteString("*stale anchor — original location shown*\n\n")
		}
		if c.SelectedText != "" {
			fmt.Fprintf(&b, "```\n%s\n```\n\n", c.SelectedText)
		}
		b.WriteString(c.Body)
		b.WriteString("\n\n")
		for _, child := range children[c.ID] {
			render(child, depth+1)
		}
	}

	writeRoots := func(roots []wire.Comment) {
		currentPath := ""
		for _, root := range roots {
			if root.Path != currentPath {
				if currentPath != "" {
					b.WriteString("\n")
				}
				fmt.Fprintf(&b, "## %s\n\n", root.Path)
				currentPath = root.Path
			}
			render(root, 0)
		}
	}
	writeRoots(userRoots)
	if len(agentRoots) > 0 {
		if len(userRoots) > 0 {
			b.WriteString("\n")
		}
		b.WriteString("## Agent notes\n\n")
		writeRoots(agentRoots)
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// writeAPIContract appends the API contract section. It stays silent when the
// change carries no spec, so an ordinary review is byte-identical to before.
func writeAPIContract(b *strings.Builder, contracts []wire.APIContract) {
	if len(contracts) == 0 {
		return
	}
	contracts = append([]wire.APIContract(nil), contracts...)
	sort.SliceStable(contracts, func(i, j int) bool { return contracts[i].Path < contracts[j].Path })
	b.WriteString("## API contract\n\n")
	for _, c := range contracts {
		if c.Err != "" {
			fmt.Fprintf(b, "`%s` — could not compare: %s\n\n", c.Path, c.Err)
			continue
		}
		fmt.Fprintf(b, "`%s` — %d breaking, %d non-breaking\n\n", c.Path, len(c.Breaking), len(c.NonBreaking))
		for _, ch := range c.Breaking {
			fmt.Fprintf(b, "- **breaking** `%s` %s", ch.ID, ch.Text)
			if ch.Pointer != "" {
				fmt.Fprintf(b, " (`%s`)", ch.Pointer)
			}
			b.WriteString("\n")
		}
		if len(c.Breaking) > 0 {
			b.WriteString("\n")
		}
	}
}

// writeVerdict appends the agent verdict section. It stays silent when no
// verdict was recorded, so a user-led review bundle is byte-identical to
// before the agent-led review type existed.
func writeVerdict(b *strings.Builder, v *wire.Verdict) {
	if v == nil {
		return
	}
	author := v.Author
	if author == "" {
		author = wire.AuthorAgent
	}
	b.WriteString("## Agent verdict\n\n")
	fmt.Fprintf(b, "Decision: **%s** (author: %s", v.Decision, author)
	if v.Scope != "" {
		fmt.Fprintf(b, ", scope: %s", v.Scope)
	}
	b.WriteString(")\n\n")
	if v.Refs.From != "" || v.Refs.To != "" {
		fmt.Fprintf(b, "Refs: `%s` -> `%s\n\n", v.Refs.From, v.Refs.To)
	}
	parts := make([]string, 0, 4)
	for _, key := range []string{"critical", "high", "medium", "low"} {
		parts = append(parts, fmt.Sprintf("%s %d", key, v.Severity[key]))
	}
	fmt.Fprintf(b, "Severity: %s\n\n", strings.Join(parts, " - "))
	if v.Summary != "" {
		b.WriteString(v.Summary)
		b.WriteString("\n\n")
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func NewHandoff(action, delivery string, b wire.Bundle) (wire.Handoff, error) {
	if action != wire.ActionSend && action != wire.ActionCancel {
		return wire.Handoff{}, fmt.Errorf("invalid handoff action %q", action)
	}
	if delivery == "" {
		delivery = wire.DeliverySend
	}
	switch delivery {
	case wire.DeliverySend, wire.DeliverySteer, wire.DeliveryFollowUp:
	default:
		return wire.Handoff{}, fmt.Errorf("invalid delivery %q", delivery)
	}
	comments := b.Comments
	if comments == nil {
		comments = []wire.Comment{}
	}
	rec := wire.Handoff{
		V: wire.Version, Type: "handoff", ID: wire.NewID(),
		TS:     time.Now().UTC().Format(time.RFC3339Nano),
		Action: action, Delivery: delivery, BundleID: b.BundleID,
		Markdown: b.Markdown, Comments: comments,
	}
	return rec, nil
}

// WriteHandoff writes tmp+rename in the target directory. The destination is
// either absent, the previous complete file, or the new complete file.
func WriteHandoff(path string, h wire.Handoff) error {
	data, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".handoff-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func ReadHandoff(path string) (wire.Handoff, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return wire.Handoff{}, err
	}
	var h wire.Handoff
	if err := json.Unmarshal(data, &h); err != nil {
		return wire.Handoff{}, fmt.Errorf("unparsable handoff: %w", err)
	}
	if h.V != wire.Version {
		return wire.Handoff{}, fmt.Errorf("unsupported handoff version %d", h.V)
	}
	if h.Action != wire.ActionSend && h.Action != wire.ActionCancel {
		return wire.Handoff{}, errors.New("handoff has invalid action")
	}
	return h, nil
}

func DeliveryOrDefault(d string) string {
	if d == "" {
		return wire.DeliverySend
	}
	return d
}
