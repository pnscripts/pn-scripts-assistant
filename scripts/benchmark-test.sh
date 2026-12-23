#!/usr/bin/env bash
#
# The benchmark's comparison says won, lost, known and not compared, and
# stops a release only for a loss nobody has written down.
#
# A gate that passes when it should fail is worse than none, and this one
# compares numbers that change with every release on both sides. Tried here
# with numbers made up for the purpose, so nothing is measured and nothing
# is started: scripts/benchmark.sh --compare.
#
# Run by `make check`. Needs python3.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/pnsa-benchmark-test.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

fail() { printf '✗ %s\n' "$1" >&2; exit 1; }

cat > "$WORK/ours.json" << 'JSON'
{
  "download": {"deb_bytes": 12000000, "windows_setup_bytes": 13000000},
  "engine": {"linux_bytes": 1500000000, "windows_bytes": 1600000000},
  "server": {"memory_mib": 84.0},
  "window": {"state": "not measured"}
}
JSON

published() { # $1 = the Linux row's best value, $2 = extra field of the engine row or nothing
    cat << JSON
{
  "read": "2026-12-23",
  "rows": [
    {"measure": "download_linux_bytes", "title": "Linux download", "unit": "bytes",
     "published": [{"who": "Other A", "value": $1}, {"who": "Other B", "value": null}]},
    {"measure": "download_windows_bytes", "title": "Windows download", "unit": "bytes",
     "published": [{"who": "Other A", "value": 300000000}]},
    {"measure": "download_with_engine_linux_bytes", "title": "Linux with the engine", "unit": "bytes"$2,
     "published": [{"who": "Other A", "value": 700000000}]},
    {"measure": "server_memory_mib", "title": "Server memory", "unit": "MiB",
     "published": [{"who": "Other C", "value": 300}]},
    {"measure": "server_memory_mib", "title": "Memory measured another way", "unit": "MiB",
     "side_by_side": "theirs is a container", "published": [{"who": "Other D", "value": 50}]},
    {"measure": "window_resting_percent", "title": "Window resting", "unit": "%",
     "published": [{"who": "Other A", "value": null}]}
  ]
}
JSON
}

# The day is fixed, so the test does not begin to fail when the made-up
# file grows old.
export BENCHMARK_TODAY=2026-12-24
run() { bash "$ROOT/scripts/benchmark.sh" --compare "${2:-$WORK/ours.json}" --check "$1" ${3:+"$3"}; }
row() { grep -F "| $1 |" "$WORK/out.txt" || true; }

# Everything won or known: the gate passes, and each row says what it is.
published 100000000 ', "known_loss": "the engine carries every graphics library"' > "$WORK/known.json"
run "$WORK/known.json" > "$WORK/out.txt" || fail "a comparison with nothing lost but a known loss failed: $(cat "$WORK/out.txt")"

case "$(row 'Linux download')" in *'| 12.0 MB | 100.0 MB | Other A | WON |') ;; *) fail "a smaller download is not said to be won: $(row 'Linux download')" ;; esac
case "$(row 'Windows download')" in *'| 13.0 MB | 300.0 MB | Other A | WON |') ;; *) fail "a smaller Windows download is not said to be won: $(row 'Windows download')" ;; esac
case "$(row 'Linux with the engine')" in *'| 1512.0 MB | 700.0 MB | Other A | LOST (known: the engine carries every graphics library) |') ;; *) fail "a known loss is not said so: $(row 'Linux with the engine')" ;; esac
case "$(row 'Server memory')" in *'| 84.0 MiB | 300 MiB | Other C | WON |') ;; *) fail "less memory is not said to be won: $(row 'Server memory')" ;; esac
case "$(row 'Memory measured another way')" in *'| 84.0 MiB | 50 MiB | Other D | SIDE BY SIDE (theirs is a container) |') ;; *) fail "a number measured another way was won or lost: $(row 'Memory measured another way')" ;; esac
case "$(row 'Window resting')" in *'| published by nobody | | NOT COMPARED |') ;; *) fail "a number nobody publishes was compared: $(row 'Window resting')" ;; esac

# The same loss with nobody having written it down stops the release.
published 100000000 '' > "$WORK/unknown.json"
if run "$WORK/unknown.json" > "$WORK/out.txt"; then
    fail "a loss nobody wrote down passed the gate: $(cat "$WORK/out.txt")"
fi
grep -q 'FAIL: 1 row(s) lost' "$WORK/out.txt" || fail "the failure does not say how many rows were lost: $(cat "$WORK/out.txt")"

# A competitor that became smaller than this build is a new loss, and equal
# is not a win.
published 11000000 ', "known_loss": "x"' > "$WORK/smaller.json"
if run "$WORK/smaller.json" > "$WORK/out.txt"; then
    fail "a competitor with a smaller download passed the gate: $(cat "$WORK/out.txt")"
fi

published 12000000 ', "known_loss": "x"' > "$WORK/equal.json"
if run "$WORK/equal.json" > "$WORK/out.txt"; then
    fail "an equal number was taken for a win: $(cat "$WORK/out.txt")"
fi

# A known loss that is won says so, so the note is taken out of the file.
sed 's/"value": 700000000/"value": 9000000000/' "$WORK/known.json" > "$WORK/stale.json"
run "$WORK/stale.json" > "$WORK/out.txt" || fail "a won row named as a known loss failed the gate"
case "$(row 'Linux with the engine')" in *'WON (it is named a known loss: take that out of the file)'*) ;; *) fail "a known loss that is won does not say so: $(row 'Linux with the engine')" ;; esac

# A row somebody publishes that the run did not measure stops the release:
# a run that measured nothing must not pass.
sed 's/"windows_setup_bytes": 13000000/"windows_setup_bytes": null/' "$WORK/ours.json" > "$WORK/no-windows.json"
if run "$WORK/known.json" "$WORK/no-windows.json" > "$WORK/out.txt"; then
    fail "a run without the Windows file passed the gate: $(cat "$WORK/out.txt")"
fi
case "$(row 'Windows download')" in *'| not measured |'*'| NOT MEASURED |') ;; *) fail "an unmeasured row is not said so: $(row 'Windows download')" ;; esac
grep -q 'FAIL: 1 row(s) somebody publishes were not measured' "$WORK/out.txt" || fail "the failure does not count the unmeasured rows: $(cat "$WORK/out.txt")"

echo '{}' > "$WORK/nothing.json"
if run "$WORK/known.json" "$WORK/nothing.json" > "$WORK/out.txt"; then
    fail "a run that measured nothing passed the gate: $(cat "$WORK/out.txt")"
fi

# Left out on purpose is said, and only the Windows rows are.
run "$WORK/known.json" "$WORK/no-windows.json" --without-windows > "$WORK/out.txt" ||
    fail "Windows left out on purpose failed the gate: $(cat "$WORK/out.txt")"
case "$(row 'Windows download')" in *'| LEFT OUT (asked) |') ;; *) fail "a row left out on purpose is not said so: $(row 'Windows download')" ;; esac
if run "$WORK/known.json" "$WORK/nothing.json" --without-windows > "$WORK/out.txt"; then
    fail "leaving Windows out excused the Linux rows too: $(cat "$WORK/out.txt")"
fi

# A known loss has a ceiling: past it, it is a new loss.
published 100000000 ', "known_loss": "the engine", "known_up_to": 1600000000' > "$WORK/ceiling.json"
run "$WORK/ceiling.json" > "$WORK/out.txt" || fail "a known loss under its ceiling failed the gate: $(cat "$WORK/out.txt")"
published 100000000 ', "known_loss": "the engine", "known_up_to": 1500000000' > "$WORK/past.json"
if run "$WORK/past.json" > "$WORK/out.txt"; then
    fail "a known loss grown past its ceiling passed the gate: $(cat "$WORK/out.txt")"
fi
case "$(row 'Linux with the engine')" in *'LOST (past the 1500.0 MB the known loss allows)'*) ;; *) fail "a loss past its ceiling is not said so: $(row 'Linux with the engine')" ;; esac

# Numbers read long ago are not compared with as if they were today's.
BENCHMARK_TODAY=2027-02-06 run "$WORK/known.json" > "$WORK/out.txt" || fail "numbers read 45 days ago failed the gate"
if BENCHMARK_TODAY=2027-02-07 run "$WORK/known.json" > "$WORK/out.txt"; then
    fail "numbers read 46 days ago passed the gate: $(cat "$WORK/out.txt")"
fi
grep -q 'were read 46 days ago' "$WORK/out.txt" || fail "the failure does not say how old the numbers are: $(cat "$WORK/out.txt")"
if BENCHMARK_TODAY=2026-12-22 run "$WORK/known.json" > "$WORK/out.txt"; then
    fail "numbers read on a day that has not come passed the gate: $(cat "$WORK/out.txt")"
fi

# The file shipped in the tree is one the comparison can read, every row
# names where each number was read, and no number is there without a source.
python3 - "$ROOT/docs/benchmark/published.json" << 'PY' || fail "docs/benchmark/published.json is not well formed"
import json, re, sys
d = json.load(open(sys.argv[1]))
assert re.fullmatch(r'\d{4}-\d{2}-\d{2}', d['read']), 'no day the numbers were read on'
known = {'download_linux_bytes', 'download_windows_bytes', 'download_with_engine_linux_bytes',
         'download_with_engine_windows_bytes', 'server_memory_mib', 'window_resting_percent'}
assert len(d['rows']) >= 5, 'rows are missing'
for row in d['rows']:
    assert ('known_up_to' in row) == ('known_loss' in row), f"{row['measure']}: a known loss and its ceiling go together"
    assert row['measure'] in known, f"{row['measure']} is not a measure the benchmark takes"
    assert row['title'] and row['unit'] and row['published'], row['measure']
    for c in row['published']:
        assert c['who'] and c['source'].startswith('https://'), f"{row['measure']}: {c}"
        assert c['value'] is None or (isinstance(c['value'], (int, float)) and c['value'] > 0), f"{row['measure']}: {c}"
        assert c['value'] is not None or c['what'] == 'not published', f"{row['measure']}: {c}"
PY
BENCHMARK_TODAY="$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["read"])' "$ROOT/docs/benchmark/published.json")" \
    bash "$ROOT/scripts/benchmark.sh" --compare "$WORK/ours.json" --check "$ROOT/docs/benchmark/published.json" > "$WORK/out.txt" ||
    fail "the shipped numbers cannot be compared: $(cat "$WORK/out.txt")"

# The help is the whole header, to its last line, however long it grows.
bash "$ROOT/scripts/benchmark.sh" --help > "$WORK/help.txt"
tail -1 "$WORK/help.txt" | grep -q 'xdotool for M6\.$' || fail "the help does not end with the header's last line: $(tail -1 "$WORK/help.txt")"
head -2 "$WORK/help.txt" | grep -q 'benchmark.sh: what the assistant costs' || fail "the help does not begin with the header"

echo "benchmark comparison: ok"
