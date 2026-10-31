Status: approved

# review — a Unix-composed code-review tool for agent-authored changes

## Context

Agents now write most of the diff, but the human review step is still modelled on a
forge: a branch, a PR, a browser. That model is absent here (local repo, no remote,
no CI, no forge) and, more importantly, it is the wrong shape. What a reviewer needs
to inspect is not "the branch" but **what the agent just did**: the diff of the last
turn, or of the whole session, annotated with comments the agent can act on.

Hunk currently occupies that slot. It is a single interactive binary whose review
state, diff production and agent handoff live inside one process, so nothing else can
consume it: no editor, no agent, no script, no second UI. Replacing it means splitting
those concerns, not re-skinning them.

This issue defines `review`: one Go binary with a non-interactive core (snapshots,
turns, comments, bundles, JSON) and a TUI that is only a view of that core, plus thin
clients (a Pi extension now, an nvim plugin later) that speak to the same core.

## User story

As a developer pair-reviewing with a Pi agent, I want to run `/review` inside Pi, see the
diff of the last turn (or the whole session), comment on hunks and on arbitrary source
lines, then press send — so that the agent receives **one** structured message with my
review and can act on it, without me leaving the terminal, opening a browser, or
committing anything.

## Change type

New feature (greenfield). New binary, new on-disk store, new Pi extension.

## Scope (v1)

1. **Snapshots as the source of truth.** An out-of-worktree snapshot at each turn
   boundary, and one on demand when workspace scope opens, stored as refs under
   `refs/review/`, so every scope is an immutable diff. The user's index and worktree are
   never touched.
2. **Three scopes, all resolved to immutable refs:** `turn` (last turn), `session` (whole
   session), `workspace` (`HEAD` against a workspace snapshot captured on open — never the
   live worktree).
3. **Comments on hunks and on arbitrary lines** of any file at a given ref, with anchoring
   that survives re-edits (reanchor by context + fingerprint; mark stale when it cannot
   place; never move silently). Commenting anywhere requires a repo tree and file content at
   a ref, not just diff hunks: `tree` and `file` are part of the core contract.
4. **A core CLI that is fully machine-readable**: every command prints JSON on stdout,
   diagnostics on stderr, and can also be driven as a JSONL message stream.
5. **A keyboard-only TUI cockpit**: navigable tree + scopes | diff/file | always-visible
   comment queue, implemented as a pure function of one state struct (the basis for a later
   sequential/stream projection of the same state).
6. **Pi integration as a process contract**: the TUI writes a handoff file; the Pi
   extension delivers exactly one structured user message when the action is `send`.
7. **Unified diff rendering only**, with syntax highlighting.

## Acceptance criteria

- Inside Pi, `/review` opens the last turn's diff in the cockpit; `/review session`
  opens the session diff. Both work with no forge, no network, no commit.
- A reviewer can comment on a hunk and on any line of any file (added, removed or
  unchanged), by navigating the tree at the current ref, and the comment queue is visible
  at all times.
- Binary and oversized files are listed in the tree with their kind and a clear reason they
  cannot be commented on, never silently omitted or rendered as garbage.
- Opening `workspace` scope captures a snapshot and diffs `HEAD` against it; both sides of
  every diff are immutable refs, so a moving worktree cannot change an open review.
- Pressing send makes Pi receive exactly one user message containing the review bundle;
  cancelling sends nothing and leaves Pi's TUI usable.
- Comments survive the agent editing the same region and are shown as re-anchored or
  as stale — never silently relocated.
- Reviewing never mutates the user's index, worktree, HEAD, or any user ref; all review
  refs are prunable with one command.
- Every non-interactive command emits valid JSON on stdout even on failure (error object
  + non-zero exit), and no command writes to the terminal's stdout that is not JSON.
- The TUI process performs no git invocation and no store mutation logic of its own.

## Exclusions (non-goals for v1)

daemon · socket transport · nvim plugin · stream/sequential mode · split view · folds ·
LLM explanations · staging/apply · PR or forge integration · multi-user review ·
persistence of review state inside Pi.

## Assumptions

- Pi's extension API is stable at 1.4.0 and supports what the handoff contract needs
  (custom UI takeover with `tui.stop()`/`tui.start()`, synchronous child spawn,
  `sendUserMessage(md, { deliverAs })`).
- A session identity can be derived from Pi's session file path, so the extension can
  tell core which session it is snapshotting into.
- Go dependencies already in the module cache (bubbletea, lipgloss, chroma) are enough;
  no network fetch is required.
- The repository stays single-user and local for v1.

## Open questions

- Is a per-project `.review/` store enough, or does the store need to be keyed by repo
  root when invoked from a subdirectory? (v1: repo root, discovered once.)

## Resolved questions

- `workspace` comments are **persisted**, not ephemeral. Because workspace scope is itself a
  snapshot ref, a workspace comment carries that ref like every other scope, so it survives
  the worktree moving. The cost is explicit: opening workspace scope pays one snapshot;
  an open review keeps its ref, and re-opening captures a new one.
