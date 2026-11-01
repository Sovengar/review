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
make all            # test + build
make check          # build + vet + test + smoke (local gate = CI, never installs)
make smoke          # runs scripts/smoke.sh
make clean          # removes bin/
```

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
