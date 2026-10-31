package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/snapshot"
	"reviewcli.dev/review/internal/wire"
)

func TestBuildBundleAndMarkSent(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	cur, _ := s.Snapshots.CaptureTurn()
	c, err := s.AddComment(CommentInput{Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "bundle note"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.BuildBundle(snapshot.ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Comments) != 1 || !strings.Contains(b.Markdown, "bundle note") {
		t.Fatalf("bundle=%+v", b)
	}
	if err := s.MarkSent([]string{c.ID}); err != nil {
		t.Fatal(err)
	}
	comments, err := s.ListComments("")
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].State != wire.StateSent {
		t.Fatalf("comments=%+v", comments)
	}
	if err := s.MarkSent([]string{"missing"}); err == nil {
		t.Fatal("marking a missing comment should fail")
	}
}

func TestUpdateDeleteSettleAndClean(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	cur, _ := s.Snapshots.CaptureTurn()
	c, _ := s.AddComment(CommentInput{Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "old"})
	updated, err := s.UpdateComment(c.ID, "new", wire.StateResolved)
	if err != nil || updated.Body != "new" || updated.State != wire.StateResolved {
		t.Fatalf("updated=%+v err=%v", updated, err)
	}
	if _, err := s.UpdateComment(c.ID, "", "bogus"); err == nil {
		t.Fatal("invalid state accepted")
	}
	_, comments, err := s.Settle(snapshot.KindTurn)
	if err != nil || len(comments) != 1 {
		t.Fatalf("settle comments=%+v err=%v", comments, err)
	}
	if err := s.DeleteComment(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteComment(c.ID); err == nil {
		t.Fatal("deleting a missing comment should fail")
	}
	refs, temp, err := s.Clean()
	if err != nil || refs == 0 {
		t.Fatalf("clean refs=%d temp=%d err=%v", refs, temp, err)
	}
	if got := git(t, dir, "for-each-ref", "--format=%(refname)", "refs/review/"); got != "" {
		t.Fatalf("review refs remain: %q", got)
	}
}

func TestOpenFileSideOldAndErrors(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	cur, _ := s.Snapshots.CaptureTurn()
	f, err := s.OpenFile(cur.Ref, "a.txt", wire.SideOld)
	if err != nil || f.Side != wire.SideOld || len(f.Lines) == 0 {
		t.Fatalf("file=%+v err=%v", f, err)
	}
	if _, err := s.OpenFile("refs/review/s/missing", "a.txt", wire.SideNew); err == nil {
		t.Fatal("invalid ref accepted")
	}
	if _, err := s.OpenFile(cur.Ref, "missing.txt", wire.SideNew); err == nil {
		t.Fatal("missing path accepted")
	}
	if _, err := s.ListTree("refs/review/s/missing"); err == nil {
		t.Fatal("invalid tree ref accepted")
	}
	if _, err := s.OpenScope("bogus"); err == nil {
		t.Fatal("invalid scope accepted")
	}
	repo, _ := gitx.Discover(dir)
	if _, err := New(repo, "bad/session"); err == nil {
		t.Fatal("invalid session accepted")
	}
}

func TestAddCommentValidationBranches(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	cur, _ := s.Snapshots.CaptureTurn()
	cases := []CommentInput{
		{Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: ""},
		{Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, Body: "x"},
		{Path: "", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "x"},
		{Path: "missing.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "x"},
		{Path: "a.txt", Side: wire.SideNew, StartLine: 99, EndLine: 99, SnapshotRef: cur.Ref, Body: "x"},
		{Path: "a.txt", Side: wire.SideNew, StartLine: 2, EndLine: 1, SnapshotRef: cur.Ref, Body: "x"},
	}
	for i, in := range cases {
		if _, err := s.AddComment(in); err == nil {
			t.Fatalf("case %d should fail: %+v", i, in)
		}
	}
}

func TestRefreshStaleForDeletedAndBinaryPaths(t *testing.T) {
	dir := newRepo(t)
	os.WriteFile(filepath.Join(dir, "bin.dat"), []byte("a\x00b"), 0o644)
	big := make([]byte, gitx.MaxBlobSize+1)
	os.WriteFile(filepath.Join(dir, "big.txt"), big, 0o644)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	cur, _ := s.Snapshots.CaptureTurn()
	comment, err := s.AddComment(CommentInput{Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "will vanish"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.SaveComment(wire.Comment{Session: "s", Path: "bin.dat", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "binary", State: wire.StatePending}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.SaveComment(wire.Comment{Session: "s", Path: "big.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "large", State: wire.StatePending}); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "a.txt"))
	next, _ := s.Snapshots.CaptureTurn()
	comments, err := s.RefreshComments(next.Ref)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, c := range comments {
		states[c.Path] = c.State
	}
	if states["a.txt"] != wire.StateStale || states["bin.dat"] != wire.StateStale || states["big.txt"] != wire.StateStale {
		t.Fatalf("states=%v", states)
	}
	stored, _ := s.Store.GetComment(comment.ID)
	if stored.State != wire.StatePending {
		t.Fatalf("stale projection mutated store: %+v", stored)
	}
}

func TestCommentReadErrorsAreReturned(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	cur, _ := s.Snapshots.CaptureTurn()
	// A regular file where the comments directory belongs makes the store fail
	// at its boundary; both read paths must surface the error, not swallow it.
	commentsDir := filepath.Join(dir, ".review", "comments")
	if err := os.MkdirAll(filepath.Dir(commentsDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(commentsDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(commentsDir, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListComments(""); err == nil {
		t.Fatal("ListComments swallowed a store error")
	}
	if _, err := s.RefreshComments(cur.Ref); err == nil {
		t.Fatal("RefreshComments swallowed a store error")
	}
}
