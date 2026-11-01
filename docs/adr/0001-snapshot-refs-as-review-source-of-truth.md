# ADR 0001: Snapshot refs as the review source of truth

Status: accepted
Date: 2026-10-31

Naming note (UX round 5): the public CLI scope is now `workingtree`; `workspace`
remains an accepted alias and the internal snapshot kind/ref prefix is unchanged.

## Context

`review` must show an immutable diff of agent-authored work without committing,
staging, or otherwise disturbing the user's index, worktree, HEAD, or user refs.
A review can stay open while the agent keeps editing, so "the worktree" is not a
valid side of a diff: it moves under the reviewer.

## Decision

Every scope resolves to one or two immutable git commits:

- Turn snapshots are commits written by a temporary index under the git common
  directory and stored at `refs/review/<session>/t<NNNNNN>`.
- Workspace snapshots use the same mechanism under
  `refs/review/<session>/w<NNNNNN>`, and workspace scope diffs `HEAD` against that
  ref.
- Session scope diffs the first turn snapshot against the current turn snapshot.

The temporary index is seeded with `git read-tree HEAD` (or the empty tree when
HEAD is unborn), filled with `git add -A` against the worktree, turned into a tree
with `git write-tree`, and committed with `git commit-tree`. The author,
committer, and timestamp are fixed and derived from the snapshot label, so the
same tree, parent and label produce the same commit. No command writes the user's
index, moves HEAD, or updates any ref outside `refs/review/`.

## Discarded alternatives

- **`git stash`**: mutates user refs and the index, can collide with the user's
  stash, and is not a stable review anchor.
- **Copying the worktree**: expensive, loses git object identity, and can race the
  agent mid-write.
- **A tree-hash cache without refs**: trees are unreachable and can be pruned by
  `git gc`; a comment could outlive its snapshot without warning.

## Consequences

- Opening workspace scope pays one snapshot; an already-open review keeps its own
  ref even if the worktree moves.
- Refs are cheap, inspectable (`git show`), and prunable with `review clean`.
- Snapshot capture is point-in-time best effort; the settle snapshot repairs a
  race with a live edit.
- The snapshot invariant is load-bearing: any future change that lets a snapshot
  path touch the user's index or HEAD invalidates this design.
