#!/usr/bin/env bash
# Acceptance smoke test for the built artifact.
#
# This is the acceptance stage of the pipeline: it runs the REAL binary (not the
# sources) against a throwaway git repository and asserts the CLI contract twice --
# once as a happy path, once as a negative path. Seconds, not minutes, on purpose:
# a CLI has no browser journeys to walk.
#
# What it proves that the unit suite cannot: a second process reads the refs and the
# comments the first one wrote, the bundle carries the comment the user typed, and
# `review clean` leaves every user ref and HEAD exactly where it found them.
#
# Usage: scripts/smoke.sh [path-to-binary]   (default: bin/review)
set -euo pipefail

BIN="${1:-bin/review}"
case "$BIN" in
  /*) ;;
  *) BIN="$PWD/$BIN" ;;
esac
[ -x "$BIN" ] || { echo "smoke: not an executable: $BIN" >&2; exit 1; }

command -v python3 >/dev/null || { echo "smoke: python3 is required" >&2; exit 1; }

ROOT="$(mktemp -d)"
trap 'rm -rf "$ROOT"' EXIT

REPO="$ROOT/repo"
mkdir -p "$REPO"
cd "$REPO"
git init -q -b main
git config user.name smoke
git config user.email smoke@example.com
printf '.review/\n' > .gitignore
printf 'one\n' > a.txt
git add .gitignore a.txt
git commit -q -m initial

BEFORE_HEAD=$(git rev-parse HEAD)
BEFORE_REFS=$(git for-each-ref --format='%(refname)' refs/heads refs/tags)

# --- happy path -------------------------------------------------------------
"$BIN" version >/dev/null || { echo "smoke: version exited non-zero" >&2; exit 1; }
"$BIN" snapshot --session smoke >/dev/null || { echo "smoke: snapshot exited non-zero" >&2; exit 1; }
printf 'two\n' >> a.txt
"$BIN" snapshot --session smoke >/dev/null || { echo "smoke: second snapshot exited non-zero" >&2; exit 1; }

# A separate invocation must resolve the refs the previous ones created: this is the
# persistence check, not a check that state was kept in memory.
VIEW=$("$BIN" scope turn --session smoke)
TO=$(printf '%s' "$VIEW" | python3 -c 'import json,sys; print(json.load(sys.stdin)["refs"]["to"])')
[ -n "$TO" ] || { echo "smoke: scope returned no 'to' ref" >&2; exit 1; }

"$BIN" comment add --session smoke --path a.txt --ref "$TO" \
  --start 2 --body 'smoke review note' >/dev/null || { echo "smoke: comment add exited non-zero" >&2; exit 1; }

"$BIN" diff --scope turn --session smoke >/dev/null || { echo "smoke: diff exited non-zero" >&2; exit 1; }

"$BIN" bundle build --session smoke | python3 -c '
import json,sys
b=json.load(sys.stdin)
assert b["type"]=="bundle", b
assert "smoke review note" in b["markdown"], b["markdown"]
print("bundle:", b["bundleId"])
' || { echo "smoke: bundle build failed" >&2; exit 1; }

# --- negative path ----------------------------------------------------------
# An error must be a non-zero exit with a usage or error record, never a silent success.
if "$BIN" file a.txt --at 0000000000000000000000000000000000000000 >/dev/null 2>&1; then
  echo "smoke: file with an unknown ref succeeded" >&2
  exit 1
fi
if "$BIN" scope commit >/dev/null 2>&1; then
  echo "smoke: scope commit without --rev succeeded" >&2
  exit 1
fi
if "$BIN" comment add --session smoke --path a.txt --ref "$TO" --start 2 >/dev/null 2>&1; then
  echo "smoke: comment add without --body succeeded" >&2
  exit 1
fi

# --- the contract that matters most ----------------------------------------
# `clean` removes every refs/review/* ref and touches nothing else: no user ref moves,
# HEAD does not move.
"$BIN" clean >/dev/null || { echo "smoke: clean exited non-zero" >&2; exit 1; }
if [ -n "$(git for-each-ref --format='%(refname)' refs/review/)" ]; then
  echo "smoke: review refs remain after clean" >&2
  exit 1
fi
test "$BEFORE_HEAD" = "$(git rev-parse HEAD)" || { echo "smoke: HEAD moved" >&2; exit 1; }
test "$BEFORE_REFS" = "$(git for-each-ref --format='%(refname)' refs/heads refs/tags)" \
  || { echo "smoke: a user ref moved" >&2; exit 1; }

echo "smoke: PASS ($BIN)"
