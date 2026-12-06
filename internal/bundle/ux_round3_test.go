package bundle

import (
	"strings"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

// A reply answers the comment above it, whatever its author, and it is never
// pulled into a section of its own.
func TestBundleGroupsRepliesUnderTheirRoot(t *testing.T) {
	comments := []wire.Comment{
		{ID: "u", Path: "a.txt", Scope: wire.ScopeLine, StartLine: 1, EndLine: 1, Body: "user-root", Author: wire.AuthorUser, State: wire.StatePending},
		{ID: "r", Path: "a.txt", Scope: wire.ScopeLine, StartLine: 1, EndLine: 1, Body: "agent-reply", Author: wire.AuthorAgent, ParentID: "u", State: wire.StatePending},
		{ID: "r2", Path: "a.txt", Scope: wire.ScopeLine, StartLine: 1, EndLine: 1, Body: "user-reply", Author: wire.AuthorUser, ParentID: "u", State: wire.StatePending},
		{ID: "a", Path: "a.txt", Scope: wire.ScopeLine, StartLine: 2, EndLine: 2, Body: "agent-root", Author: wire.AuthorAgent, State: wire.StatePending},
	}
	md := Build("turn", wire.Refs{From: "x", To: "y"}, comments, nil).Markdown
	for _, want := range []string{
		"Author: **user**", "Author: **agent**",
		"↳ agent reply", "↳ user reply",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "Agent notes") {
		t.Fatalf("replies still get a section of their own:\n%s", md)
	}
	iRoot := strings.Index(md, "user-root")
	iAgentReply := strings.Index(md, "agent-reply")
	iUserReply := strings.Index(md, "user-reply")
	iAgentRoot := strings.Index(md, "agent-root")
	if !(iRoot < iAgentReply && iAgentReply < iUserReply && iUserReply < iAgentRoot) {
		t.Fatalf("replies not grouped under their root:\n%s", md)
	}
}
