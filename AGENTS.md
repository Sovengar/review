# AGENTS.md — review

Guide for agents with no prior context about this project.

## What it is

`review` is a Unix-composed code-review tool for agent-authored changes. It
captures immutable snapshots in git refs, collects comments in `.review/`, and
hands the result to Pi as one structured message. No forge, no remote, no
commit, and no mutation of the user's index, worktree, HEAD or user refs.

## Stack

- Go 1.27, module `reviewcli.dev/review`
- `github.com/charmbracelet/lipgloss`, `github.com/charmbracelet/x/ansi`
- `github.com/alecthomas/chroma/v2` for syntax highlighting
- Binary name: **`review`**

## Commands

```bash
make build          # compiles to bin/review (local repo artifact)
make install        # installs to $(PREFIX)/bin/review (default ~/.local/bin/review)
make uninstall      # uninstalls from $(PREFIX)/bin/review
make test           # go vet + go test -race
make fmt-check      # gofmt only: seconds, no network, before the linter
make lint           # golangci-lint, version pinned in the Makefile
make vuln           # govulncheck, version pinned in the Makefile
make all            # test + build
make check          # fmt-check + build + vet + lint + vuln + test + smoke (never installs)
make smoke          # acceptance smoke on bin/review
make pre-push       # the CI commit stage, in CI's order (run before pushing)
make coverage-check # diff coverage gate against main (total printed, never enforced)
make mutate-diff    # mutation gate on this branch's diff (slow, PR only in CI)
make hooks          # git config core.hooksPath .githooks
make init           # hooks + tool check + next steps, for a fresh clone
make watch-ci       # block until the remote verdict: 0 green, 1 red, 2 unwatchable
make clean          # removes bin/
```

## CI/CD

One workflow for every commit: `.github/workflows/ci.yml`. Every branch push runs
the commit stage, and a non-draft PR adds mutation. There is no second "fast"
workflow, no `paths:` filter, and no manual gate.

| Job | Steps | Duration budget |
| --- | --- | --- |
| `Lint` | `make fmt-check` then `make lint` (golangci-lint pinned in the Makefile) | 10 min |
| `Vuln` | `make vuln` (govulncheck pinned in the Makefile) — NOT a required check, it needs the network | 10 min |
| `Test` | `make build` → `go test -race` + profile → `scripts/smoke.sh bin/review` → diff coverage | 15 min |
| `Mutation` | shell suites → calibration → `scripts/mutate.sh --diff --ci` | 25 min |

Required check contexts are `Lint`, `Test`, `Mutation`
(`scripts/setup-repo-protection.sh` derives them from real check runs).

- **Build first, test the artifact.** `Test` builds once and everything after it
  exercises `bin/review`, so a green means the binary works, not that the sources
  compile.
- **Coverage gates the diff, not the total.** `scripts/diff-coverage.sh` compares
  against the merge-base and demands 100% of the touched statements. The project
  total is printed and never enforced; there is no total floor to recompute.
- **Mutation only on the diff.** `scripts/mutate.sh` reads
  `MUTATE_EXCLUDE` from the Makefile, runs gremlins over
  `git diff <base>...HEAD`, and compares survivors with `.mutation-allowlist`.
  "Not measured" is red. Hangs are recorded per file in `.mutation-timeouts`.
- **Release is tag-only.** `.github/workflows/release.yml` publishes `v*` only,
  refuses a tag not reachable from the default branch, refuses an existing
  release, refuses a tag that disagrees with `cli.Version`, and attaches
  `checksums.txt`. It **promotes**: `Test` builds the release set once
  (`review-dist`) and the release downloads that artifact of the green CI run of
  the tagged commit instead of rebuilding it. Linux only (`linux/amd64`,
  `linux/arm64`): `internal/tui` uses `unix.TCGETS/TCSETS`, which `x/sys/unix`
  does not define on darwin, so a darwin target does not compile.
- **Local parity.** `make pre-push` runs the same stages in the same order. The
  `pre-push` hook is opt-in (`git config hooks.prepush true`, or
  `PREPUSH=1 git push`); `pre-commit` is gofmt + vet and always on once
  `make hooks` has run. CI is the authority.
- **Watch, do not poll.** `scripts/watch-ci.sh` (or `make watch-ci`) blocks on
  the forge and exits with the verdict, so it can be a background job.

## Crucial step after any code change

**Build before ending the turn** (tests with `go run` do not update the
installed binary; the user runs the bin from `~/.local/bin`, not the repo):

```bash
make build
```

Run it ALWAYS after finishing a code task, after verification (`make test`).
If the user runs the installed binary, also run `make install`.

Without this step, any verification the user does on the TUI uses the old
version.
