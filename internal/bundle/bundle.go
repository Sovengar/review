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

func Build(scope string, refs wire.Refs, comments []wire.Comment) wire.Bundle {
	comments = append([]wire.Comment(nil), comments...)
	sortComments(comments)
	md := Markdown(scope, refs, comments)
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

func Markdown(scope string, refs wire.Refs, comments []wire.Comment) string {
	comments = append([]wire.Comment(nil), comments...)
	sortComments(comments)
	var b strings.Builder
	fmt.Fprintf(&b, "# Review bundle: %s\n\n", scope)
	fmt.Fprintf(&b, "Refs: `%s` → `%s`\n\n", refs.From, refs.To)
	if len(comments) == 0 {
		b.WriteString("No comments.\n")
		return b.String()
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
