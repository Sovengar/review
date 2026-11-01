# UX round 5 — standalone identity and workingtree scope

Source: CLI/UX contract change (2026-11-02).
Status: implemented.

This round supersedes the no-argument fallback in `behavior.feature` and renames
the public working-tree scope. The earlier planning documents remain readable as
history; where they say `workspace`, read `workingtree` for the public CLI.

## Standalone sessions

- Pi always passes `--session S` explicitly on its full `review tui ...` command.
- A standalone `review` or `review tui` without `--session` uses the local session
  id `default`. It does not derive a session from `PI_SESSION_ID`,
  `PI_SESSION_FILE`, `REVIEW_SESSION`, or the most recent snapshots.
- Explicit `--session S` still uses `S` exactly.
- Other commands keep the existing `resolveSession` fallback.

## Default scope

- `review` with no arguments and `review tui` without `--scope` open
  `workingtree`, never `turn`/`session`.
- Explicit `--scope turn` still opens the last turn. With no turn snapshots it
  keeps the actionable error instead of falling back.

## `workingtree` naming

- Canonical CLI value: `workingtree`.
- `workspace` remains accepted as an alias, for Pi and existing scripts.
- The internal snapshot kind and refs stay `workspace` / `w<NNNNNN>`; no data
  migration is needed.
- The cockpit title reads `WORKING TREE`; tab cycles
  `turn -> session -> workingtree -> turn`.
