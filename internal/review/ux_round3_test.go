package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/snapshot"
	"reviewcli.dev/review/internal/wire"
)

func TestReplyInheritsParentAndInvalidParentIsRejected(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cur, _ := s.Snapshots.CaptureTurn()
	parent, err := s.AddComment(CommentInput{
		Path: "a.txt", StartLine: 2, EndLine: 2, SnapshotRef: cur.Ref, Body: "parent",
	})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := s.AddComment(CommentInput{
		ParentID: parent.ID, SnapshotRef: cur.Ref, Body: "reply",
	})
	if err != nil {
		t.Fatal(err)
	}
	if reply.ParentID != parent.ID || reply.Path != "a.txt" || reply.Scope != wire.ScopeLine || reply.StartLine != 2 || reply.Author != wire.AuthorUser {
		t.Fatalf("reply did not inherit parent: %+v", reply)
	}
	own, err := s.AddComment(CommentInput{
		ParentID: parent.ID, StartLine: 3, EndLine: 3, Body: "own range", Author: wire.AuthorAgent,
	})
	if err != nil {
		t.Fatal(err)
	}
	if own.StartLine != 3 || own.Author != wire.AuthorAgent || own.ParentID != parent.ID {
		t.Fatalf("reply with its own range: %+v", own)
	}
	if _, err := s.AddComment(CommentInput{ParentID: "missing", Path: "a.txt", StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "bad"}); err == nil {
		t.Fatal("missing parent accepted")
	}
	if _, err := s.AddComment(CommentInput{ParentID: parent.ID, Scope: wire.ScopeFile, SnapshotRef: cur.Ref, Body: "mismatch"}); err == nil {
		t.Fatal("reply with a different scope accepted")
	}
	if _, err := s.AddComment(CommentInput{ParentID: parent.ID, SnapshotRef: cur.Ref, Body: "wrong session", Session: "other"}); err == nil {
		t.Fatal("reply in another session accepted")
	}
}

func TestLegacyCommentWithoutAuthorReadsAsUser(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	cur, _ := s.Snapshots.CaptureTurn()
	c, err := s.AddComment(CommentInput{Path: "a.txt", StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "legacy", Author: ""})
	if err != nil {
		t.Fatal(err)
	}
	if c.Author != wire.AuthorUser || c.ParentID != "" {
		t.Fatalf("default author/parent: %+v", c)
	}
	if _, err := s.AddComment(CommentInput{Path: "a.txt", StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "bad author", Author: "robot"}); err == nil {
		t.Fatal("invalid author accepted")
	}
	_ = snapshot.ScopeTurn
	if !strings.Contains(c.Body, "legacy") {
		t.Fatal("body lost")
	}
}

func TestWorktreeFingerprintDetectsEditsWithoutSnapshotting(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	before, err := s.WorktreeFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	snaps, _ := s.Snapshots.TurnSnapshots()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := s.WorktreeFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("fingerprint did not change after an edit")
	}
	still, _ := s.Snapshots.TurnSnapshots()
	if len(still) != len(snaps) {
		t.Fatal("fingerprint check created a snapshot")
	}
}
