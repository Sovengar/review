package bundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestBundleIsDeterministicAndOrdered(t *testing.T) {
	refs := wire.Refs{From: "a", To: "b"}
	comments := []wire.Comment{
		{ID: "2", Session: "s", Path: "z.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, Body: "z", State: wire.StatePending},
		{ID: "1", Session: "s", Path: "a.txt", Side: wire.SideNew, StartLine: 2, EndLine: 2, Body: "a", State: wire.StatePending},
	}
	b1 := Build("turn", refs, comments)
	b2 := Build("turn", refs, []wire.Comment{comments[1], comments[0]})
	if b1.BundleID != b2.BundleID || b1.Markdown != b2.Markdown {
		t.Fatal("bundle not deterministic")
	}
	if strings.Index(b1.Markdown, "a.txt") > strings.Index(b1.Markdown, "z.txt") {
		t.Fatalf("markdown not ordered:\n%s", b1.Markdown)
	}
	if !strings.Contains(b1.Markdown, "Refs: `a` → `b`") {
		t.Fatalf("refs missing:\n%s", b1.Markdown)
	}
}

func TestHandoffRoundTripAndAtomicNoTempLeftover(t *testing.T) {
	b := Build("session", wire.Refs{From: "a", To: "b"}, []wire.Comment{{ID: "1", Path: "x", StartLine: 1, EndLine: 1, Body: "b", State: wire.StatePending}})
	h, err := NewHandoff(wire.ActionSend, wire.DeliverySteer, b)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "handoff.json")
	if err := WriteHandoff(path, h); err != nil {
		t.Fatal(err)
	}
	got, err := ReadHandoff(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Action != wire.ActionSend || got.Delivery != wire.DeliverySteer || got.BundleID != b.BundleID {
		t.Fatalf("handoff=%+v", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".handoff-") {
			t.Fatalf("temp file left: %s", e.Name())
		}
	}
}

func TestInvalidHandoffActionRejected(t *testing.T) {
	if _, err := NewHandoff("later", "", wire.Bundle{}); err == nil {
		t.Fatal("expected invalid action error")
	}
}
