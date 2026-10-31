# UX round 2 — cockpit fixes and contract changes

Source: user review of the first usable cockpit (2026-10-31).
Status: approved by the user in conversation, decisions recorded per task.
Rule: one task = one commit, gates green, tree clean.

## Decisions taken by the user

| # | Decision |
|---|---|
| D1 | The files pane lists ONLY changed files. Commenting on arbitrary code is NOT the cockpit's job: `pi -> review tui -> (needs more context) -> nvim`. |
| D2 | `s` outside Pi prints the bundle markdown to stdout (after restoring the screen). |
| D3 | `review` with no arguments opens the cockpit in `turn` scope, falling back to `workspace` when no snapshots exist. |
| D4 | `c` is context sensitive: on a content line it is a LINE comment, on a hunk header it is a HUNK comment. `C` is a FILE-level comment. |

## Contract changes (behavior.feature must follow)

These change the frozen surface on purpose, because D1 narrows the cockpit:

- `Comment on a line outside any diff` — REMOVE from the cockpit's scope. Arbitrary-codebase commenting moves to the future nvim plugin (deferred, unchanged in the backlog). Replace it with `Open the editor at the current file for more context`.
- `A binary or oversized file is listed but not commentable` — keep, now scoped to changed files.
- ADD: `List only changed files`, `Selection loads the file automatically`, `Comment on a file, a hunk or a line`, `Navigate hunk by hunk`, `Open the cockpit with no arguments`, `Send without Pi prints the bundle`.
- `plan.md` "## Progress" must be regenerated so the mirror matches the new scenario list exactly (mechanical check: same count, same titles).

## T1 — Files pane: only changed files

Current: the pane renders the whole repository tree.
Required:
- List only paths with a change relative to the scope's base: statuses `M` (modified), `A` (added), `D` (deleted), `R` (renamed), `?` (untracked/new).
- Keep directory nesting, but only for directories that contain a changed file.
- Show status glyph, per-file `+N -M`, and markers for binary/too-large.
- Deleted files appear in the list and open with a clear "deleted" body (old side only), not an error.
- If nothing changed, the pane says so explicitly rather than rendering anything else.
- No toggle to a full tree: that mode is gone.

## T2 — Selection loads the file automatically

Current: moving in the files pane does not update the content pane; it needs `enter`.
Required:
- Moving the selection loads that file into the content pane without any other key.
- The load is debounced and cached per `(path, ref, side)` so fast scrolling does not spawn a request per keystroke.
- The content pane always shows the file the selection points to, even when the cursor is in another pane.
- Load errors render inside the content pane, never on stdout.
- `enter` keeps working (it should not be required).

## T3 — Fix arrow / CSI key parsing

Current: `internal/tui/runner.go` handles only `ESC [ A` and `ESC [ B`, with a 40 ms timer. Any CSI with parameters (`ESC [ 1 ; 5 B`, `ESC [ 5 ~`, `ESC [ H`, `ESC [ F`) decomposes and the leftover bytes fall through `keyForByte` as printable keys. Reported symptom: one arrow press jumps dozens of rows.
Required:
- Parse a full CSI sequence: `ESC [ <params> <final byte>`. Consume parameter bytes and intermediate bytes, never forward them to the model.
- Map at least: `A` up, `B` down, `C` right, `D` left, `H`/`1~`/`7~` home, `F`/`4~`/`8~` end, `5~` page up, `6~` page down.
- Unrecognised or malformed sequences are consumed and ignored.
- SS3 (`ESC O A`..`D`) handled the same way.
- A lone `ESC` (with the existing timeout) stays cancel.
- Byte-at-a-time printable input keeps working, including in the editor.
- Test: feed `\x1b[B` N times through the real reader and assert the selection advanced exactly N, never more; same for `\x1b[1;5B` and `\x1b[6~`.

## T4 — Comments visible on their line

Current: comments live only in the queue pane.
Required:
- In the content pane, a commented line shows an inline marker and the comment body (single line, truncated with `…`), in the theme's comment colour.
- Works for LINE and HUNK comments (hunk comment renders under the hunk header).
- FILE comments render in the file header row and in the queue.
- Stale comments render with a distinct marker and are never hidden.
- The editor replaces the inline marker while typing, so the line does not shift twice.

## T5 — Hunk navigation

Required keybinds, documented in the footer and `--help`:
- `n` next hunk, `p` previous hunk, wrapping across files (crossing into the next/previous changed file).
- `J` next file, `K` previous file.
- `g` first line, `G` last line of the content.
- `n`/`p` must not collide with the editor: inside the editor they insert characters.

## T6 — Comment scopes: line, hunk, file

Required:
- `c` on a content line posts a LINE comment anchored to that line.
- `c` on a hunk header posts a HUNK comment anchored to the hunk fingerprint.
- `C` posts a FILE comment anchored to the path at the current ref, with no line range.
- The wire `comment` record gains a `scope` field with values `line`, `hunk`, `file`. Append-only change: existing records without it read as `line`.
- File comments have empty `startLine`/`endLine`/`hunkFingerprint` and reanchor by path only.
- Hunk comments anchor by `hunkFingerprint` and reanchor like line comments.
- The bundle markdown groups comments by file, then by hunk, then by line, and labels the scope of each comment.
- The queue shows the scope badge.

## T7 — Human entry point

Current: the user must type `review tui --scope workspace --session try --handoff /tmp/h.json`.
Required:
- `review` with no arguments opens the cockpit in `turn` scope: the current session when it can be derived, otherwise the most recent session with snapshots in this repo.
- If no snapshots exist at all, fall back to `workspace` (capturing the workspace snapshot) instead of failing.
- Turn scope with no snapshots must say what to do (`run the agent once, or use --scope workspace`), not print a bare error.
- `--handoff` becomes optional: with Pi, the extension passes it; without it, D2 applies.
- `review tui --help` must show the short form first.

## T8 — `s` without Pi prints the bundle

Required:
- No `--handoff` given: on `s`, restore the terminal (alt screen off, termios restored) and write the bundle markdown to stdout, exactly once, with no extra logging.
- Exit 0. `q` prints nothing, exit 0.
- With `--handoff FILE`: unchanged behaviour (file written atomically, nothing on stdout).
- Never both.
- Test: PTY run without `--handoff`, press `s`, assert stdout contains the markdown and NOT the JSON handoff; assert the terminal is restored.

## T9 — Hand off to the editor for more context

Required:
- `e` opens `$EDITOR` (default `nvim`) at the current file and line, read-only from the cockpit's point of view: comments created in the editor are not picked up yet (that is the nvim plugin's future job).
- The cockpit stops its renderer, runs the editor with `stdio: inherit`, and resumes exactly like the Pi handoff.
- Returns to the same file, line and comment state.
- If the file cannot be opened at that ref (deleted/binary), say so in the footer instead of launching.

## Gates for every task

```sh
cd /home/buble/dev/projects/review-tui && \
mise exec go -- go vet ./... && \
mise exec go -- go test ./... -count=1 && \
bash scripts/smoke.sh && \
git status --porcelain   # must be empty after the commit
```

Coverage must not regress below: gitx 86.9, snapshot 86.2, review 92.2, rpc 82.1, tui 79.5, cli 70.6.

## Out of scope for this round

nvim plugin, socket transport, daemon, stream mode, split view, folds, LLM explanations.
