package bundle

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestVerdictSectionAndSilence(t *testing.T) {
	v := &wire.Verdict{Decision: wire.VerdictPass, Scope: "turn", Refs: wire.Refs{From: "a", To: "b"},
		Severity: map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3}, Summary: "ok"}
	md := MarkdownWithVerdict("turn", wire.Refs{From: "a", To: "b"}, nil, nil, v)
	for _, want := range []string{"## Agent verdict", "Decision: **pass**", "author: agent", "high 1", "medium 2", "low 3", "ok"} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q in:\n%s", want, md)
		}
	}
	plain := Markdown("turn", wire.Refs{From: "a", To: "b"}, nil, nil)
	if strings.Contains(plain, "Agent verdict") {
		t.Fatalf("verdict section leaked without a verdict:\n%s", plain)
	}
}
