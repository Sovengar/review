# Plan — review (0001)

adr_required: true
adr_title: snapshot-refs-as-review-source-of-truth
adr_reason: The snapshot mechanism is a data-model decision with discarded alternatives (git stash, worktree copy, tree-hash cache) and it silently encodes a promise to never touch the user's index. Getting it wrong loses user data or produces wrong diffs; the executor should record why refs + temp index won.

## Outcome

A reviewer inside Pi types `/review`, gets the last turn's diff in a keyboard-only
cockpit, comments on hunks and on any line of any file, presses send, and Pi receives
one structured user message. `/review session` behaves the same for the whole session.
No forge, no network, no commit, and the user's index/worktree are never touched.

## Approach

Three layers, one binary. Everything below the TUI is non-interactive and JSON-speaking;
everything above it is presentation. The split is enforced by package dependencies, not by
good intentions: the TUI package may not import git, store, or snapshot packages.

- Declared state: snapshots live in git as refs, comments live in `.review/`, and the
  handoff lives in a file. No process holds the truth.
- Pure core: `ViewState` is assembled in exactly one place and consumed identically by the
  cockpit and by the RPC path, so a second projection later cannot drift.
- Thin clients: the Pi extension orchestrates process boundaries only and stores nothing.

Working rules: TDD, table-driven tests, no new dependency beyond what is already in the module
cache (bubbletea, lipgloss, chroma) unless the plan is amended with a reason.

## Decisions (frozen — changing these later is expensive)

**Module path:** `reviewcli.dev/review`. Dot-domain vanity path on purpose: nothing imports
this module as a library (clients speak JSONL), so it never needs to resolve or change even
if the repo later gets a forge home.

**Packages** (all under `internal/`, `main.go` at the repo root; one responsibility each; arrow = may import):

```
wire      records + JSONL codec (leaf: imports nothing internal)
gitx      git plumbing only (temp index, read-tree, add, write-tree, commit-tree, refs)
snapshot  turn lifecycle, scope -> immutable ref resolution
store     .review/ layout, flock, comment persistence, atomic writes
anchor    pure reanchoring (no I/O)
bundle    bundle + handoff assembly
review    use-cases: open scope, settle turn, comment CRUD, build ViewState
rpc       stdio framing (semantics stay in review)
tui       render + input only
cli       composition root, flags, stdout/stderr, exit codes
```

Forbidden: anything→`cli`; `gitx|store|anchor|bundle`→`review`; `tui`→`gitx|store|snapshot`;
`wire`→anything internal. Allowed: everyone→`wire`; `review`→capabilities; `cli|rpc`→`review`.

**CLI owns process concerns only:** flags, JSON encoding of `wire` records, stderr, error→exit
codes (0 ok, 1 error, 2 usage). Core returns typed values and typed errors, never calls
`os.Exit` or prints.

**Records** (JSONL on stdio RPC, and the same structs serialized to stdout by the CLI):
envelope `{v:1, type, id, ts}` + one of `snapshot`, `view`, `file`, `tree`, `comment`,
`bundle`, `handoff`, `ack`, `error`. Fields are append-only: unknown fields are ignored and
preserved, nothing is renamed or repurposed; a breaking change ships as `v:2` next to `v:1`.

- `snapshot`: session, label, kind(turn|workspace), ref, commit, tree, skipped
- `view`: scope, session, refs{from,to} (both immutable commit-ish, never "the worktree"),
  files[{path, status, binary, tooLarge, additions, deletions,
  hunks[{id, header, oldStart, newStart, lines[], fingerprint}]}], comments[], capabilities
- `file`: path, ref, side, binary, tooLarge, language, lines[{n, text}]
- `tree`: ref, entries[{path, kind, size}]
- `comment`: id, session, path, side(new|old), startLine, endLine, snapshotRef,
  hunkFingerprint, contextBefore, selectedText, contextAfter, body, state, createdAt
- `bundle`: bundleId, scope, refs, markdown, comments[]
- `handoff`: v, action(send|cancel), delivery(send|steer|followUp), bundleId, markdown, comments[]
- `error`: code, message, detail

**Commands** (all non-interactive, all JSON): `review snapshot`, `review scope
<turn|session|workspace>`, `review tree --at <ref>`, `review file <path> --at <ref>`,
`review comment add|list|update|delete`, `review bundle build`, `review clean`, `review rpc
--stdio`, plus `review tui` as the only interactive one. Core exposes the matching use-cases:
`OpenScope`, `ListTree`, `OpenFile`, comment CRUD, `BuildBundle`, `Settle`, `Clean`.

**Refs:** `refs/review/<session>/<label>` where session matches `[A-Za-z0-9_-]+` and the label
is `t<6-digit>` for turn snapshots and `w<6-digit>` for workspace snapshots. Validated at the
boundary; never built from unvalidated input.

**Store:** `.review/` at the repo root (already gitignored): `version`, `sessions/<sid>/
session.json`, `turns/<n>.json`, `comments/<id>.json`, `handoff.json`, `lock`. Session-keyed
only; snapshots stay in git. flock is per session, `LOCK_SH` for reads, `LOCK_EX` for one
mutation, held for the operation and never across a render or across a git call.

**Handoff is a process contract.** `review tui --scope X --handoff FILE` writes FILE with
tmp+rename as its last action; absent or unparsable FILE means cancel. Exit 0 = the TUI ran,
1 = error. Cancel is never an exit code.

**Extension lives in `.pi/extensions/review-pi/`** (Pi's project extension discovery), with a
documented one-line symlink into `~/.pi/agent/extensions/` so it works in other repositories.
It shells out to `$REVIEW_BIN`, falling back to `review` on PATH.

## Behavior rules worth pinning

- Snapshot without touching the user's index: temp `GIT_INDEX_FILE` under the git common dir,
  explicit author/committer and a fixed timestamp derived from the snapshot label (not `now`),
  so the same tree twice yields the same commit — for turn labels and workspace labels alike.
- Unborn HEAD: seed from the empty tree instead of failing.
- Unchanged tree: no new ref, previous snapshot stays current.
- **Workspace is a snapshot, not the worktree.** Opening workspace scope captures one with the
  same mechanism under a `w<n>` label and diffs `HEAD` against it. Cost, stated plainly:
  opening workspace scope pays one snapshot. If the worktree moves afterwards, the open review
  keeps its ref and its diff; re-opening captures a new snapshot and a new ref. Nothing in a
  `view` ever points at the live worktree.
- Only `pending` comments reanchor. `sent`/`resolved` keep their recorded location; `stale`
  is a read-time projection of a pending comment that could not be placed.
- Never pick among ambiguous matches: more than one candidate means stale.
- Comments require the path to exist in the resolved ref; workspace comments carry that
  snapshot ref like every other scope, so they are durable, not ephemeral.
- **Commenting on unchanged lines:** the file is read at the ref via `file`, the anchor is
  `side:new`, `startLine == endLine == N` at that ref, `hunkFingerprint` empty, and
  `contextBefore`/`selectedText`/`contextAfter` taken from the file content there. Reanchoring
  then uses the same uniqueness rule at file level (not hunk level): exactly one match moves
  the comment, zero or many mark it stale.
- **Bounded reads:** a blob above 1 MiB sets `tooLarge`, a NUL byte in the first 8 KiB sets
  `binary`; both are listed in `tree` with their kind and size, are not commentable, and the
  cockpit shows a one-line message instead of content. `tree` lists files tracked at that ref
  (plus untracked files for workspace snapshots, since the snapshot contains them).
- Empty comment body is rejected at the store boundary.

## Phasing (each phase ends green, with its own tests)

1. **Skeleton + contracts** — module, packages, `wire` codec, error→exit mapping, `review
   version`. Falsifies nothing yet but freezes the seams everyone else codes against.
2. **Snapshots** — `review snapshot` for both kinds (turn label `t<n>`, workspace label `w<n>`),
   `review clean` (prunes both kinds plus leaked temp indexes), ref naming, unchanged-tree
   skip, unborn HEAD, determinism test (same tree twice ⇒ same commit), and a test that the
   user's index, worktree and HEAD are byte-identical afterwards.
3. **Scopes, diffs, tree and file** — `review scope turn|session|workspace` producing `view`
   with parsed hunks and stable fingerprints (workspace proven to diff `HEAD` against its own
   snapshot ref, and to keep its ref when the worktree moves); `review tree --at <ref>` and
   `review file <path> --at <ref>` with the binary/1 MiB caps; session scope proven to collapse
   reverted files; a test that reopening workspace captures a new ref while the open one is
   unchanged.
4. **Comments and reanchoring** — store with flock, comment CRUD, `anchor` as a pure function
   with a table-driven case per rule (exact, context, ambiguous, deleted file, edited hunk).
5. **Bundle and handoff** — markdown assembly (deterministic ordering), atomic write, exit
   codes, and a headless `review tui --handoff` path so the contract is testable without a pty.
6. **Cockpit** — one `ViewState`, three panes, keyboard map, comment editor, always-visible
   queue, send/cancel. The files pane is a navigable tree at the current ref (changed files
   keep their markers; selecting any file loads it through `file` and allows a line comment on
   unchanged lines, with the binary/too-large message path). Guard test: `tui` package imports
   no git/store/snapshot package, and reaches tree/file content only through `review`.
7. **Pi extension** — `/review [session]`, snapshot on turn start + settle, handoff spawn
   between `tui.stop()`/`tui.start()`, one `sendUserMessage` when action is send, cancel and
   timeout paths, `delivery` choice, installed via `.pi/extensions/review-pi/`. Verified by
   hand inside Pi once.
8. **RPC** — `review rpc --stdio` reusing the same records, framed; a pipe-driven test client
   proves a second client can drive the same state without touching the store directly.
9. **Polish** — `--help` text, README (the Unix composition story and the handoff contract),
   a smoke script, `review clean` covering leaked temp indexes.

## Risks

- **Snapshot mistrust is fatal.** If any snapshot path can touch the user's index or move
  HEAD, the whole design loses its license. Phase 2's invariant test is the gate.
- **Terminal restoration** after the spawnSync round-trip depends on Pi's `tui.stop()/
  tui.start()` behaving as documented; falsify early by hand (phase 7), before TUI polish.
- **Session identity**: derive it from Pi's session file path and re-derive on every hook; if
  it changes mid-run (fork/resume), start a new session rather than merging refs.
- **Snapshot capture races live agent edits** — accepted: point-in-time best effort, no
  worktree lock. Tests use quiescent trees; the settle snapshot repairs the gap.
- **Workspace scope now costs a snapshot per open.** That is the price of a diff that does not
  move under the reviewer; if it proves annoying, the fix is caching by tree hash, not
  reverting to the live worktree.
- **Concurrent access** (cockpit + RPC) is only safe because flock covers one operation and
  git work happens outside the lock. A pty-and-two-process test in phase 8 proves it.

## Deferred, not guessed

Socket transport and daemon; nvim plugin; stream/sequential projection; folds;
per-comment resolution automation; retention policy beyond `review clean`; Windows locking.
Mouse support is deferred: it fights the keyboard-first model and the row -> (file,line)
mapping. Keybinding remapping via a config file is deferred too.

## Progress

Phase: execution
| Scenario (behavior.feature) | Status | Commit |
| --- | --- | --- |
| Capture a snapshot at a turn boundary | ✅ | 618e214 |
| Skip a snapshot when nothing changed | ✅ | 618e214 |
| Review the last turn | ✅ | fd5271d |
| Review the whole session | ✅ | fd5271d |
| Review the workspace at an immutable snapshot | ✅ | fd5271d |
| The worktree moves while a workspace review is open | ✅ | fd5271d |
| Comment on a hunk | ✅ | d33c3fb |
| Comment on a file, a hunk or a line | ✅ | 0cfc1a4 |
| Navigate hunk by hunk | ✅ | 059d61a |
| Open the cockpit with no arguments | ✅ | 6d66307 |
| Send without Pi prints the bundle | ✅ | 70d2637 |
| Open the editor at the current file for more context | ✅ | 707861b |
| Toggle panes without hiding everything | ✅ | 5ec2cec |
| Show context-aware keybindings | ✅ | 2589b0c |
| Show a quiet title bar | ✅ | 8465ee1 |
| Show comment counts on the panes | ✅ | d0518d6 |
| Switch scope inside the cockpit | ✅ | 2dbcfc6 |
| Navigate between comments | ✅ | 29a3043 |
| Search the scope | ✅ | 0f7200e |
| Toggle a file between diff and full-file presentation | ✅ | 69012a9 |
| Switch between unified, split and auto layouts | ✅ | ec8a761 |
| Agent notes and replies | ✅ | f92ca85 |
| Watch a workspace review | ✅ | 6bee2a4 |
| A binary or oversized file is listed but not commentable | ✅ | acb68b1 |
| List only changed files | ✅ | f93ad1d |
| Selection loads the file automatically | ✅ | e9f978b |
| A comment survives the agent editing the same region | ✅ | d33c3fb |
| A comment that cannot be placed becomes stale | ✅ | d33c3fb |
| Send the review to Pi | ✅ | 813d5e0 |
| Cancel the review | ✅ | 813d5e0 |
| A crashed or timed-out cockpit sends nothing | ✅ | 813d5e0 |
| Every core command is machine-readable | ✅ | 33d083d |
| Prune review references | ✅ | 618e214 |
| The cockpit is a pure projection | ✅ | acb68b1 |
