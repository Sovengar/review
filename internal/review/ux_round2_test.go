package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/snapshot"
	"reviewcli.dev/review/internal/wire"
)

func TestLineHunkAndFileCommentsHaveDistinctScopes(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\nfour\n"), 0o644)
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	view, err := s.OpenScope(snapshot.ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	h := view.Files[0].Hunks[0]

	line, err := s.AddComment(CommentInput{
		Path: "a.txt", StartLine: 2, EndLine: 2, SnapshotRef: view.Refs.To, Body: "line note",
	})
	if err != nil {
		t.Fatal(err)
	}
	hunk, err := s.AddComment(CommentInput{
		Path: "a.txt", Scope: wire.ScopeHunk, StartLine: h.NewStart, EndLine: h.NewStart + 1,
		HunkFingerprint: h.Fingerprint, SnapshotRef: view.Refs.To, Body: "hunk note",
	})
	if err != nil {
		t.Fatal(err)
	}
	file, err := s.AddComment(CommentInput{
		Path: "a.txt", Scope: wire.ScopeFile, SnapshotRef: view.Refs.To, Body: "file note",
	})
	if err != nil {
		t.Fatal(err)
	}
	if line.Scope != wire.ScopeLine || hunk.Scope != wire.ScopeHunk || file.Scope != wire.ScopeFile {
		t.Fatalf("scopes: line=%q hunk=%q file=%q", line.Scope, hunk.Scope, file.Scope)
	}
	if file.StartLine != 0 || file.EndLine != 0 || file.HunkFingerprint != "" {
		t.Fatalf("file comment carries a line range: %+v", file)
	}
	if hunk.HunkFingerprint != h.Fingerprint {
		t.Fatalf("hunk comment fingerprint=%q want %q", hunk.HunkFingerprint, h.Fingerprint)
	}
	if line.HunkFingerprint != "" {
		t.Fatalf("line comment carries a fingerprint: %+v", line)
	}

	view, err = s.OpenScope(snapshot.ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Comments) != 3 {
		t.Fatalf("comments=%d", len(view.Comments))
	}
	b, err := s.BuildBundle(snapshot.ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	md := b.Markdown
	for _, want := range []string{"## a.txt", "### file comment (scope: file)", "### hunk", "(scope: hunk)", "(scope: line, new)"} {
		if !strings.Contains(md, want) {
			t.Fatalf("bundle missing %q:\n%s", want, md)
		}
	}
	if strings.Index(md, "file note") > strings.Index(md, "hunk note") ||
		strings.Index(md, "hunk note") > strings.Index(md, "line note") {
		t.Fatalf("bundle not grouped file -> hunk -> line:\n%s", md)
	}
}

func TestLegacyCommentWithoutScopeReadsAsLine(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	dirComments := filepath.Join(dir, ".review", "comments")
	if err := os.MkdirAll(dirComments, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := map[string]any{
		"v": 1, "type": "comment", "id": "legacy", "session": "s",
		"path": "a.txt", "side": "new", "startLine": 2, "endLine": 2,
		"snapshotRef": "HEAD", "body": "old record", "state": "pending",
		"createdAt": "2024-01-01T00:00:00Z",
	}
	data, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(dirComments, "legacy.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListComments("")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Scope != wire.ScopeLine || list[0].Body != "old record" {
		t.Fatalf("legacy record=%+v", list)
	}
}

func TestRawDiffFileCommentReanchorAndValidationBranches(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\n"), 0o644)
	second, _ := s.Snapshots.CaptureTurn()
	patch, err := s.RawDiff(snapshot.ScopeTurn)
	if err != nil || !strings.HasPrefix(patch, "diff --git") || !strings.Contains(patch, "+TWO") {
		t.Fatalf("raw diff err=%v patch=%q", err, patch)
	}
	if _, err := s.RawDiff("bogus"); err == nil {
		t.Fatal("invalid diff scope accepted")
	}
	file, err := s.AddComment(CommentInput{Path: "a.txt", Scope: wire.ScopeFile, SnapshotRef: second.Ref, Body: "file"})
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []CommentInput{
		{Path: "a.txt", Scope: "bogus", SnapshotRef: second.Ref, Body: "x"},
		{Path: "a.txt", Scope: wire.ScopeHunk, StartLine: 1, SnapshotRef: second.Ref, Body: "x"},
	} {
		if _, err := s.AddComment(in); err == nil {
			t.Fatalf("accepted %+v", in)
		}
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\nfour\n"), 0o644)
	third, _ := s.Snapshots.CaptureTurn()
	comments, err := s.RefreshComments(third.Ref)
	if err != nil {
		t.Fatal(err)
	}
	var got wire.Comment
	for _, c := range comments {
		if c.ID == file.ID {
			got = c
		}
	}
	if got.Scope != wire.ScopeFile || got.SnapshotRef != third.Ref || got.StartLine != 0 {
		t.Fatalf("file comment did not reanchor by path: %+v", got)
	}
	if _, err := s.BuildBundle("bogus"); err == nil {
		t.Fatal("bundle accepted an invalid scope")
	}
	if _, _, err := s.Settle("bogus"); err == nil {
		t.Fatal("settle accepted an invalid kind")
	}
}

func TestScopesWithoutSnapshotsFail(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	for _, scope := range []string{snapshot.ScopeTurn, snapshot.ScopeSession} {
		if _, err := s.OpenScope(scope); err == nil {
			t.Fatalf("%s should fail without snapshots", scope)
		}
	}
}
