package store

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"reviewcli.dev/review/internal/wire"
)

func TestCommentCRUDAndEmptyBodyRejected(t *testing.T) {
	s := Open(t.TempDir())
	c := wire.Comment{Session: "s", Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: "HEAD", Body: "hi"}
	saved, err := s.SaveComment(c)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" || saved.State != wire.StatePending || saved.CreatedAt == "" {
		t.Fatalf("not filled: %+v", saved)
	}
	got, err := s.GetComment(saved.ID)
	if err != nil || got.Body != "hi" {
		t.Fatalf("get=%+v err=%v", got, err)
	}
	list, err := s.ListComments("s")
	if err != nil || len(list) != 1 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if _, err := s.SaveComment(wire.Comment{Session: "s", Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: "HEAD"}); err == nil {
		t.Fatal("empty body accepted")
	}
	if err := s.DeleteComment(saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetComment(saved.ID); err == nil {
		t.Fatal("deleted comment still readable")
	}
}

func TestConcurrentSavesAreNotCorrupt(t *testing.T) {
	s := Open(t.TempDir())
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.SaveComment(wire.Comment{Session: "s", Path: "a.txt", Side: wire.SideNew, StartLine: 1, EndLine: 1, SnapshotRef: "HEAD", Body: "b"})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	list, err := s.ListComments("s")
	if err != nil || len(list) != 20 {
		t.Fatalf("len=%d err=%v", len(list), err)
	}
	entries, _ := os.ReadDir(filepath.Join(s.Dir, "comments"))
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".json" {
			t.Fatalf("leftover temp file %s", e.Name())
		}
	}
}
