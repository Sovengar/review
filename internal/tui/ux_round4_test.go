package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestEnterOpensSelectedFileCollapsesExplorerAndFocusesDiff(t *testing.T) {
	_, m := fixture(t)
	m.State.HiddenFiles = false
	m.State.HiddenContent = false
	m.State.Focus = PaneFiles
	m.State.FileCursor = 1
	want := m.selectedPath()
	m.Update(KeyMsg{Key: "enter"})
	if m.State.File.Path != want {
		t.Fatalf("enter loaded %q, want %q", m.State.File.Path, want)
	}
	if !m.State.HiddenFiles || m.State.HiddenContent {
		t.Fatalf("enter should collapse only the explorer: hiddenFiles=%v hiddenContent=%v", m.State.HiddenFiles, m.State.HiddenContent)
	}
	if m.State.Focus != PaneContent {
		t.Fatalf("enter should focus the diff pane, focus=%v", m.State.Focus)
	}
	frame := Render(m.State)
	if strings.Contains(frame, "Explorer") {
		t.Fatalf("explorer still visible after enter:\n%s", frame)
	}
}

func TestCommentsOverlayDoesNotShrinkExplorerOrDiffWidths(t *testing.T) {
	_, m := fixture(t)
	m.State.Width, m.State.Height = 120, 30
	m.State.HiddenQueue = true
	closed := stripANSIForLog(Render(m.State))
	m.State.HiddenQueue = false
	opened := stripANSIForLog(Render(m.State))

	if strings.Contains(closed, "Comments 1") {
		t.Fatal("comments overlay should be hidden by default")
	}
	if !strings.Contains(opened, "Comments 1") {
		t.Fatalf("comments overlay did not open:\n%s", opened)
	}

	closedLine, openLine := "", ""
	for _, line := range strings.Split(closed, "\n") {
		if strings.Contains(line, "Explorer") && strings.Contains(line, "a.txt") {
			closedLine = line
		}
	}
	for _, line := range strings.Split(opened, "\n") {
		if strings.Contains(line, "Explorer") && strings.Contains(line, "a.txt") {
			openLine = line
		}
	}
	if closedLine == "" || openLine == "" {
		t.Fatalf("could not find pane borders closed=%q open=%q", closedLine, openLine)
	}
	if strings.Index(closedLine, "Explorer") != strings.Index(openLine, "Explorer") ||
		strings.Index(closedLine, "a.txt") != strings.Index(openLine, "a.txt") {
		t.Fatalf("comments overlay changed pane widths:\nclosed=%q\nopen=%q", closedLine, openLine)
	}
}

func TestEExpandsExplorerFromDiffAndCommentsOverlay(t *testing.T) {
	_, m := fixture(t)
	m.State.HiddenFiles = true
	m.State.HiddenContent = false
	m.State.Focus = PaneContent
	m.Update(KeyMsg{Key: "e"})
	if m.State.HiddenFiles || m.State.Focus != PaneFiles {
		t.Fatalf("e from diff should expand and focus explorer: hidden=%v focus=%v", m.State.HiddenFiles, m.State.Focus)
	}
	m.Update(KeyMsg{Key: "e"})
	if !m.State.HiddenFiles || m.State.Focus != PaneContent {
		t.Fatalf("e from explorer should collapse it and focus diff: hidden=%v focus=%v", m.State.HiddenFiles, m.State.Focus)
	}

	m.State.HiddenQueue = false
	m.State.Focus = PaneQueue
	m.Update(KeyMsg{Key: "e"})
	if m.State.HiddenFiles || m.State.Focus != PaneFiles {
		t.Fatalf("e from comments should expand and focus explorer: hidden=%v focus=%v", m.State.HiddenFiles, m.State.Focus)
	}
}

func TestNewKeybindDescriptionsAndRemovedKeys(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneContent
	m.State.Width, m.State.Height = 200, 40
	text := keybindText(m.State)
	for _, want := range []string{
		"c comment line/hunk", "C comment file", "E edit", "e explorer",
		"Q comments", "tab scope",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("keybind bar missing %q: %q", want, text)
		}
	}
	for _, stale := range []string{"O edit", "E content", "1/2/3 scope", "tab focus"} {
		if strings.Contains(text, stale) {
			t.Fatalf("stale keybind %q remains: %q", stale, text)
		}
	}
	frame := Render(m.State)
	for _, stale := range []string{"O edit", "E content", "1/2/3 scope", "tab focus"} {
		if strings.Contains(frame, stale) {
			t.Fatalf("stale keybind %q rendered in frame", stale)
		}
	}
}

func TestScopeCycleWithTabAndNumberKeysIgnored(t *testing.T) {
	_, m := scopeFixture(t)
	order := []string{"session", "workingtree", "turn", "session"}
	for _, want := range order {
		m.Update(KeyMsg{Key: "tab"})
		if m.State.Scope != want {
			t.Fatalf("tab reached %q, want %q", m.State.Scope, want)
		}
	}
	for _, key := range []string{"1", "2", "3"} {
		before := m.State.Scope
		m.Update(KeyMsg{Key: key})
		if m.State.Scope != before {
			t.Fatalf("%s changed scope from %q to %q", key, before, m.State.Scope)
		}
	}
}

func TestEditorTargetTracksExactContentLine(t *testing.T) {
	_, m := fixture(t)
	m.State.Focus = PaneContent
	m.State.File = wire.File{Path: "a.txt", Lines: []wire.FileLine{{N: 1, Text: "one"}, {N: 2, Text: "two"}}}
	m.State.LineCursor = 1
	path, line, err := m.EditorTarget()
	if err != nil || path != "a.txt" || line != 2 {
		t.Fatalf("editor target=%q,%d,%v", path, line, err)
	}
}
