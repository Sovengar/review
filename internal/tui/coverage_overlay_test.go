package tui

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestCoverageOverlayShowsMatrixAndLeavesTheDiffWidth(t *testing.T) {
	svc, m := fixture(t)
	svc.coverage = wire.CoverageReport{
		TaskID: "142",
		Rows: []wire.CoverageRow{
			{ID: "r1", Text: "Every visit shows its vet.", Verdict: wire.VerdictCovered,
				Tests: []wire.CoverageTest{{Name: "TestVisitDetailsShowVet"}}},
			{ID: "r2", Text: "Export the ledger as CSV.", Verdict: wire.VerdictMissing},
		},
		Summary: wire.CoverageSummary{Total: 2, Covered: 1, Missing: 1},
	}
	m.State.TaskID = "142"
	m.State.Width, m.State.Height = 120, 40
	base := Render(m.State)

	m.Update(KeyMsg{Key: "T"})
	if !m.State.ShowCoverage {
		t.Fatal("T did not open the tests overlay")
	}
	frame := Render(m.State)
	if !strings.Contains(frame, "Tests") || !strings.Contains(frame, "Every visit shows its vet.") {
		t.Fatalf("overlay content missing:\n%s", frame)
	}
	if !strings.Contains(frame, "1 covered") || !strings.Contains(frame, "1 missing") {
		t.Fatalf("summary missing:\n%s", frame)
	}
	if got, want := strings.Count(frame, "\n"), strings.Count(base, "\n"); got != want {
		t.Fatalf("overlay changed the frame height: %d vs %d", got, want)
	}
	width := func(s string) int {
		lines := strings.Split(s, "\n")
		if len(lines) < 2 {
			return 0
		}
		return len([]rune(lines[1]))
	}
	if width(frame) != width(base) {
		t.Fatalf("overlay changed the diff width: %d vs %d", width(frame), width(base))
	}

	m.Update(KeyMsg{Key: "T"})
	if m.State.ShowCoverage {
		t.Fatal("T did not close the tests overlay")
	}
}

func TestCoverageOverlayWithoutTaskExplainsItself(t *testing.T) {
	_, m := fixture(t)
	m.State.Width, m.State.Height = 120, 40
	m.Update(KeyMsg{Key: "T"})
	frame := Render(m.State)
	if !strings.Contains(frame, "--task") {
		t.Fatalf("missing hint for a task-less run:\n%s", frame)
	}
}

func TestCoverageKeyOnlyAdvertisedWithATask(t *testing.T) {
	_, m := fixture(t)
	m.State.Width, m.State.Height = 160, 40
	if strings.Contains(keybindText(m.State), "T tests") {
		t.Fatal("tests key advertised without a task")
	}
	m.State.TaskID = "142"
	if !strings.Contains(keybindText(m.State), "T tests") {
		t.Fatalf("tests key missing with a task: %q", keybindText(m.State))
	}
}
