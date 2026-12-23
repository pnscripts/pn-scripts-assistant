#!/usr/bin/env bash
#
# benchmark.sh: what the assistant costs, measured the same way every time.
#
#   scripts/benchmark.sh [--deb FILE] [--program FILE] [--windows-setup FILE]
#                        [--runs N] [--port N] [--out FILE] [--no-window]
#                        [--check FILE] [--compare FILE] [--without-windows]
#
# One run measures this build and writes the numbers as JSON (--out, default
# build/benchmark.json) and as a table on standard output:
#
#   M1  what is downloaded and what it takes on disk: the .deb in bytes, its
#       Installed-Size, the unpacked files in bytes, the Windows setup file
#       when one is given, and the size of the pinned Ollama archive that
#       setup downloads, as written in this tree. The models are not counted
#       (the README says what they take).
#   M2  the server by itself, no window, resting: memory (proportional set
#       size) and percent of one core over 30 seconds.
#   M3  start to ready: from the moment before the program is started to
#       its first answer on /health, in milliseconds, the median of --runs
#       starts (default 3).
#   M5  the files of the first page: the page, the scripts and styles it
#       names, what those import (scripts they import, fonts and pictures
#       the styles name), how many and how many bytes. What the page asks
#       the program afterwards (/api/) is not a file and is not counted. A
#       file that is named and cannot be fetched fails the run.
#   M6  the window: scripts/load-check.sh with its budgets (awake, calm,
#       resting, hidden, memory). Left out with --no-window, or when Xvfb or
#       xdotool is missing; the table then says "not measured".
#   M8  the interface in Bulgarian: how many of the interface's sentences
#       have Bulgarian words of their own.
#
# Not measured here, and said so in docs/benchmark.md: the first word of an
# answer and words a second (M4) and how many answers are right (M7). They
# are the model's and the machine's, and ADR 0012 measures them.
#
# --check FILE compares the numbers with what other local assistants publish
# about themselves (docs/benchmark/published.json: a number, where it was
# read and when). A row somebody publishes and this build does not beat
# fails the run, unless the file itself names it as a loss already known,
# with the reason: a known loss is printed as lost and does not stop a
# release, a new one does. A known loss may carry a ceiling ("known_up_to"):
# past it the loss is a new one. Rows nobody publishes are printed and never
# compared: a number nobody states cannot be won or lost. A row somebody
# publishes that this run did not measure fails the run too, so a run that
# measured nothing cannot pass. A row marked "side_by_side" in the file is
# printed beside the published number and neither won nor lost: the two
# were not measured the same way. --without-windows says the Windows rows are
# left out on purpose (a Linux machine does not build the setup file). A
# file of published numbers read more than 45 days ago fails: read the
# sources again and change its day.
#
# --compare FILE measures nothing: it compares numbers written by an
# earlier run (its --out file) with --check. scripts/benchmark-test.sh
# tries the comparison this way.
#
# Touches nothing outside its scratch folder: own HOME, XDG and temporary
# folders, a key file instead of the keyring, no sound, no microphone, no
# model, no D-Bus. The program is started in a process group of its own and
# the whole group is stopped. The port, and for the window the one after
# it, must be free. Needs python3 and curl; dpkg-deb for M1; setsid; Xvfb and
# xdotool for M6.
set -euo pipefail

HERE="$(cd "$(dirname "$0")/.." && pwd)"
DEB=""
PROGRAM=""
WINDOWS_SETUP=""
RUNS=3
PORT="${BENCHMARK_PORT:-18873}"
OUT="$HERE/build/benchmark.json"
WINDOW=1
CHECK=""
COMPARE=""
WITHOUT=""
REST_SECONDS="${BENCHMARK_REST_SECONDS:-30}"
SETTLE_SECONDS="${BENCHMARK_SETTLE_SECONDS:-20}"

while [ $# -gt 0 ]; do
    case "$1" in
        --deb) DEB="$2"; shift 2 ;;
        --program) PROGRAM="$2"; shift 2 ;;
        --windows-setup) WINDOWS_SETUP="$2"; shift 2 ;;
        --runs) RUNS="$2"; shift 2 ;;
        --port) PORT="$2"; shift 2 ;;
        --out) OUT="$2"; shift 2 ;;
        --no-window) WINDOW=0; shift ;;
        --check) CHECK="$2"; shift 2 ;;
        --compare) COMPARE="$2"; shift 2 ;;
        --without-windows) WITHOUT="windows"; shift ;;
        -h | --help) awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 0 ;;
        *) echo "unknown argument: $1" >&2; exit 2 ;;
    esac
done

case "$RUNS" in '' | *[!0-9]* | 0) echo "--runs takes a number above zero" >&2; exit 2 ;; esac
case "$PORT" in '' | *[!0-9]*) echo "--port takes a number" >&2; exit 2 ;; esac

# The comparison with what others publish. Prints one row for each measure
# of the file and fails when a row is lost that the file does not name as a
# known loss.
compare() {
    python3 - "$1" "$2" "$WITHOUT" "${BENCHMARK_TODAY:-}" << 'PY'
import datetime, json, sys
result, published = json.load(open(sys.argv[1])), json.load(open(sys.argv[2]))
without, today = sys.argv[3], sys.argv[4]
today = datetime.date.fromisoformat(today) if today else datetime.date.today()
age = (today - datetime.date.fromisoformat(published['read'])).days
d, engine = result.get('download', {}), result.get('engine', {})
both = lambda a, b: None if a is None or b is None else a + b
ours = {
    'download_linux_bytes': d.get('deb_bytes'),
    'download_windows_bytes': d.get('windows_setup_bytes'),
    'download_with_engine_linux_bytes': both(d.get('deb_bytes'), engine.get('linux_bytes')),
    'download_with_engine_windows_bytes': both(d.get('windows_setup_bytes'), engine.get('windows_bytes')),
    'server_memory_mib': result.get('server', {}).get('memory_mib'),
    'window_resting_percent': result.get('window', {}).get('resting_percent'),
}
def shown(value, unit):
    if unit == 'bytes':
        return f'{value / 1_000_000:.1f} MB'
    return f'{value} {unit}'
print(f"\nAgainst what the others publish (read {published.get('read', 'on no stated day')}):\n")
print('| Row | This build | Best published | Whose | Result |'); print('|---|---|---|---|---|')
lost = unmeasured = 0
for row in published['rows']:
    mine = ours.get(row['measure'])
    stated = [(c['value'], c['who']) for c in row.get('published', []) if c.get('value') is not None]
    if stated and row.get('side_by_side'):
        # Published, and not measured the way this build is: shown, never won or lost.
        best, who = min(stated)
        print(f"| {row['title']} | {'not measured' if mine is None else shown(mine, row['unit'])} | {shown(best, row['unit'])} | {who} | SIDE BY SIDE ({row['side_by_side']}) |"); continue
    if not stated:
        print(f"| {row['title']} | {'not measured' if mine is None else shown(mine, row['unit'])} | published by nobody | | NOT COMPARED |"); continue
    best, who = min(stated)
    if mine is None:
        if without and without in row['measure']:
            verdict = 'LEFT OUT (asked)'
        else:
            verdict = 'NOT MEASURED'; unmeasured += 1
        print(f"| {row['title']} | not measured | {shown(best, row['unit'])} | {who} | {verdict} |"); continue
    known, ceiling = row.get('known_loss'), row.get('known_up_to')
    if mine < best:
        verdict = 'WON' + (' (it is named a known loss: take that out of the file)' if known else '')
    elif known and ceiling is not None and mine > ceiling:
        verdict = f"LOST (past the {shown(ceiling, row['unit'])} the known loss allows)"; lost += 1
    elif known:
        verdict = 'LOST (known: ' + known + ')'
    else:
        verdict = 'LOST'; lost += 1
    print(f"| {row['title']} | {shown(mine, row['unit'])} | {shown(best, row['unit'])} | {who} | {verdict} |")
if lost:
    print(f'\nFAIL: {lost} row(s) lost that the file does not name as known')
if unmeasured:
    print(f'\nFAIL: {unmeasured} row(s) somebody publishes were not measured by this run')
if age > 45:
    print(f"\nFAIL: the published numbers were read {age} days ago: read the sources again and change the day in the file")
if age < 0:
    print(f"\nFAIL: the file says its numbers were read on {published['read']}, a day that has not come")
sys.exit(1 if lost or unmeasured or age > 45 or age < 0 else 0)
PY
}

if [ -n "$COMPARE" ]; then
    [ -n "$CHECK" ] || { echo "--compare needs --check FILE" >&2; exit 2; }
    [ -f "$COMPARE" ] || { echo "no numbers at $COMPARE" >&2; exit 2; }
    [ -f "$CHECK" ] || { echo "no published numbers at $CHECK" >&2; exit 2; }
    compare "$COMPARE" "$CHECK"
    exit $?
fi

[ -z "$CHECK" ] || [ -f "$CHECK" ] || { echo "no published numbers at $CHECK" >&2; exit 2; }

WORK="$(mktemp -d "${TMPDIR:-/tmp}/pnsa-benchmark.XXXXXX")"
APP_PID=""

# shellcheck disable=SC2317 # called by the EXIT trap
stop_app() {
    [ -n "$APP_PID" ] || return 0
    # The program leads a group of its own (setsid), so whatever it started
    # goes with it.
    kill -- "-$APP_PID" 2> /dev/null || kill "$APP_PID" 2> /dev/null || true
    for _ in $(seq 1 40); do
        kill -0 "$APP_PID" 2> /dev/null || break
        sleep 0.25
    done
    kill -KILL -- "-$APP_PID" 2> /dev/null || kill -KILL "$APP_PID" 2> /dev/null || true
    wait "$APP_PID" 2> /dev/null || true
    APP_PID=""
}

# shellcheck disable=SC2317 # called by the EXIT trap
finish() {
    stop_app
    rm -rf "$WORK"
}
trap finish EXIT

note() { echo "→ $*" >&2; }

# M1: the package, unpacked into the scratch folder (nothing is installed).
DEB_BYTES="null"
INSTALLED_KB="null"
UNPACKED_BYTES="null"
if [ -n "$DEB" ]; then
    [ -f "$DEB" ] || { echo "no package at $DEB" >&2; exit 2; }
    command -v dpkg-deb > /dev/null || { echo "dpkg-deb is needed to read a .deb" >&2; exit 2; }
    DEB_BYTES="$(stat -c %s "$DEB")"
    INSTALLED_KB="$(dpkg-deb -f "$DEB" Installed-Size)"
    mkdir -p "$WORK/unpacked"
    dpkg-deb -x "$DEB" "$WORK/unpacked"
    UNPACKED_BYTES="$(du -sb "$WORK/unpacked" | cut -f1)"
    [ -n "$PROGRAM" ] || PROGRAM="$WORK/unpacked/usr/bin/pn-scripts-assistant"
    note "package: $DEB_BYTES bytes to download, $UNPACKED_BYTES bytes unpacked"
fi

WINDOWS_BYTES="null"
if [ -n "$WINDOWS_SETUP" ]; then
    [ -f "$WINDOWS_SETUP" ] || { echo "no Windows setup file at $WINDOWS_SETUP" >&2; exit 2; }
    WINDOWS_BYTES="$(stat -c %s "$WINDOWS_SETUP")"
fi

[ -n "$PROGRAM" ] || PROGRAM="$HERE/build/pn-scripts-assistant"
PROGRAM="$(command -v "$PROGRAM" || realpath "$PROGRAM")"
[ -x "$PROGRAM" ] || { echo "no program at $PROGRAM (give --deb or --program)" >&2; exit 2; }

# The engine is not the assistant's, but nothing answers without it, and
# setup downloads it: the pinned Ollama archive for an x64 computer, as
# written in this tree (clients/internal/preflight/pinned.go).
PINNED="$HERE/clients/internal/preflight/pinned.go"
ENGINE_LINUX="$(grep -A1 '"ollama-linux-amd64.tar.zst"' "$PINNED" | grep -oE '[0-9]{6,}\}' | grep -oE '[0-9]+' | head -1 || true)"
ENGINE_WINDOWS="$(grep -A1 '"ollama-windows-amd64.zip"' "$PINNED" | grep -oE '[0-9]{6,}\}' | grep -oE '[0-9]+' | head -1 || true)"
if [ -z "$ENGINE_LINUX" ] || [ -z "$ENGINE_WINDOWS" ]; then
    echo "cannot read the pinned Ollama sizes from $PINNED" >&2
    exit 1
fi

TERMS_VERSION="$(grep -oE '^const Version = [0-9]+' "$HERE/clients/internal/brain/terms/terms.go" | grep -oE '[0-9]+$')"
[ -n "$TERMS_VERSION" ] || { echo "cannot read the terms version from this tree" >&2; exit 1; }

# Nothing else may be answering on the port: a number measured against
# somebody else's server is not this build's.
if curl -s -m 2 -o /dev/null "http://127.0.0.1:$PORT/health"; then
    echo "something already answers on port $PORT; give another with --port" >&2
    exit 1
fi

# Both ports must be nobody's: a server already there would be measured as
# if it were this build.
PORTS=("$PORT")
[ "$WINDOW" = 1 ] && PORTS+=("$((PORT + 1))")
for port in "${PORTS[@]}"; do
    if ! python3 -c 'import socket, sys; s = socket.socket(); s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1); s.bind(("127.0.0.1", int(sys.argv[1])))' "$port" 2> /dev/null; then
        echo "port $port is taken: give another with --port" >&2
        exit 1
    fi
done

STARTS_DATA=0
# Data of its own for every start, the terms accepted as its owner does
# once: what is measured is the program in use, not the agreement before it.
fresh_data() {
    # A folder of its own each time: the program stopped a moment ago may
    # still be writing its last lines into the one before.
    if [ -e "$WORK/run-home" ]; then
        STARTS_DATA=$((STARTS_DATA + 1))
        mv "$WORK/run-home" "$WORK/run-home.$STARTS_DATA"
    fi
    mkdir -p "$WORK/run-home"/{home,config,DATA,run,tmp}
    chmod 700 "$WORK/run-home/run"
    echo '{"id":"benchmark","schema":1}' > "$WORK/run-home/DATA/.brain-root.json"
    printf '{"version": %s, "accepted_at": "2026-11-13T00:00:00Z", "language": "en"}\n' "$TERMS_VERSION" \
        > "$WORK/run-home/DATA/terms-accepted.json"
}

start_server() {
    local h="$WORK/run-home"
    env -i HOME="$h/home" XDG_CONFIG_HOME="$h/config" XDG_DATA_HOME="$h/home/.local/share" \
        XDG_CACHE_HOME="$h/home/.cache" XDG_STATE_HOME="$h/home/.local/state" XDG_RUNTIME_DIR="$h/run" \
        TMPDIR="$h/tmp" \
        PN_SCRIPTS_ASSISTANT_DATA_ROOT="$h/DATA" PN_SCRIPTS_ASSISTANT_KEYRING=file PN_SCRIPTS_ASSISTANT_SILENT=1 \
        BRAIN_CANCEL_ROOM=false BRAIN_ALWAYS_LISTEN=false BRAIN_ALWAYS_SPEAK=false BRAIN_SETUP_DONE=true \
        OLLAMA_BASE_URL=http://127.0.0.1:9 BRAIN_ADDR="127.0.0.1:$PORT" PATH=/usr/bin:/bin \
        DBUS_SESSION_BUS_ADDRESS=disabled: NO_AT_BRIDGE=1 \
        setsid "$PROGRAM" serve -addr "127.0.0.1:$PORT" > "$h/serve.log" 2>&1 < /dev/null &
    APP_PID=$!
}

# M3: milliseconds from the moment before the start to the first answer on
# /health. The clock is read before the program is started, so the time the
# measuring itself takes to begin counts against the program, never for it.
ready_ms() {
    python3 - "$PORT" "$APP_PID" "$BEGAN_NS" << 'PY'
import sys, time, urllib.request, os
port, pid, began_ns = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])
began = time.monotonic()
while time.monotonic() - began < 90:
    try:
        with urllib.request.urlopen(f'http://127.0.0.1:{port}/health', timeout=1) as r:
            if r.status == 200:
                print(round((time.time_ns() - began_ns) / 1_000_000))
                sys.exit(0)
    except OSError:
        pass
    if not os.path.isdir(f'/proc/{pid}'):
        sys.exit(3)
    time.sleep(0.02)
sys.exit(4)
PY
}

STARTS=()
for run in $(seq 1 "$RUNS"); do
    fresh_data
    BEGAN_NS="$(date +%s%N)"
    start_server
    if ! ms="$(ready_ms)"; then
        echo "the program did not answer on its start $run" >&2
        tail -20 "$WORK/run-home/serve.log" >&2
        exit 1
    fi
    STARTS+=("$ms")
    note "start $run: ready after $ms ms"
    [ "$run" = "$RUNS" ] || stop_app
done

VERSION="$(curl -fs -m 5 "http://127.0.0.1:$PORT/api/v1/version" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("version") or d.get("data",{}).get("version") or "")' 2> /dev/null || true)"
[ -n "$VERSION" ] || VERSION="$("$PROGRAM" version 2> /dev/null | head -1 || true)"

# M5: the first page and every file it loads from the program: what the
# markup names, what those scripts import and what those styles name.
python3 - "$PORT" > "$WORK/page.json" << 'PY'
import json, posixpath, re, sys, urllib.request
base = f'http://127.0.0.1:{sys.argv[1]}'
def get(path):
    with urllib.request.urlopen(base + path, timeout=20) as r:
        return r.read()
def local(ref, frm):
    ref = ref.split('#')[0].split('?')[0].strip()
    if not ref or ref.startswith(('http:', 'https:', 'data:', '//', 'blob:')):
        return None
    return ref if ref.startswith('/') else posixpath.normpath(posixpath.join(posixpath.dirname(frm), ref))
page = get('/')
# Names a script imports by a short name are written in the page's import map.
names = {}
for block in re.findall(rb'<script type="importmap">(.*?)</script>', page, re.S):
    names.update(json.loads(block).get('imports', {}))
def imported(ref, frm):
    if ref.startswith(('.', '/')):
        return local(ref, frm)
    for short in sorted(names, key=len, reverse=True):
        if ref == short or (short.endswith('/') and ref.startswith(short)):
            return local(names[short] + ref[len(short):], '/')
    return None
todo = [local(r.decode(), '/') for r in
        re.findall(rb'<script[^>]+src="([^"]+)"', page) + re.findall(rb'<link[^>]+href="([^"]+)"', page) + re.findall(rb'<img[^>]+src="([^"]+)"', page)]
seen, total, missing = set(), len(page), []
while todo:
    path = todo.pop()
    if not path or path in seen:
        continue
    seen.add(path)
    try:
        body = get(path)
    except OSError as e:
        missing.append(f'{path}: {e}'); continue
    total += len(body)
    if path.endswith(('.js', '.mjs')):
        # Imports written at the start of a line: what the script cannot run without.
        found = re.findall(rb"""(?m)^\s*(?:import|export)\s[^'"`;]*?from\s*['"]([^'"]+)['"]""", body) + re.findall(rb"""(?m)^\s*import\s*['"]([^'"]+)['"]""", body)
        todo += [imported(r.decode(), path) for r in found]
    elif path.endswith('.css'):
        found = re.findall(rb"""url\(\s*['"]?([^'")]+)['"]?\s*\)""", body) + re.findall(rb"""@import\s+['"]([^'"]+)['"]""", body)
        todo += [local(r.decode(), path) for r in found]
if missing:
    sys.stderr.write('files the first page names that the program does not give:\n  ' + '\n  '.join(missing) + '\n')
    sys.exit(1)
print(json.dumps({'requests': len(seen) + 1, 'bytes': total}))
PY

# M8: the interface's sentences, and how many have Bulgarian of their own.
python3 - "$HERE/clients/internal/brain/server/assets/js/i18n.js" > "$WORK/words.json" << 'PY'
import json, re, sys
src = open(sys.argv[1], encoding='utf-8').read()
# 'key': ['English', 'Български'] with either kind of quote, strings joined by +.
string = r"""(?:'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"|`(?:[^`\\]|\\.)*`)"""
joined = rf"{string}(?:\s*\+\s*{string})*"
pairs = re.findall(rf"({string})\s*:\s*\[\s*({joined})\s*,\s*({joined})\s*,?\s*\]", src)
keys = bulgarian = same = 0
for _, en, bg in pairs:
    keys += 1
    if re.search('[\u0400-\u04FF]', bg):
        bulgarian += 1
    elif re.sub(r'\s+', '', en) == re.sub(r'\s+', '', bg):
        same += 1
print(json.dumps({'sentences': keys, 'bulgarian': bulgarian, 'same_in_both': same}))
PY

# M2: the server resting, by itself.
note "the server rests for ${SETTLE_SECONDS}s, then is measured for ${REST_SECONDS}s"
sleep "$SETTLE_SECONDS"
python3 - "$APP_PID" "$REST_SECONDS" > "$WORK/server.json" << 'PY'
import json, os, sys, time
HZ = os.sysconf('SC_CLK_TCK')
def tree(root):
    out, todo = [], [root]
    while todo:
        p = todo.pop(); out.append(p)
        for t in os.listdir(f'/proc/{p}/task') if os.path.isdir(f'/proc/{p}/task') else []:
            try: todo += [int(c) for c in open(f'/proc/{p}/task/{t}/children').read().split()]
            except OSError: pass
    return out
def ticks(p):
    try:
        s = open(f'/proc/{p}/stat').read(); f = s[s.rindex(')') + 2:].split()
        return int(f[11]) + int(f[12])
    except OSError: return 0
def pss(p):
    try: return sum(int(line.split()[1]) for line in open(f'/proc/{p}/smaps_rollup') if line.startswith('Pss:'))
    except (OSError, ValueError, IndexError): return 0
pid, secs = int(sys.argv[1]), float(sys.argv[2])
pids = tree(pid)
a = sum(ticks(p) for p in pids); t0 = time.time(); time.sleep(secs); dt = time.time() - t0
pids = tree(pid)
b = sum(ticks(p) for p in pids)
print(json.dumps({'cpu_percent': round((b - a) / HZ / dt * 100, 2), 'memory_mib': round(sum(pss(p) for p in pids) / 1024, 1)}))
PY
stop_app

# M6: the window, with the budgets of the load check.
WINDOW_STATE="not measured"
: > "$WORK/window.txt"
if [ "$WINDOW" = 1 ]; then
    if command -v Xvfb > /dev/null && command -v xdotool > /dev/null; then
        note "the window: scripts/load-check.sh (about four minutes)"
        if LOAD_CHECK_PORT="$((PORT + 1))" bash "$HERE/scripts/load-check.sh" "$PROGRAM" > "$WORK/window.txt" 2>&1; then
            WINDOW_STATE="within budget"
        else
            WINDOW_STATE="over budget"
        fi
    else
        WINDOW_STATE="not measured (Xvfb or xdotool is missing)"
    fi
fi

mkdir -p "$(dirname "$OUT")"
python3 - "$OUT" "$VERSION" "$DEB_BYTES" "$INSTALLED_KB" "$UNPACKED_BYTES" "$WINDOWS_BYTES" "$WINDOW_STATE" \
    "$WORK/page.json" "$WORK/words.json" "$WORK/server.json" "$WORK/window.txt" "$ENGINE_LINUX" "$ENGINE_WINDOWS" "${STARTS[@]}" << 'PY'
import json, os, platform, re, statistics, sys, time
out, version, deb, installed_kb, unpacked, windows, window_state, page, words, server, window_log, engine_linux, engine_windows = sys.argv[1:14]
starts = [int(x) for x in sys.argv[14:]]
num = lambda s: None if s in ('null', '') else int(s)
def cores():
    try: return len(os.sched_getaffinity(0))
    except AttributeError: return os.cpu_count()
def memory_gb():
    try:
        for line in open('/proc/meminfo'):
            if line.startswith('MemTotal:'): return round(int(line.split()[1]) / 1024 / 1024)
    except OSError: pass
    return None
window = {'state': window_state}
log = open(window_log, encoding='utf-8', errors='replace').read()
# The load check's own lines: "awake: 12.34 % of one core" and "memory: 345.6 MB".
for name in ('awake', 'calm', 'resting', 'hidden'):
    m = re.search(rf'(?m)^\s*{name}: (\d+(?:\.\d+)?) %', log)
    if m: window[name + '_percent'] = float(m.group(1))
m = re.search(r'(?m)^\s*memory: (\d+(?:\.\d+)?) MB', log)
if m: window['memory_mb'] = float(m.group(1))
result = {
    'version': version,
    'measured': time.strftime('%Y-%m-%d'),
    'machine': {'cores': cores(), 'memory_gb': memory_gb(), 'system': platform.platform(terse=True)},
    'download': {'deb_bytes': num(deb), 'installed_kb': num(installed_kb), 'unpacked_bytes': num(unpacked), 'windows_setup_bytes': num(windows)},
    'engine': {'linux_bytes': int(engine_linux), 'windows_bytes': int(engine_windows)},
    'start': {'ready_ms': starts, 'ready_ms_median': int(statistics.median(starts))},
    'server': json.load(open(server)),
    'first_screen': json.load(open(page)),
    'window': window,
    'bulgarian': json.load(open(words)),
}
b = result['bulgarian']
b['share_percent'] = round(100 * b['bulgarian'] / b['sentences'], 1) if b['sentences'] else None
with open(out, 'w', encoding='utf-8') as f:
    json.dump(result, f, indent=2, ensure_ascii=False); f.write('\n')

mb = lambda n: 'not measured' if n is None else f'{n / 1_000_000:.1f} MB'
d, e = result['download'], result['engine']
both = lambda a, b: None if a is None or b is None else a + b
seen = ''.join(f", {k.replace('_percent', '')} {v} %" for k, v in window.items() if k.endswith('_percent'))
seen += f", memory {window['memory_mb']} MB" if 'memory_mb' in window else ''
rows = [
    ('M1', 'Download, Linux (.deb)', mb(d['deb_bytes'])),
    ('M1', 'The same with the engine (Ollama)', mb(both(d['deb_bytes'], e['linux_bytes']))),
    ('M1', 'On disk, Linux, without the engine', mb(d['unpacked_bytes'])),
    ('M1', 'Download, Windows (setup)', mb(d['windows_setup_bytes'])),
    ('M1', 'The same with the engine (Ollama)', mb(both(d['windows_setup_bytes'], e['windows_bytes']))),
    ('M2', 'Server resting, memory', f"{result['server']['memory_mib']} MiB"),
    ('M2', 'Server resting, one core', f"{result['server']['cpu_percent']} %"),
    ('M3', 'Start to ready (median)', f"{result['start']['ready_ms_median']} ms"),
    ('M5', 'Files of the first page', f"{result['first_screen']['requests']} files, {result['first_screen']['bytes'] / 1_000_000:.2f} MB"),
    ('M6', 'Window', window_state + seen),
    ('M8', 'Sentences with Bulgarian', f"{b['bulgarian']} of {b['sentences']} ({b['share_percent']} %)"),
]
print(f"PN Scripts Assistant {version}, measured {result['measured']} on {result['machine']['cores']} cores and {result['machine']['memory_gb']} GB\n")
print('| | Measure | This build |'); print('|---|---|---|')
for r in rows: print(f'| {r[0]} | {r[1]} | {r[2]} |')
if window_state == 'over budget':
    print("\nFAIL: the window is over the load check's budget; its last lines:\n" + log[-3000:])
    sys.exit(1)
PY

if [ -n "$CHECK" ]; then
    compare "$OUT" "$CHECK"
fi
