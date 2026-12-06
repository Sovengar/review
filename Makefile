BINARY  := review
PREFIX  ?= $(HOME)/.local
BINDIR  := $(PREFIX)/bin
PKG     := .
PACKAGES := ./...
# The mise GOROOT and /usr/bin/go disagree on patch versions, so the local loop always
# compiles with mise. CI has no mise and sets GO=go, so the same Makefile works on a runner.
GO      ?= $(shell command -v mise >/dev/null 2>&1 && echo 'mise exec go -- go' || echo go)
# Pinned, in the repo: the CI cache key includes this Makefile, and a runner and a laptop
# must produce the same verdict. Bumping the linter is a line in this file, not a tag drift.
GOLANGCI_VERSION ?= v2.15.0
# Pinned here too: the scan reaches the vulnerability database, so it is its own
# command and its own CI job, never a step inside the format/lint signal.
GOVULNCHECK_VERSION ?= v1.10.0
# --allow-parallel-runners: an editor's linter and this target can legitimately overlap;
# without the flag the second one refuses to start instead of queueing.
LINT    := $(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) run --allow-parallel-runners
COVER_PROFILE ?= coverage.out
MUTATE_BASE ?= main

# Mutation gate scope. Only the packages that carry logic are gated: the root package is
# the entry point and the CLI wiring, and its behaviour is covered by the acceptance smoke.
# scripts/mutate.sh reads this variable, so `make mutate` and CI gate the same set.
MUTATE_EXCLUDE ?= ^main\.go$

.PHONY: all test fmt-check lint vuln check build install uninstall clean smoke pre-push coverage coverage-check mutate mutate-diff hooks init watch-ci help

all: test build

test:
	$(GO) vet $(PACKAGES)
	$(GO) test -race -count=1 $(PACKAGES)

fmt-check:
	@scripts/fmt-check.sh

vuln:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

lint:
	$(LINT)

# One-shot local gate: build + lint + test + smoke. Never installs.
# `go build ./...` is kept in addition to `build`: `build` only compiles the main
# package reachable from $(PKG), the full-tree compile also covers packages it does not import.
check: fmt-check build lint vuln test smoke
	$(GO) build $(PACKAGES)

# Compile into the repo-local artifact bin/$(BINARY) (gitignored). Never installs.
build:
	$(GO) build -o bin/$(BINARY) $(PKG)
	@echo "✓ built bin/$(BINARY)"

# Copy the already-built artifact to its final location. Never compiles.
# Honors PREFIX and staged installs via DESTDIR.
install: build
	install -d $(DESTDIR)$(BINDIR)
	install -m 0755 bin/$(BINARY) $(DESTDIR)$(BINDIR)/$(BINARY)
	@echo "✓ installed to $(DESTDIR)$(BINDIR)/$(BINARY)"

uninstall:
	rm -f $(DESTDIR)$(BINDIR)/$(BINARY)

# Acceptance stage on the built artifact. Never compiles anything itself.
smoke: build
	@scripts/smoke.sh bin/$(BINARY)

# The local mirror of the CI commit stage, meant to run BEFORE the push leaves the machine.
#
# Same stages, same order, same tools as .github/workflows/ci.yml: build the artifact,
# vet, lint, run the whole suite ONCE with the race detector and an atomic coverage
# profile (so there is no second test run for coverage), smoke the built binary, then gate
# the diff coverage. Green here should mean green there; a red one is cheaper here.
#
# Deliberately NOT included: mutation (25m in CI, run it with `make mutate-diff` when the
# change touches logic worth attacking).
pre-push:
	@echo "==> build"
	@$(GO) build -o bin/$(BINARY) $(PKG)
	@$(GO) build $(PACKAGES)
	@echo "==> vet"
	@$(GO) vet $(PACKAGES)
	@echo "==> fmt-check"
	@scripts/fmt-check.sh
	@echo "==> lint"
	@$(LINT)
	@echo "==> vulnerability scan"
	@$(MAKE) --no-print-directory vuln
	@echo "==> test (race + coverage profile)"
	@$(GO) test -race -count=1 -covermode=atomic -coverprofile=$(COVER_PROFILE) $(PACKAGES)
	@echo "==> acceptance smoke"
	@scripts/smoke.sh bin/$(BINARY)
	@echo "==> coverage gate"
	@scripts/diff-coverage.sh "$(COVER_PROFILE)" "$(MUTATE_BASE)"
	@echo "✓ pre-push green: commit stage + acceptance + coverage"

coverage: ## Coverage profile of the whole suite
	@$(GO) test -count=1 -covermode=atomic -coverprofile=$(COVER_PROFILE) $(PACKAGES) > /dev/null
	@echo "profile: $(COVER_PROFILE)"

coverage-check: coverage ## Gate: this change's DIFF at 100% (the total is printed, never enforced)
	@scripts/diff-coverage.sh "$(COVER_PROFILE)" "$(MUTATE_BASE)"

mutate:
	@scripts/mutate.sh --run

mutate-diff:
	@scripts/mutate.sh --diff

# Wire the versioned hooks. core.hooksPath lives in .git/config, which git does not clone,
# so this has to run once per clone. Idempotent.
hooks:
	git config core.hooksPath .githooks
	chmod +x .githooks/* 2>/dev/null || true
	@echo "✓ core.hooksPath=.githooks (pre-commit: gofmt + vet, pre-push: opt-in make pre-push)"

# Initialize a fresh clone: hook wiring, tool check, next steps. Logic lives in scripts/.
init:
	@scripts/init.sh

# Block until the CI verdict of the current branch's review (or a given PR/MR) is known:
# 0 green, 1 red, 2 could not watch. Meant to run as a background job.
watch-ci:
	@scripts/watch-ci.sh $(ARGS)

# Remove the repo-local artifact; the installed binary is `uninstall`'s job.
clean:
	rm -rf bin/

help:
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-16s %s\n", $$1, $$2}'
