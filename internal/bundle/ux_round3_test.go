package bundle

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestBundleSeparatesAgentNotesAndGroupsReplies(t *testing.T) {
	comments := []wire.Comment{
		{ID: "u", Path: "a.txt", Scope: wire.ScopeLine, StartLine: 1, EndLine: 1, Body: "user-root", Author: wire.AuthorUser, State: wire.StatePending},
		{ID: "r", Path: "a.txt", Scope: wire.ScopeLine, StartLine: 1, EndLine: 1, Body: "agent-reply", Author: wire.AuthorAgent, ParentID: "u", State: wire.StatePending},
		{ID: "a", Path: "a.txt", Scope: wire.ScopeFile, Body: "agent-root", Author: wire.AuthorAgent, State: wire.StatePending},
	}
	b := Build("turn", wire.Refs{From: "x", To: "y"}, comments, nil)
	md := b.Markdown
	for _, want := range []string{"Author: **user**", "Author: **agent**", "↳ reply", "## Agent notes", "agent-root"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
	iUser := strings.Index(md, "user-root")
	iReply := strings.Index(md, "agent-reply")
	iSection := strings.Index(md, "## Agent notes")
	iAgent := strings.Index(md, "agent-root")
	if !(iUser < iReply && iReply < iSection && iSection < iAgent) {
		t.Fatalf("agent notes/replies not grouped:\n%s", md)
	}
}
