BINARY  := review
PREFIX  ?= $(HOME)/.local
BINDIR  := $(PREFIX)/bin
PKG     := .
PACKAGES := ./...
# /usr/bin/go and the mise GOROOT disagree; always compile with mise.
GO      := mise exec go -- go

.PHONY: all test lint check build install uninstall clean smoke

all: test build

test:
	$(GO) vet $(PACKAGES)
	$(GO) test -race -count=1 $(PACKAGES)

lint:
	$(GO) vet $(PACKAGES)

# One-shot local gate: build + vet + test + smoke. Never installs.
check: build lint test smoke
	$(GO) build $(PACKAGES)

# Compile into the repo-local artifact bin/$(BINARY) (gitignored). Never installs.
build:
	$(GO) build -o bin/$(BINARY) $(PKG)
	@echo "✓ built bin/$(BINARY)"

# Copy the already-built artifact to its final location. Honors PREFIX and
# staged installs via DESTDIR.
install: build
	install -d $(DESTDIR)$(BINDIR)
	install -m 0755 bin/$(BINARY) $(DESTDIR)$(BINDIR)/$(BINARY)
	@echo "✓ installed to $(DESTDIR)$(BINDIR)/$(BINARY)"

uninstall:
	rm -f $(DESTDIR)$(BINDIR)/$(BINARY)

smoke:
	bash scripts/smoke.sh

clean:
	rm -rf bin/
