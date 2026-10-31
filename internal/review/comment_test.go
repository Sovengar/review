package review

import (
	"os"
	"path/filepath"
	"testing"

	"reviewcli.dev/review/internal/snapshot"
	"reviewcli.dev/review/internal/wire"
)

func TestCommentOnHunkStartsPending(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\n"), 0o644)
	_, _ = s.Snapshots.CaptureTurn()
	view, _ := s.OpenScope(snapshot.ScopeTurn)
	h := view.Files[0].Hunks[0]
	c, err := s.AddComment(CommentInput{
		Path: "a.txt", Side: wire.SideNew, StartLine: 2, EndLine: 2,
		SnapshotRef: view.Refs.To, HunkFingerprint: h.Fingerprint, Body: "fix this",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.State != wire.StatePending || c.SnapshotRef != view.Refs.To || c.SelectedText != "TWO" || c.ContextBefore != "one" || c.ContextAfter != "three" {
		t.Fatalf("bad comment: %+v", c)
	}
	view, _ = s.OpenScope(snapshot.ScopeTurn)
	if len(view.Comments) != 1 || view.Comments[0].ID != c.ID {
		t.Fatalf("comment not in queue: %+v", view.Comments)
	}
}

func TestCommentOnUnchangedLineOutsideDiff(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\n"), 0o644)
	cur, _ := s.Snapshots.CaptureTurn()
	file, err := s.OpenFile(cur.Ref, "plain.txt", wire.SideNew)
	if err != nil {
		t.Fatal(err)
	}
	line := file.Lines[1]
	c, err := s.AddComment(CommentInput{
		Path: "plain.txt", Side: wire.SideNew, StartLine: line.N, EndLine: line.N,
		SnapshotRef: cur.Ref, Body: "note on unchanged line",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.HunkFingerprint != "" || c.SelectedText != "unchanged 2" || c.ContextBefore != "unchanged 1" {
		t.Fatalf("bad file comment: %+v", c)
	}
	list, _ := s.ListComments(cur.Ref)
	if len(list) != 1 || list[0].Path != "plain.txt" {
		t.Fatalf("list=%+v", list)
	}
}

func TestBinaryAndOversizedCannotBeCommented(t *testing.T) {
	dir := newRepo(t)
	os.WriteFile(filepath.Join(dir, "bin.dat"), []byte("a\x00b"), 0o644)
	big := make([]byte, 1<<20+1)
	os.WriteFile(filepath.Join(dir, "big.txt"), big, 0o644)
	s := service(t, dir)
	cur, err := s.Snapshots.CaptureTurn()
	if err != nil {
		t.Fatal(err)
	}
	tree, _ := s.ListTree(cur.Ref)
	kinds := map[string]string{}
	for _, e := range tree.Entries {
		kinds[e.Path] = e.Kind
	}
	if kinds["bin.dat"] != "binary" || kinds["big.txt"] != "tooLarge" {
		t.Fatalf("kinds=%v", kinds)
	}
	for _, path := range []string{"bin.dat", "big.txt"} {
		if _, err := s.AddComment(CommentInput{Path: path, Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: cur.Ref, Body: "x"}); err == nil {
			t.Fatalf("%s accepted a comment", path)
		}
		f, err := s.OpenFile(cur.Ref, path, wire.SideNew)
		if err != nil {
			t.Fatal(err)
		}
		if (path == "bin.dat" && !f.Binary) || (path == "big.txt" && !f.TooLarge) {
			t.Fatalf("%s flags: %+v", path, f)
		}
	}
}

func TestPendingCommentReanchorsAfterEdit(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644)
	_, _ = s.Snapshots.CaptureTurn()
	view, _ := s.OpenScope(snapshot.ScopeTurn)
	c, err := s.AddComment(CommentInput{Path: "a.txt", Side: wire.SideNew, StartLine: 2, EndLine: 2, SnapshotRef: view.Refs.To, Body: "keep"})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("zero\none\nTWO\nthree\n"), 0o644)
	cur, _ := s.Snapshots.CaptureTurn()
	comments, err := s.RefreshComments(cur.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].State != wire.StatePending || comments[0].Body != "keep" || comments[0].StartLine != 3 {
		t.Fatalf("reanchor failed: %+v", comments)
	}
	stored, _ := s.Store.GetComment(c.ID)
	if stored.StartLine != 3 || stored.SnapshotRef != cur.Ref {
		t.Fatalf("reanchor not persisted: %+v", stored)
	}
}

func TestDeletedRegionBecomesStaleWithoutMovingAnchor(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	_, _ = s.Snapshots.CaptureTurn()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644)
	_, _ = s.Snapshots.CaptureTurn()
	view, _ := s.OpenScope(snapshot.ScopeTurn)
	c, _ := s.AddComment(CommentInput{Path: "a.txt", Side: wire.SideNew, StartLine: 2, EndLine: 2, SnapshotRef: view.Refs.To, Body: "gone soon"})
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nthree\n"), 0o644)
	cur, _ := s.Snapshots.CaptureTurn()
	comments, err := s.RefreshComments(cur.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].State != wire.StateStale || comments[0].StartLine != 2 {
		t.Fatalf("expected stale at original anchor: %+v", comments)
	}
	stored, _ := s.Store.GetComment(c.ID)
	if stored.State != wire.StatePending {
		t.Fatalf("stale projection mutated stored state: %+v", stored)
	}
}
