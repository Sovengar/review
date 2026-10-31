#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
TMP=$(mktemp -d)
trap 'find "$TMP" -mindepth 1 -delete; rmdir "$TMP"' EXIT

export PATH="/home/buble/.local/share/mise/installs/go/1.27.3/bin:$PATH"
export GOPROXY=off

(cd "$ROOT" && go build -o "$TMP/review" .)

REPO="$TMP/repo"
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

"$TMP/review" snapshot --session smoke >/dev/null
printf 'two\n' >> a.txt
"$TMP/review" snapshot --session smoke >/dev/null

VIEW=$("$TMP/review" scope turn --session smoke)
TO=$(printf '%s' "$VIEW" | python3 -c 'import json,sys; print(json.load(sys.stdin)["refs"]["to"])')

"$TMP/review" comment add --session smoke --path a.txt --ref "$TO" \
  --start 2 --body 'smoke review note' >/dev/null

"$TMP/review" bundle build --session smoke | python3 -c '
import json,sys
b=json.load(sys.stdin)
assert b["type"]=="bundle", b
assert "smoke review note" in b["markdown"], b["markdown"]
print("bundle:", b["bundleId"])
'

"$TMP/review" clean >/dev/null
if [ -n "$(git for-each-ref --format='%(refname)' refs/review/)" ]; then
  echo "review refs remain after clean" >&2
  exit 1
fi
test "$BEFORE_HEAD" = "$(git rev-parse HEAD)"
test "$BEFORE_REFS" = "$(git for-each-ref --format='%(refname)' refs/heads refs/tags)"
echo "smoke ok"
