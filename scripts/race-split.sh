#!/bin/bash
# race-split.sh light|heavy|names : the race-detector tests in two halves
# (see scripts/race-heavy-tests.txt). light: every test in the module but
# the heavy ones; heavy: only those, in clients/internal/brain/brain;
# names: only check the list. Both halves together are `make race`.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
LIST="$ROOT/scripts/race-heavy-tests.txt"
PKG="$ROOT/clients/internal/brain/brain"

names=()
while IFS= read -r line; do
	case "$line" in '' | '#'*) continue ;; esac
	names+=("$line")
done < "$LIST"

[ "${#names[@]}" -gt 0 ] || { echo "race-split: no test names in $LIST" >&2; exit 1; }

bad=0
for n in "${names[@]}"; do
	case "$n" in *[!A-Za-z0-9_]*) echo "race-split: not a test name: $n" >&2; bad=1; continue ;; esac
	everywhere=$(grep -rl --include='*_test.go' "^func $n(" "$ROOT/clients" | wc -l)
	here=$(grep -l "^func $n(" "$PKG"/*_test.go | wc -l)
	if [ "$everywhere" != 1 ] || [ "$here" != 1 ]; then
		echo "race-split: $n must be defined once, in clients/internal/brain/brain (found $everywhere in the module, $here there)" >&2
		bad=1
	fi
done
[ "$bad" = 0 ] || exit 1

re="^($(IFS='|'; echo "${names[*]}"))\$"

cd "$ROOT/clients"

case "${1:-}" in
	light) exec go test -race -timeout 20m ./... -p 2 -skip "$re" ;;
	heavy) exec go test -race -timeout 20m -run "$re" ./internal/brain/brain ;;
	names) echo "race-split: ${#names[@]} heavy tests, all found" ;;
	*) echo "usage: race-split.sh light|heavy|names" >&2; exit 2 ;;
esac
