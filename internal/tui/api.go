package tui

import (
	"fmt"

	"reviewcli.dev/review/internal/wire"
)

// contractFor returns the API contract of one path, if the change carries one.
// It is a pure lookup: the TUI never runs the differ, it projects the view.
func contractFor(v wire.View, path string) (wire.APIContract, bool) {
	for _, c := range v.APIContracts {
		if c.Path == path {
			return c, true
		}
	}
	return wire.APIContract{}, false
}

// apiBadge is the explorer marker: [!N] when the change breaks the contract,
// [+N] when it only adds to it. It stays short because the explorer column is
// narrow; the content pane spells the entries out. No entry means no noise.
func apiBadge(c wire.APIContract, t theme) string {
	switch {
	case c.Err != "":
		return t.fg(cDel).Render(" [?]")
	case len(c.Breaking) > 0:
		return t.fg(cDel).Render(fmt.Sprintf(" [!%d]", len(c.Breaking)))
	case len(c.NonBreaking) > 0:
		return t.fg(cAdd).Render(fmt.Sprintf(" [+%d]", len(c.NonBreaking)))
	default:
		return ""
	}
}

const maxAPIDetailEntries = 6

// apiDetailLines is the non-modal detail block shown at the top of the content
// pane for a spec file: one summary line plus one row per breaking entry.
func apiDetailLines(c wire.APIContract, t theme) []contentLine {
	if c.Err != "" {
		return []contentLine{{text: t.bold(cDel).Render("API contract  ") + t.fg(cDel).Render(c.Err)}}
	}
	if len(c.Breaking) == 0 && len(c.NonBreaking) == 0 {
		return nil
	}
	header := fmt.Sprintf("API contract  %d breaking · %d non-breaking", len(c.Breaking), len(c.NonBreaking))
	colour := cAdd
	if len(c.Breaking) > 0 {
		colour = cDel
	}
	out := []contentLine{{text: t.bold(colour).Render(header)}}
	for i, ch := range c.Breaking {
		if i == maxAPIDetailEntries {
			out = append(out, contentLine{text: t.fg(cDim).Render(fmt.Sprintf("  … %d more breaking", len(c.Breaking)-i))})
			break
		}
		where := ch.Pointer
		if where == "" {
			where = ch.Path
		}
		line := "  ✖ "
		if where != "" {
			line += where + "  "
		}
		line += ch.Text
		out = append(out, contentLine{text: t.fg(cDel).Render(line)})
	}
	return out
}
