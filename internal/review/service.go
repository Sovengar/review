// Package review implements the non-interactive use-cases behind every client.
// It composes gitx, snapshot, store, anchor and bundle; none of those packages
// import review.
package review

import (
	"fmt"

	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/snapshot"
	"reviewcli.dev/review/internal/wire"
)

type Service struct {
	Repo      *gitx.Repo
	Snapshots *snapshot.Manager
	Session   string
}

func New(repo *gitx.Repo, session string) (*Service, error) {
	m, err := snapshot.New(repo, session)
	if err != nil {
		return nil, err
	}
	return &Service{Repo: repo, Snapshots: m, Session: session}, nil
}

func (s *Service) OpenScope(scope string) (wire.View, error) {
	refs, err := s.Snapshots.ResolveScope(scope)
	if err != nil {
		return wire.View{}, err
	}
	files, err := s.Repo.DiffFiles(refs.From, refs.To)
	if err != nil {
		return wire.View{}, err
	}
	return wire.View{
		Scope:   scope,
		Session: s.Session,
		Refs:    refs,
		Files:   files,
		Capabilities: map[string]bool{
			"tree": true, "file": true, "comment": true, "send": true,
		},
	}, nil
}

func (s *Service) ListTree(ref string) (wire.Tree, error) {
	if _, err := s.Repo.ResolveCommit(ref); err != nil {
		return wire.Tree{}, fmt.Errorf("resolve tree ref %q: %w", ref, err)
	}
	files, err := s.Repo.TreeFiles(ref)
	if err != nil {
		return wire.Tree{}, err
	}
	entries := make([]wire.TreeEntry, 0, len(files))
	for _, f := range files {
		kind := "file"
		if f.TooLarge {
			kind = "tooLarge"
		} else if f.Binary {
			kind = "binary"
		}
		entries = append(entries, wire.TreeEntry{Path: f.Path, Kind: kind, Size: f.Size})
	}
	return wire.Tree{Ref: ref, Entries: entries}, nil
}

func (s *Service) OpenFile(ref, path, side string) (wire.File, error) {
	if _, err := s.Repo.ResolveCommit(ref); err != nil {
		return wire.File{}, fmt.Errorf("resolve file ref %q: %w", ref, err)
	}
	if !s.Repo.PathExists(ref, path) {
		return wire.File{}, fmt.Errorf("path %q does not exist at %s", path, ref)
	}
	f, err := s.Repo.ReadFileLines(ref, path)
	if err != nil {
		return wire.File{}, err
	}
	if side == wire.SideOld {
		f.Side = wire.SideOld
	}
	return f, nil
}
