# UX round 3 — cockpit ergonomics, search, and agent notes

Source: user review of the second cockpit (2026-10-31/11-01).
Status: approved tasks, with two keybinding conflicts resolved here (see "Resolved conflicts").
Rule: one task = one commit, gates green, tree clean.

## Context for whoever implements this

The product is a review cockpit for diffs an AI agent produced.

- Repo: `reviewcli.dev/review` at `/home/buble/dev/projects/review-tui`.
- One Go binary `review`: non-interactive core (`internal/{wire,gitx,snapshot,store,anchor,bundle,review,rpc,cli}`) plus the TUI (`internal/tui`).
- The TUI is a pure projection of `Model.State`; it imports no `gitx`/`store`/`snapshot` (guard test `internal/tui/imports_test.go`).
- Diffs come from snapshots: `turn` = Sn..Sn+1, `session` = S0..Sn+1, `workspace` = HEAD..current workspace snapshot. All immutable refs under `refs/review/`.
- Comments are anchored records (`scope`: line|hunk|file) with reanchoring; the bundle is the message handed to Pi.
- Read `docs/planning/0001-feature-review-tui/{plan.md,behavior.feature,context.md}` and `ux-round2.md` first. `plan.md` "## Progress" mirrors `behavior.feature` exactly; keep it that way.
- Hunk (0.24) is a reference for behaviour ONLY: read its README and `dist/npm/extension/extension-api/types.d.ts` under `~/.local/share/mise/installs/npm-hunkdiff/latest/node_modules/hunkdiff/`. Never import it, never shell out to it, never copy its code.
- tsk (`/home/buble/dev/projects/tsk`) is a READ-ONLY reference for the keybinds bar: `internal/tui/keybindsbar.go` and `internal/tui/bordered/`. Copy the pattern, not the code.

## Resolved conflicts (do not re-litigate)

1. `e` = toggle explorer pane (user's request) collides with the existing editor handoff. The editor handoff moves to `O`.
2. Final key map, decided by the user (overrides round 2's `n`/`p` for hunks):
   - hunk: `J` / `K` and `ctrl+up` / `ctrl+down` (both must work, both must move exactly one hunk)
   - file: `{` / `}`
   - comment: `[` / `]`
   - search: `n` / `N` (after `/`)
   - first / last line: `g` / `G`
   Round 2 bound `J`/`K` to file navigation and `n`/`p` to hunks; that is superseded and its tests must be updated, not deleted.
3. `q` stays quit. `Q` toggles the queue.

## T11 — Hunk navigation on `J`/`K` and `ctrl+up`/`ctrl+down`, and why `J`/`K` did nothing

Reported: "creo que el J/K no funcionan"; the user then specified that `J`/`K` and `ctrl+up`/`ctrl+down` must scroll through HUNKS.

Required:
- `J` = next hunk, `K` = previous hunk, wrapping across files (crossing into the next/previous changed file).
- `ctrl+down` = next hunk, `ctrl+up` = previous hunk, same semantics. The key decoder must already produce distinct names for them (T3 parsed CSI; `ESC [ 1 ; 5 B` is `ctrl+down`) — verify, and add the names if missing.
- Remove `n`/`p` as hunk navigation (they become search next/previous, T18) and remove `J`/`K` from file navigation; file navigation becomes `{`/`}`.
- Round 2's tests that asserted `J`/`K` moved files must be updated to the new map, not deleted.
- Investigate why the previous `J`/`K` appeared dead (`gotoFile` likely no-ops with a single changed file) and make any no-op visible in the footer (`only one changed file`) instead of silently ignoring the key.
- Acceptance: with N hunks across M files, `J` pressed N times traverses every hunk exactly once and wraps; the content pane scrolls so the hunk header is visible; the file selection follows when the hunk belongs to another file.
- PTY test: press `J` 5 times across 3 files and assert the visited hunk sequence; same for `ctrl+down` and backwards.

## T12 — Toggleable panes and the editor handoff key

Required:
- `e` toggles the explorer (files) pane.
- `E` toggles the editor (content) pane.
- `Q` toggles the queue pane.
- `q` quits (unchanged).
- `O` opens `$EDITOR` at the current file:line (this is the old `e` behaviour from T9, unchanged otherwise).
- Never allow all three panes hidden: when the last visible pane would be hidden, re-show the content pane and say why in the footer.
- Layout must recompute: hidden panes release their width to the visible ones; the frame still fills `cols x rows` exactly.
- Focus must move to a visible pane when its pane is hidden.
- Persist nothing; toggles are per-run.

## T13 — Keybinds bar inside a rounded border, context aware

Current: one flat `keys: ...` line that omits most bindings and overflows.
Required:
- A dedicated bar at the bottom, drawn with a rounded border and a title, like tsk's `KeybindsBar` (read `internal/tui/keybindsbar.go` and `internal/tui/bordered/` for the pattern; lipgloss `RoundedBorder` is fine, we do not need tsk's package).
- The entries depend on the focused pane, the active overlay/editor, and the scope:
  - files pane: `j/k move · J/K file · enter open · e hide`
  - content: `j/k line · J/K ctrl-↑↓ hunk · {/} file · [/] comment · c comment · C file comment · n/N search · p presentation · v layout · O editor`
  - queue: `j/k move · enter jump · x delete · Q hide`
  - editor open: `enter save · esc cancel · ctrl-j newline`
- Every key the model handles appears in exactly one of these lists. Add a test that enumerates the model's handled keys and asserts each is present in the bar for its context (a table in the test, not reflection).
- Truncate gracefully on narrow terminals, and never wrap into a second line (the frame height is fixed).

## T14 — Switch scope inside the TUI

Required:
- `1` = turn (last turn), `2` = session (all turns in this session), `3` = workspace.
- Switching re-resolves the view through the core: new refs, new file list, new content, and the comment set for that scope.
- The selection resets to the first file; comments of the previous scope are not shown (they belong to another view).
- If a scope cannot be resolved (no snapshots for `turn`), show the reason in the footer and stay on the current scope; do not exit.
- The active scope is visible in the title bar and highlighted in the keybinds bar.

## T15 — Title bar without noise

Reported: "no sé qué me aporta ver try/t0000001 -> try/t0000002" and "no necesito ver files 1".
Required:
- Title shows: `review`, the scope (`TURN`/`SESSION`/`WORKSPACE`) and, only when it is not derivable, the short session id (8 chars).
- Remove `files N` from the title (counts move to T16).
- Remove the raw ref pair from the title. Keep it reachable on demand (`i` toggles an info line) instead of always visible.
- One line, no wrapping, truncated with `…`.

## T16 — Counts on the diff pane border

Required:
- The content pane's border title reads `Total comments N · this file M` (N = all comments in the scope, M = comments whose path equals the current file).
- The queue pane's title reads `queue N` and still shows the list.
- Counts update immediately after add/delete, without a redraw of the whole view being required (the model already re-renders on change).

## T17 — Layout: unified, split, auto

Required:
- `v` cycles `unified -> split -> auto`.
- `split` renders old and new side by side with a centre separator, each side with its own line-number column, keeping `+`/`-`/context colouring.
- `auto` picks split when `cols` allow two readable columns (>= 160 total, same rule Hunk uses) and unified otherwise; it must re-evaluate on resize.
- Hunk navigation, current line, inline comment markers and comment placement keep working in all three layouts (row -> (file,line) mapping must be layout aware).
- The chosen layout is shown in the keybinds bar and survives scope switches within the run.
- Tests: a PTY test at 200x40 asserting split has two number columns and a separator, and one at 100x40 asserting auto chose unified.

## T18 — Search (grep) inside the cockpit

Required:
- `/` opens a search input in the footer (real input with cursor, esc cancels).
- The pattern is a Go regular expression when valid, otherwise a literal substring; invalid regex falls back to literal with a footer hint instead of an error.
- Search runs over the current scope's diff: all changed files' content (both sides), not just the visible hunk.
- `enter` jumps to the first match in reading order (file, then line); `n` next match, `N` previous, wrapping, and crossing into other files updates the file selection and scroll.
- Matches are highlighted with two tones: all matches, and the current one (Hunk uses `match`/`current`); visible only while a search is active.
- `esc` clears the search and restores the cursor.
- Empty result: footer says `no match`; do not move.
- Tests: a case per behaviour above, plus a PTY test from `/` to `n` crossing a file boundary.

## T19 — Navigate between comments

Required:
- `[` previous comment, `]` next comment, wrapping across files (hunks stay on `J`/`K`, T11).
- Jumping to a comment selects its file, scrolls so its line is visible, and puts the line cursor on it.
- Works for line, hunk and file scope comments (file comment jumps to the file header).
- Footer shows the comment index (`3/7`) while navigating.

## T20 — Agent notes and replies

Required:
- Wire `comment` record gains, append-only:
  - `author`: `user` | `agent` (absent reads as `user`),
  - `parentId`: optional, for replies.
- A reply's `parentId` must reference an existing comment in the same session and scope; a reply inherits its parent's `path`/`scope` unless it sets its own line range (thread view groups by parent).
- CLI additions, machine-readable like the rest:
  - `review comment add --author agent ...` (default stays `user`)
  - `review comment add --parent <id> ...` for replies
  - `review comment list --author agent --scope file|hunk|line --json`
- TUI:
  - agent notes render with a distinct marker/colour and are HIDDEN by default;
  - `a` toggles agent notes; the keybinds bar reflects the state;
  - replies render indented under their parent in the queue, and inline as a nested marker;
  - the queue title shows user and agent counts separately (`queue 3 · agent 2`).
- Bundle: agent notes are included in a separate section, and replies are grouped under the comment they answer. The markdown must make authorship explicit.
- The agent (Pi) posts notes by running the CLI, so the extension needs no change.
- Tests: record compatibility (`author`/`parentId` absent), invalid parent rejected, hide-by-default rendering, bundle sections.

## T21 — Port candidates found in Hunk (investigated)

Hunk's own feature list was checked against ours. Do these, they are cheap and fit:
1. `--watch`: `review tui --watch` re-snapshots and reloads when the worktree changes (workspace scope only). Debounced.
2. Pager-friendly escape hatch already exists (`review diff | delta`); document it in the README next to `--watch`.
3. Sidebar/pane toggles: covered by T12, no extra work.
4. Mouse support: DO NOT port now. It fights the keyboard-first model and the row->line mapping. Record it as deferred.
5. Keybinding remapping via a config file: DEFER. Record it.

## T22 — File presentation: raw diff vs full file (answers "file presentation: raw diff de hunk")

In Hunk, a file can be presented either as its **diff** or as a **complete, syntax-highlighted document** (`hunk open <file>`); "raw diff" is the default presentation, and extensions may replace it per file.

For us:
- `p` toggles the current file between `diff` and `file` presentation.
- `diff`: only the hunks, as today.
- `file`: the whole file at the scope's `to` ref, with the changed lines highlighted inside it, unchanged context visible, syntax highlighting, and comment markers preserved.
- The presentation is per file and remembered while the scope is open.
- The diff-only invariants still hold in `file`: line numbers are the file's own, comments anchor to `to`-ref line numbers, hunk navigation jumps to the hunk's first line inside the file.
- Deleted files only offer `diff` (the `to` side does not exist); the key reports that in the footer.
- Tests: toggle preserves the cursor on the same source line, `file` view contains unchanged lines that `diff` hides, and comment markers survive the toggle.

## Gates for every task

```sh
cd /home/buble/dev/projects/review-tui && \
mise exec go -- go vet ./... && \
mise exec go -- go test ./... -count=1 && \
bash scripts/smoke.sh && \
git status --porcelain   # empty after the commit
```

Coverage floors (do not go below): gitx 87.0, snapshot 86.9, review 94.9, rpc 82.1, tui 80.0, cli 75.9, store 67.2, bundle 60.4, anchor 91.1, wire 71.7.

## Not in this round

nvim plugin, socket transport, daemon, folds, structural diffing, mouse, keybinding remap config, delta/hunk as a renderer (they remain external pagers only).
