# UX round 4 — pane chrome, expanded diffs and wrapped keybinds

Source: user review of the cockpit (2026-11-01).
Status: implemented in one change set.

## T27 — Explorer pane title

Required:
- The files pane border title reads `Explorer`, not `files (N)`.
- The file count row inside the pane is removed; the tree starts at the first
  content row.
- Tests assert `╭─ Explorer` and the absence of `files (`.

## T28 — Diff pane header and footer

Required:
- The content pane border title carries the file header: path, status glyph and
  `+N -N` (`diff  path M +2 -0`).
- The comment summary (`Total comments N · this file M`) moves to the
  bottom-right interior row of the content pane.
- The scrolling range and file-level comment badge share the footer's left side.
- The same border header applies to the full-file presentation.

## T29 — Expanded diff and wrapped keybinds

Required:
- The unified and split diff presentations show the whole file: hunk headers
  stay, and unchanged lines fill the gaps before, between and after hunks.
- Removed, added and modified files all use the same expansion rule; a deleted
  file shows its old side only.
- The keybinds bar wraps below the first row when entries do not fit, with at
  most seven entries per row.
- The key token is painted with the theme accent colour; the description stays
  dim. Globals (`s send`, `q quit`) remain the last entries.
- Tests cover inter-hunk context, footer alignment, the seven-per-row cap and
  the key/description colours.

## T30 — Review follow-up: chrome, labels and navigation speed

Required:
- Pane footers live in the bottom border itself, not in a content row.
- The content border drops the `diff` word and reads `<path> <glyph> +N -N`.
  The separator rule uses the dim rule colour, not the light border colour.
- The files pane keybind title reads `Keys · Explorer`.
- `e`, `E` and `Q` are separate keybind entries with their own descriptions:
  Explorer, Content and Comments.
- The comments pane is `Comments`, includes sent comments in its count, embeds
  its title in the border, and starts hidden. `Q` toggles it.
- Cursor movement no longer re-tokenises the whole file: syntax highlighting is
  memoised per lexer and line. Benchmark: 500-line expanded diff navigation fell
  from ~66 ms to ~3.3 ms per render on the reference machine.
