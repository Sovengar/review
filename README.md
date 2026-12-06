# review

`review` is a Unix-composed code-review tool for agent-authored changes. It
captures immutable snapshots of the worktree in git refs, collects comments in
`.review/`, and hands the resulting bundle to Pi as one structured user message.
No forge, no remote, no commit, and no mutation of the user's index, worktree,
HEAD or user refs.

## Why snapshots

A review can stay open while the agent keeps editing, so the live worktree is not
a valid side of a diff. Every scope resolves to one or two immutable refs:

| Scope | Diff |
| --- | --- |
| `turn` | the snapshot that opened this turn → the newest snapshot |
| `session` | first turn snapshot → current turn snapshot |
| `workingtree` | `HEAD` → a workingtree snapshot captured when the scope opens |
| `commit` | first parent of the commit → the commit (`--rev`) |
| `commits` | first parent of the oldest commit → the newest (`--from` and `--to`) |

Commit scopes read existing git objects only. They never check out, reset or
create a temporary worktree, so the index, HEAD, worktree and user refs stay
untouched. A root commit diffs against the empty tree. A commit range is
inclusive of both endpoints and compares only against first parents, so a merge
commit contributes the changes its first parent did not already have.

Opening `workingtree` pays one snapshot; an already-open review keeps its ref even
if the worktree moves. `workspace` is only a legacy alias for `workingtree`,
accepted everywhere a scope is accepted; the internal snapshot kind stays
`workspace`. Prefer `workingtree` in new scripts. See
[ADR 0001](docs/adr/0001-snapshot-refs-as-review-source-of-truth.md) for the
discarded alternatives and the temp-index invariant.

## Build and test

```sh
make build            # bin/review
make test             # go vet + go test -race -count=1
make fmt-check        # gofmt only: seconds, no network
make lint             # golangci-lint, version pinned in the Makefile
make vuln             # govulncheck, version pinned in the Makefile
make pre-push         # the CI commit stage, in CI's order
```

No network is required at runtime. The core uses git plumbing; the cockpit uses
the terminal only.

## Pipeline

One workflow, `.github/workflows/ci.yml`, for every commit: every branch push runs
the commit stage, and a non-draft pull request adds the mutation gate. There is no
second "fast" workflow and no `paths:` filter, so a required check can never be
left pending by a skipped run.

```mermaid
flowchart TD
    A[push to any branch / PR] --> B[Lint: golangci-lint, version pinned]
    A --> C[Test]
    C --> C1[build bin/review]
    C1 --> C2[go test -race + coverage profile]
    C2 --> C3[smoke: the built binary in a throwaway repo]
    C3 --> C4[coverage gate: 100% of the diff vs merge-base]
    C4 --> D{PR, not draft?}
    D -->|yes| E[Mutation: gremlins on the diff, allowlist, timeouts]
    G[tag v*] --> H[Release: version check, cross-compile, checksums, immutable]
```

- **Required checks**: `Lint`, `Test`, `Mutation`.
  `scripts/setup-repo-protection.sh` derives the contexts from real check runs.
- **Coverage of the diff, not the total.** `scripts/diff-coverage.sh` demands 100%
  of the touched statements and prints the project total as information. There is
  no total floor anywhere.
- **Mutation of the diff, not the module.** `scripts/mutate.sh` measures
  `git diff <base>...HEAD`, blocks new survivors found in `.mutation-allowlist`
  and new hangs not recorded in `.mutation-timeouts`. "Could not measure" is a red
  verdict, never a skip.
- **Release from a tag only.** `.github/workflows/release.yml` refuses a tag that
  is not reachable from the default branch, refuses a version that already has a
  release, refuses a tag that disagrees with `cli.Version`, publishes four static
  binaries plus `checksums.txt`. Known gap: it rebuilds instead of promoting the
  binary CI tested.
- **Local loop.** `make pre-push` replays the commit stage in the same order.
  `make hooks` wires `.githooks/`: `pre-commit` is gofmt + vet (seconds),
  `pre-push` is opt-in (`git config hooks.prepush true`, or `PREPUSH=1 git push`)
  and calls `make pre-push`. CI stays the authority.
- **Remote verdict.** `make watch-ci` (or `scripts/watch-ci.sh [PR|branch]`) blocks
  on the forge and exits `0` green, `1` red, `2` could not watch, so it works as a
  background job instead of manual polling.

## Core commands

Every non-interactive command writes exactly one JSON document to stdout.
Diagnostics go to stderr. Exit codes: `0` ok, `1` error, `2` usage.

```sh
review version
review snapshot   [--session S] [--kind turn|workingtree] [--turn-start]
review scope      <turn|session|workingtree> [--session S]
review scope      commit --rev REV [--session S]
review scope      commits --from REV --to REV [--session S]
review tree       --at REF
review file       PATH --at REF [--side new|old]
review comment    add|list|update|delete ...
review bundle     build --session S [--scope turn|session|workingtree]
                  [--rev REV | --from REV --to REV] [--task ID]
review coverage   --task ID [--scope turn|session|workingtree] [--markdown]
review coverage   --issue REF [--title T] [--markdown]
review coverage   --spec PATH [--title T] [--markdown]
review coverage   --text-file PATH [--title T] [--coverprofile FILE] [--markdown]
review diff       [--scope turn|session|workingtree|commit|commits]
                  [--rev REV | --from REV --to REV] [--session S]
review clean      [--session S]
review rpc        --stdio
review tui        --scope turn|session|workingtree --handoff FILE [--session S]
review tui        --scope commit --rev REV --handoff FILE [--session S]
review tui        --scope commits --from REV --to REV --handoff FILE [--session S]
```

```sh
review scope commit --rev HEAD~2 --session s | jq .refs
review diff --scope commits --from HEAD~3 --to HEAD | delta
```

`view.scope` carries the kind (`commit` or `commits`) and `view.refs` carries the
resolved `from`/`to` object ids. An unknown revision, a missing `--rev`, or a
`--from` that is not an ancestor of `--to` fails with an actionable message.

With no scope, `review` and `review tui` open `workingtree`. A standalone review
uses the local session id `default`; Pi always passes `--session` and `--scope`
explicitly. `workspace` remains a deprecated alias for `workingtree`.

Records carry an envelope `{v,type,id,ts}` plus their payload. Fields are
append-only: unknown fields are ignored and preserved, and a breaking change
ships as `v:2` next to `v:1`. `review rpc --stdio` speaks the same records as one
JSON object per line.

## Store and refs

- Snapshots live in git: `refs/review/<session>/t<NNNNNN>` and
  `refs/review/<session>/w<NNNNNN>`.
- Durable state lives at the repo root: `.review/version`,
  `sessions/<sid>/session.json`, `turns/`, `comments/<id>.json`,
  `handoff.json`, and `lock`.
- `.review/` is gitignored. `review clean` removes every ref under
  `refs/review/`, workspace snapshots included, plus leaked private temp indexes;
  no other ref is touched.
- Comment writes are atomic and protected by `flock` for one operation at a time.
  Git work happens outside the lock.

### Watching a workingtree review

```sh
review tui --scope workingtree --watch
```

`--watch` polls the worktree (workingtree scope only), waits for the changes to
settle, then captures a fresh workingtree snapshot and reloads the diff. It is
debounced; no stdout is written while the cockpit is running.

Turn and session scopes are live without any flag: the cockpit polls the ref
names and the recorded turn boundary, so a finished agent turn appears in an
open side pane on its own. The cursor stays on the same file and line, and an
empty turn falls back to the working tree like the first open does.

For a pager-friendly escape hatch, pipe the raw patch instead of opening the
cockpit:

```sh
review diff --scope workingtree | delta
```

`review diff` writes only the unified patch, no JSON and no colour, so any pager
works.

## Cockpit

Changed lines use delta's within-line diff: the removed and added sides of a
block are paired, tokenised and aligned, and only the sections that really
changed get a red or green block. No line is tinted end to end, so the diff
stays quiet and the eye lands on the words that moved. A line with no
homologous partner shows no block at all; the coloured gutter sign still marks
it as added or removed.

The TUI is a pure projection of one `State` struct. It performs no git invocation
and no store mutation logic; tree, file, comment, bundle and handoff operations go
through the `review` service.

Keys: `tab` scope · `ctrl-c` commit hashes picker · `j`/`k` move · `J`/`K` hunk ·
`{`/`}` file · `g`/`G` first/last line · `/` search · `[`/`]` comment ·
`enter` open · `v` view menu (`v` layout stacked/split/none/auto · `r` agent replies ·
`esc` cancel) ·
`c` comment menu (`c` line/hunk · `f` file · `x` expand · `esc` cancel) ·
`e` explorer ·
`E` $EDITOR · `C` comments overlay · `T` requirement tests overlay ·
`x` delete · `space` open/collapse thread ·
`s` send · `q`/`esc` cancel. `review --help` prints the same table.

The comment menu and the view menu are not overlays: pressing `c` or `v` in the
diff swaps the keybind section for its own keys, and any key outside the menu cancels it and keeps its
normal meaning. From the explorer `c` comments the whole file directly, because
a file row has no line to anchor to. `x` expands the comment under the cursor;
when a file carries several file-level comments, repeating `cx` walks them and
the diff footer shows which one is current (`2/3`).

The commit hashes picker (`ctrl-c`) lists the repository commits newest first with short
hash, date and subject. `enter` reviews one commit. `space` marks a range
endpoint, then `enter` reviews the inclusive range between the mark and the
cursor. `esc` closes the picker without changing scope. The title shows the
scope and the short commit ids. Comments anchor and reanchor against the `to`
commit, so the usual comment, queue, send and bundle flow keeps working.

A comment and a reply differ by shape, not by authorship: a reply is
`review comment add --parent <id>`, and either one can be written by the user
or by the agent (`--author agent`). Navigation walks threads only, so a reply
is never a stop of its own: the comments overlay counts it under its root
(`space` opens the conversation) and the comment overlay shows the whole
thread. Agent-authored comments stay hidden in the diff until you press `vr`;
the overlays always list them. Both travel into the bundle, replies grouped
under the root they answer with their author named on the reply heading.

`review tui --task <id>` enables the `T` overlay: one row per ACCEPTANCE
CRITERIA bullet of the tsk task, each with its verdict and the tests that pin
it. It floats over the diff and never shrinks it.

The requirement source is any of: `--task <id>` (tsk), `--issue <ref>` (GitHub via
`gh`, GitLab via `glab`, or any tracker through `cmd:<command>`), `--spec <path>`
for a swe-workflow spec, or `--text-file <path>` for a pasted body (`-` reads
stdin).

`--spec` accepts a `behavior.feature` (one row per `Scenario` / `Scenario
Outline`, its steps kept as the row detail), a planning directory (where
`behavior.feature` wins over `plan.md`), or a markdown plan (bullets under
`ACCEPTANCE CRITERIA`, else every bullet). Supported issue
forms: `gh:123`, `gh:owner/repo#123`, `github:123`, a GitHub issue URL,
`glab:123`, `group/project#123`, a GitLab issue URL, and
`cmd:glab issue view 4 -F json`. The command must print markdown; the parser
only reads the ACCEPTANCE CRITERIA bullets.

`review coverage --task <id>`
prints the same matrix as JSON, and `review bundle build --task <id>` appends it
to the bundle markdown. This is semantic coverage: a verdict says whether a test
names and asserts the criterion; `--coverprofile` adds a line-coverage number as
a clearly separate signal. The pairing is heuristic (shared words and changed
identifiers) and needs no model call.
Binary files and files above 1 MiB are listed with their kind and shown as a
one-line message; they are never commentable.

## Handoff contract

`review tui --scope X --handoff FILE` writes `FILE` with tmp+rename as its last
action. Absent or unparsable `FILE` means cancel.

```json
{
  "v": 1,
  "type": "handoff",
  "action": "send | cancel",
  "delivery": "send | steer | followUp",
  "bundleId": "...",
  "markdown": "...",
  "comments": []
}
```

The cockpit exits `0` when it ran, `1` on error. Cancel is an action, never an
exit code. On `send`, the Pi extension delivers exactly one
`sendUserMessage(markdown, { deliverAs })`; on `cancel` or a missing handoff it
delivers nothing. Pending comments stay pending on cancel and on a crash.

## Pi extension

The extension is installed at `~/.pi/agent/extensions/review-pi` as real files.
It is not a repository artifact: this repo no longer ships `.pi/extensions/`.
The user-owned installation is what Pi loads for every project.

`/review` opens the last turn, `/review session` opens the whole session, and
`/review workingtree` pins a workingtree snapshot. Commit scopes are available
through the cockpit picker (`ctrl-c`); the Pi full command always passes `--scope`
and `--session` explicitly (the older `workspace` name is
still accepted as an alias). Optional `steer` / `followUp` select the Pi
delivery mode. The binary is `$REVIEW_BIN`, falling back to
`review` on `PATH`.

The extension records the turn boundary on `agent_start` (`snapshot
--turn-start`) and closes it on `agent_settled` (`--turn-end`), so `turn` is the
work of the current turn even when that turn changed nothing. While a turn is
still running and has not written a snapshot yet, `turn` keeps showing the
previous finished turn instead of going blank. It suspends Pi's TUI
with `tui.stop()` while the cockpit runs, restores it with `tui.start()`, and
re-derives the session id from Pi's session file on every hook.

## Smoke test

```sh
make smoke            # builds bin/review, then runs it
scripts/smoke.sh bin/review
```

It takes the built binary (never the sources), creates a throwaway git
repository, captures snapshots, opens `turn`, comments, builds a bundle, checks
that the error paths exit non-zero, cleans refs, and verifies that no user ref and
no HEAD moved.

## Toolchain

Always run tests with the mise-managed Go:

```sh
mise exec go -- go test ./...
```

`/usr/bin/go` is 1.27.1-X while the mise GOROOT is 1.27.3; a fresh shell without
mise fails to compile. Never invoke the system `go` directly.

## Cockpit raw mode

The cockpit uses Go's stdlib terminal ioctls (`golang.org/x/sys/unix`) for raw
mode instead of bubbletea because bubbletea's transitive modules are absent from
the offline module cache (`GOPROXY=off`). The pure `Model` is table-testable
without a PTY; `runLineMode` is the fallback when `IoctlGetTermios` fails.
