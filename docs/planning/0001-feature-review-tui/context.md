---
feature: 0001-feature-review-tui
freshness: e596123e3270d7de7004719134c642ab9cd4c0fc
codegraph: not_initialized (empty tree, nothing to index)
generated_by: codebase-researcher
---

# Context: review — Unix-composed code-review tool (greenfield)

## Scope
- In: Go binary (module reviewcli.dev/review) + Pi extension under extensions/review-pi/
- Out: nvim plugin, daemon/socket, stream mode, Windows

## Files to Touch
| Symbol / Area | File (absolute) | Why |
|---------------|-----------------|-----|
| symbol / area | /home/buble/dev/projects/review-tui/go.mod | module reviewcli.dev/review; go 1.27 |
| wire | /home/buble/dev/projects/review-tui/internal/wire/records.go (+ _test) | leaf codec: envelope + records |
| gitx | /home/buble/dev/projects/review-tui/internal/gitx/plumbing.go (+ _test) | temp index, read-tree/add/write-tree/commit-tree, refs |
| snapshot | /home/buble/dev/projects/review-tui/internal/snapshot/snapshot.go (+ _test) | turn lifecycle, scope->ref |
| store | /home/buble/dev/projects/review-tui/internal/store/store.go (+ _test) | .review/ layout, flock, atomic writes |
| anchor | /home/buble/dev/projects/review-tui/internal/anchor/anchor.go (+ _test) | pure reanchoring |
| bundle | /home/buble/dev/projects/review-tui/internal/bundle/bundle.go (+ _test) | markdown + handoff assembly |
| review | /home/buble/dev/projects/review-tui/internal/review/service.go (+ _test) | use-cases, ViewState assembly |
| rpc | /home/buble/dev/projects/review-tui/internal/rpc/rpc.go (+ _test) | stdio framing |
| tui | /home/buble/dev/projects/review-tui/internal/tui/model.go (+ _test) | render+input only |
| cli | /home/buble/dev/projects/review-tui/internal/cli/root.go (+ _test) | composition, flags, exit codes |
| main | /home/buble/dev/projects/review-tui/main.go | entrypoint, calls cli |
| import guard | /home/buble/dev/projects/review-tui/internal/tui/imports_test.go | asserts tui imports no gitx/store/snapshot |
| Pi ext | /home/buble/dev/projects/review-tui/.pi/extensions/review-pi/index.ts | /review command + snapshot hooks + handoff |
| Pi pkg | /home/buble/dev/projects/review-tui/.pi/extensions/review-pi/package.json | extension deps |
| Pi tsconfig | /home/buble/dev/projects/review-tui/.pi/extensions/review-pi/tsconfig.json | typing |
| docs | /home/buble/dev/projects/review-tui/README.md | Unix composition story + handoff contract + install |
| smoke | /home/buble/dev/projects/review-tui/scripts/smoke.sh | end-to-end: snapshot -> scope -> comment -> bundle |

## Contracts (verbatim from plan.md)
- Envelope: `{v:1, type, id, ts}` + one of snapshot/view/comment/bundle/handoff/ack/error; fields append-only; breaking change = v:2
- snapshot: session, turn, ref, commit, tree, skipped
- view: scope, session, refs{from,to}, files[{path,status,binary,additions,deletions,hunks[{id,header,oldStart,newStart,lines[],fingerprint}]}], comments[], capabilities
- comment: id, session, path, side(new|old), startLine, endLine, snapshotRef, hunkFingerprint, contextBefore, selectedText, contextAfter, body, state, createdAt
- bundle: bundleId, scope, refs, markdown, comments[]
- handoff: v, action(send|cancel), delivery(send|steer|followUp), bundleId, markdown, comments[]
- error: code, message, detail
- Refs: `refs/review/<session>/<turn>`, session `[A-Za-z0-9_-]+`, turn zero-padded int; validate at boundary
- Store: `.review/` at repo root: version, sessions/<sid>/session.json, turns/<n>.json, comments/<id>.json, handoff.json, lock; flock per session (LOCK_SH read, LOCK_EX one mutation, never across render or git call)
- Handoff: `review tui --scope X --handoff FILE` writes FILE tmp+rename as last action; absent/unparsable = cancel; exit 0 = TUI ran, 1 = error; cancel is not an exit code
- Exit codes: 0 ok, 1 error, 2 usage
- Import rules: anything→cli forbidden; gitx|store|anchor|bundle→review forbidden; tui→gitx|store|snapshot forbidden; wire→nothing internal; everyone→wire; review→capabilities; cli|rpc→review
- CLI owns JSON encoding; core returns typed values/errors, never os.Exit or prints

## Dependencies (verified present in the module cache — no network needed)
- github.com/charmbracelet/bubbletea v1.3.10, github.com/charmbracelet/bubbles v1.0.0, github.com/charmbracelet/lipgloss v1.1.0
- github.com/alecthomas/chroma/v2 v2.27.0, github.com/mattn/go-runewidth v0.0.30, golang.org/x/sys v0.49.0 (flock)
- Prefer stdlib `flag` over cobra for v1 (cobra v1.10.2 is available if subcommands grow).

## Extension delivery (how Pi actually loads it)
Pi discovers project extensions at `<repo>/.pi/extensions/` (a directory with an `index.ts` entry
point) and user extensions at `~/.pi/agent/extensions/` (docs/configuration.md lines 21-38,
docs/extensions.md line 46). Develop in `.pi/extensions/review-pi/`; document the one-line install
for other repos: `ln -s /home/buble/dev/projects/review-tui/.pi/extensions/review-pi ~/.pi/agent/extensions/review-pi`.
Project extensions load only after project trust, and only when Pi runs in that project.

## Pattern to Follow
- git plumbing (temp index + deterministic commit): model after `/home/buble/.local/share/mise/installs/pi/1.4.0/pi/examples/extensions/git-checkpoint.ts` (pi.exec style, but in Go use os/exec). Command sequence: `git read-tree` into GIT_INDEX_FILE temp under common dir; `git add` paths; `git write-tree`; `git commit-tree <tree> -p <parent>` with GIT_AUTHOR_* / GIT_COMMITTER_* fixed timestamps; `git update-ref refs/review/<s>/<t> <commit>`. Seed unborn HEAD from empty tree.
- Pi extension structure: registerCommand shape `/home/buble/.local/share/mise/installs/pi/1.4.0/pi/examples/extensions/bookmark.ts` (lines 13-20); ctx.sessionManager.getSessionFile() from `/home/buble/.local/share/mise/installs/pi/1.4.0/pi/examples/extensions/handoff.ts` (~112). ctx.ui.custom + tui.stop/start + spawnSync from `/home/buble/.local/share/mise/installs/pi/1.4.0/pi/examples/extensions/interactive-shell.ts` (lines 156-175).
- Bubble Tea app shape: tea.Model interface `/home/buble/go/pkg/mod/github.com/charmbracelet/bubbletea@v1.3.10/tea.go:44`; lipgloss layout `/home/buble/go/pkg/mod/github.com/charmbracelet/lipgloss@v1.1.0`; chroma `/home/buble/go/pkg/mod/github.com/alecthomas/chroma/v2@v2.27.0`. Use `modal-editor.ts` / `doom-overlay` under the pi extensions examples for modal input ideas only (TypeScript, not Go).
- Table-driven Go tests + temp git repos: `t.TempDir()` + `git init` + `git -c user.email=... -c user.name=...` flags for isolation; no global git config reliance.

## Tests
- Runner: `go test ./...` (no network, no CI)
- Affected: new *_test.go per package
- Integration infra: real git via os/exec in t.TempDir(); no DB/Kafka
- pty terminal-restoration check: no pty tool assumed available; skip if absent, document
- Guard test: tui package must not import gitx/store/snapshot

## Conventions & Boundaries
- File naming: snake-ish Go files (records.go, plumbing.go); one responsibility per package
- Error wrapping: fmt.Errorf("...: %w", err); typed errors (sentinel or struct) in core; no os.Exit below cli; no printing below cli
- Paths: resolve repo root once via git rev-parse --show-toplevel; store at root; refs validated at boundary
- JSON encoding only at cli/rpc boundary
- Prefer stdlib over cobra for CLI (flag package) — fewer deps, enough for v1; cobra available if needed

## Integration Points (non-obvious)
- Pi extension learns session id via `ctx.sessionManager.getSessionFile()` (verified in handoff.ts example)
- Env var `REVIEW_BIN` for binary path, fallback to `review` on PATH
- spawnSync with stdio:"inherit" inside ctx.ui.custom while TUI stopped (interactive-shell.ts pattern)
- Pi extension sends exactly one `sendUserMessage(md, { deliverAs })` when handoff action is send

## Risks / Assumptions
- Snapshot path must never touch user index/worktree/HEAD; phase-2 invariant test is the gate
- Terminal restoration after spawnSync depends on Pi tui.stop/start as documented
- Session identity derived from session file path; re-derive on every hook; fork/resume starts new session
- Concurrent access safe only because flock covers one op and git work happens outside lock
- Empty tree HEAD seeded from empty tree, not failure
