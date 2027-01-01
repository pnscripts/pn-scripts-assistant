#!/bin/bash
# race-split.sh <part>|names : the race-detector tests, cut in parts that CI
# runs beside each other, each on a machine of its own.
#
#   rest            every package but the brain's and the server's
#   brain-1         the brain package (clients/internal/brain/brain): the
#                   tests whose name begins as $FIRST says
#   brain-2         those whose name begins as $SECOND says
#   brain-3         those whose name begins as $THIRD says
#   brain-4         the rest of that package
#   brain-slowest   the slowest tests of it (scripts/race-heavy-tests.txt)
#   server          the server package (clients/internal/brain/server)
#   server-slowest  the slowest tests of it (scripts/race-heavy-server-tests.txt)
#
# All parts together are `make race`: every test is run, once. That is so by
# how they are cut. A test in no list and with any name is in brain-4, server
# or rest, and brain-1 to brain-3 run exactly what brain-4 leaves out. It is
# checked too, before any part runs (and alone with "names"): the tests found
# in the two packages are laid beside what each part would run, and ci.yml has
# to run every part once.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)

PARTS="rest brain-1 brain-2 brain-3 brain-4 brain-slowest server server-slowest"

BRAIN=internal/brain/brain
SERVER=internal/brain/server

# How the names of brain-1, brain-2 and brain-3 begin. Each of the parts is
# about a fifth of the time of the package, with its slowest tests in a part of
# their own (01.01.2027, scripts/race-heavy-tests.txt).
FIRST='^(TestA[A-P])'
SECOND='^(TestA[Q-Za-z])'
THIRD='^(Test[B-SU]|TestT[a-gi-z]|TestW[a-gi-z])'

bad=0

fault() { echo "race-split: $*" >&2; bad=1; }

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

	while IFS= read -r n; do fault "$n is in scripts/$1 more than once"; done < <(printf '%s\n' "${found[@]}" | sort | uniq -d)

	for n in "${found[@]}"; do
		case "$n" in *[!A-Za-z0-9_]*) fault "not a test name: $n"; continue ;; esac
		everywhere=$(grep -rl --include='*_test.go' "^func $n(" "$ROOT/clients" | wc -l)
		here=$(grep -l "^func $n(" "$pkg"/*_test.go | wc -l)
		if [ "$everywhere" != 1 ] || [ "$here" != 1 ]; then
			fault "$n must be defined once, in clients/$2 (found $everywhere in the module, $here there)"
		fi
	done
}

read_list race-heavy-tests.txt $BRAIN
brain=("${found[@]}")
read_list race-heavy-server-tests.txt $SERVER
server=("${found[@]}")

# One expression for exactly these names.
only() { local IFS='|'; echo "^($*)\$"; }

slow_brain=$(only "${brain[@]}")
slow_server=$(only "${server[@]}")

# cut_of <part>: the package it runs, what -run asks for and what -skip leaves
# out, "" for neither.
cut_of() {
	run='' skip=''

	case "$1" in
	rest) pkg='' ;;
	brain-1) pkg=$BRAIN run=$FIRST skip=$slow_brain ;;
	brain-2) pkg=$BRAIN run=$SECOND skip=$slow_brain ;;
	brain-3) pkg=$BRAIN run=$THIRD skip=$slow_brain ;;
	brain-4) pkg=$BRAIN skip="$FIRST|$SECOND|$THIRD|$slow_brain" ;;
	brain-slowest) pkg=$BRAIN run=$slow_brain ;;
	server) pkg=$SERVER skip=$slow_server ;;
	server-slowest) pkg=$SERVER run=$slow_server ;;
	*) return 1 ;;
	esac
}

# Every test of the two packages is in one part.
for of in $BRAIN $SERVER; do
	all=$(grep -hoE '^func (Test|Example|Fuzz)[A-Za-z0-9_]*' "$ROOT/clients/$of"/*_test.go | sed 's/^func //' | grep -vx TestMain | sort)

	in_parts=$(for part in $PARTS; do
		cut_of "$part"
		[ "$pkg" = "$of" ] || continue

		names=$all
		[ -z "$run" ] || names=$(grep -E "$run" <<< "$names" || true)
		[ -z "$skip" ] || names=$(grep -vE "$skip" <<< "$names" || true)
		[ -n "$names" ] || { echo "none-in-$part"; continue; }

		echo "$names"
	done | sort)

	[ "$all" = "$in_parts" ] || fault "the parts do not run every test of clients/$of once:
$(diff <(echo "$all") <(echo "$in_parts") | grep '^[<>]' | head -20)"
done

# And every part is run by CI.
listed=$(sed -n 's/^ *part: \[\(.*\)\]$/\1/p' "$ROOT/.github/workflows/ci.yml" | tr -d ' ' | tr ',' ' ')
[ "$listed" = "$PARTS" ] || fault "ci.yml runs the parts \"$listed\" and there are \"$PARTS\""

[ "$bad" = 0 ] || exit 1

if [ "${1:-}" = names ]; then
	echo "race-split: every test is in one part; ${#brain[@]} slow tests of the brain and ${#server[@]} of the server, all found"
	exit 0
fi

cut_of "${1:-}" || { echo "usage: race-split.sh ${PARTS// /|}|names" >&2; exit 2; }

cd "$ROOT/clients"

if [ -z "$pkg" ]; then
	# Listed first and not in the command below, so that a failure is seen.
	packages=$(go list ./...)
	others=$(grep -vE "/($BRAIN|$SERVER)\$" <<< "$packages")

	[ $(($(wc -l <<< "$others") + 2)) = "$(wc -l <<< "$packages")" ] || { echo "race-split: clients/$BRAIN and clients/$SERVER are not both there" >&2; exit 1; }

	# shellcheck disable=SC2086 # one word for each package
	exec go test -race -timeout 20m -p 2 $others
fi

args=()
[ -z "$run" ] || args+=(-run "$run")
[ -z "$skip" ] || args+=(-skip "$skip")

exec go test -race -timeout 20m "${args[@]}" "./$pkg"
