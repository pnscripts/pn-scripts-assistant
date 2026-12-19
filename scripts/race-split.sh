#!/bin/bash
# race-split.sh light|heavy|heavy-server|names : the race-detector tests in
# three parts. heavy: the slowest tests of clients/internal/brain/brain
# (scripts/race-heavy-tests.txt); heavy-server: the slowest of
# clients/internal/brain/server (scripts/race-heavy-server-tests.txt);
# light: every test in the module but those; names: only check the lists.
# The three parts together are `make race`: every test is run once.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)

bad=0

# read_list <list file> <package folder under clients>: the names in the
# list, each checked to be a test defined once in the module, in that package.
read_list() {
	local list="$ROOT/scripts/$1" pkg="$ROOT/clients/$2" line n everywhere here
	found=()

	while IFS= read -r line; do
		case "$line" in '' | '#'*) continue ;; esac
		found+=("$line")
	done < "$list"

	[ "${#found[@]}" -gt 0 ] || { echo "race-split: no test names in $list" >&2; exit 1; }

	for n in "${found[@]}"; do
		case "$n" in *[!A-Za-z0-9_]*) echo "race-split: not a test name: $n" >&2; bad=1; continue ;; esac
		everywhere=$(grep -rl --include='*_test.go' "^func $n(" "$ROOT/clients" | wc -l)
		here=$(grep -l "^func $n(" "$pkg"/*_test.go | wc -l)
		if [ "$everywhere" != 1 ] || [ "$here" != 1 ]; then
			echo "race-split: $n must be defined once, in clients/$2 (found $everywhere in the module, $here there)" >&2
			bad=1
		fi
	done
}

read_list race-heavy-tests.txt internal/brain/brain
brain=("${found[@]}")
read_list race-heavy-server-tests.txt internal/brain/server
server=("${found[@]}")

[ "$bad" = 0 ] || exit 1

# One expression for exactly these names.
only() { local IFS='|'; echo "^($*)\$"; }

cd "$ROOT/clients"

case "${1:-}" in
	light) exec go test -race -timeout 20m ./... -p 2 -skip "$(only "${brain[@]}" "${server[@]}")" ;;
	heavy) exec go test -race -timeout 20m -run "$(only "${brain[@]}")" ./internal/brain/brain ;;
	heavy-server) exec go test -race -timeout 20m -run "$(only "${server[@]}")" ./internal/brain/server ;;
	names) echo "race-split: ${#brain[@]} heavy tests of the brain and ${#server[@]} of the server, all found" ;;
	*) echo "usage: race-split.sh light|heavy|heavy-server|names" >&2; exit 2 ;;
esac
