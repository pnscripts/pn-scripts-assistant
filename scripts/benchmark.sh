#!/usr/bin/env bash
#
# benchmark.sh — the repeatable measurements of docs/benchmark-<version>.md.
#
#   scripts/benchmark.sh [measure ...]          (default: M1 M2 M3 M4 M5 M6 M8)
#
# Writes a dated markdown table of what THIS program costs on THIS machine:
#
#   M1  install size: the .deb as downloaded, its Installed-Size, its files
#       on disk; the Windows installer of a published release (BENCH_WINDOWS_TAG)
#   M2  idle load: scripts/load-check.sh (awake, calm, resting, hidden in
#       percent of one core; memory held, in MB)
#   M3  start to ready: from the launch to the first answer of the served
#       address, and to the window being on the screen
#   M4  the first token and the speed of a model asked straight through
#       Ollama, and the time to the whole answer through the program, cold
#       and warm (needs BENCH_OLLAMA, an Ollama that has BENCH_MODEL)
#   M5  page weight: bytes and requests of the first load of the main page
#       from the real server, and the size of the assets built into the
#       program (needs BENCH_PLAYWRIGHT, a node_modules with playwright-core)
#   M6  the budgets of CI's idle load job, as they stand in ci.yml, held
#       against the medians of M2
#   M8  how much of the interface is in Bulgarian: sentences with both
#       languages in the main page's table and in the setup wizard's
#
# M7 (steps from the installer to the first answer) is walked by a person
# and written down as a list in the document; a script cannot count it.
#
# Each timed measure is taken BENCH_RUNS times (default 3) and the median is
# reported; the load average of the machine is written beside every run, and
# a run waits (at most BENCH_LOAD_WAIT seconds) for it to fall under
# BENCH_LOAD_MAX first. Nothing is estimated: a measure that cannot be taken
# here says so and why.
#
# Settings, all optional:
#   BENCH_PROGRAM       the program (default build/pn-scripts-assistant)
#   BENCH_DEB           the .deb to weigh (default: the newest in build/packages)
#   BENCH_WINDOWS_TAG   a published release whose Windows installer is weighed
#                       through gh (for example v1.5.0); empty leaves it out
#   BENCH_OLLAMA        address of an Ollama for M4 (never the one you use:
#                       start a scratch one on its own port and models folder)
#   BENCH_MODEL         the model of M4 (default llama3.2:3b)
#   BENCH_RUNS          runs per timed measure (default 3)
#   BENCH_LOAD_MAX      load average to wait for before a run (default 3)
#   BENCH_LOAD_WAIT     how long to wait for it, seconds (default 1200)
#   BENCH_PLAYWRIGHT    node_modules folder that has playwright-core (M5)
#   BENCH_CHROME        the browser of M5 (default /usr/bin/google-chrome)
#   BENCH_OUT           write the table here as well as to the screen
#   BENCH_PORT          first of the three ports it serves on (default 8881)
#
# Touches nothing outside its scratch folder: own HOME and XDG folders, a
# scratch brain, a key file instead of the keyring, no sound, no microphone,
# its own virtual display (never the one you sit at). Everything it starts
# is stopped by pid. Needs curl, python3 and, per measure: dpkg-deb (M1);
# Xvfb, xdotool (M2, M3); node (M5, M8); go (M8).
set -euo pipefail

# Numbers are written one way whatever the language of the system.
export LC_ALL=C

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/.." && pwd)"

PROGRAM="${BENCH_PROGRAM:-$ROOT/build/pn-scripts-assistant}"
RUNS="${BENCH_RUNS:-3}"
LOAD_MAX="${BENCH_LOAD_MAX:-3}"
LOAD_WAIT="${BENCH_LOAD_WAIT:-1200}"
MODEL="${BENCH_MODEL:-llama3.2:3b}"
OLLAMA="${BENCH_OLLAMA:-}"
PORT="${BENCH_PORT:-8881}"
CHROME="${BENCH_CHROME:-/usr/bin/google-chrome}"
PROMPT="In two short sentences, say what a local assistant on a home computer is good for and what it is not good for."

if [ "$#" -gt 0 ]; then MEASURES="$*"; else MEASURES="M1 M2 M3 M4 M5 M6 M8"; fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/pnsa-benchmark.XXXXXX")"
TABLE="$WORK/table.md"
NOTES="$WORK/notes.md"
: > "$TABLE"
: > "$NOTES"

APP_PID=""
XVFB_PID=""

stop_pid() {
    local pid="$1"
    [ -n "$pid" ] || return 0
    kill "$pid" 2> /dev/null || return 0
    for _ in $(seq 1 40); do kill -0 "$pid" 2> /dev/null || return 0; sleep 0.25; done
    kill -9 "$pid" 2> /dev/null || true
}

# shellcheck disable=SC2317 # reached through the EXIT trap
stop_all() {
    stop_pid "$APP_PID"
    stop_pid "$XVFB_PID"
    rm -rf "$WORK"
}
trap stop_all EXIT

say() { echo "→ $*" >&2; }
row() { printf '| %s | %s | %s |\n' "$1" "$2" "$3" >> "$TABLE"; }
note() { printf -- '- %s\n' "$*" >> "$NOTES"; }
wanted() { case " $MEASURES " in *" $1 "*) return 0 ;; *) return 1 ;; esac; }
now_ms() { date +%s%3N; }
load_now() { cut -d' ' -f1 /proc/loadavg; }

# The middle of the numbers given, one per line.
median() { sort -g | awk '{ v[NR] = $1 } END { if (NR == 0) { print "not measured"; exit } if (NR % 2) print v[(NR + 1) / 2]; else printf "%g\n", (v[NR / 2] + v[NR / 2 + 1]) / 2 }'; }

# Waits for the machine to be quiet enough to measure, and says what it was.
quiet() {
    local waited=0
    while [ "$(awk -v l="$(load_now)" -v m="$LOAD_MAX" 'BEGIN { print (l < m) ? 1 : 0 }')" != 1 ]; do
        [ "$waited" -ge "$LOAD_WAIT" ] && { say "load $(load_now) after ${LOAD_WAIT}s of waiting: measuring anyway, and saying so"; break; }
        sleep 15
        waited=$((waited + 15))
    done
    load_now
}

# A scratch brain with the terms accepted, as its owner does on the first
# start: what is measured is the program, not the agreement before it.
scratch() {
    local dir="$1"
    mkdir -p "$dir"/{home,config,DATA,run}
    chmod 700 "$dir/run"
    echo '{"id":"benchmark","schema":1}' > "$dir/DATA/.brain-root.json"
    local terms
    terms="$(grep -oE '^const Version = [0-9]+' "$ROOT/clients/internal/brain/terms/terms.go" | grep -oE '[0-9]+$')"
    printf '{"version": %s, "accepted_at": "2026-11-13T00:00:00Z", "language": "en"}\n' "$terms" > "$dir/DATA/terms-accepted.json"
}

# The program in a scratch environment: run_in <dir> <port> <ollama> <display> args...
run_in() {
    local dir="$1" port="$2" ollama="$3" display="$4"
    shift 4
    env -i HOME="$dir/home" XDG_CONFIG_HOME="$dir/config" XDG_DATA_HOME="$dir/home/.local/share" \
        XDG_CACHE_HOME="$dir/home/.cache" XDG_RUNTIME_DIR="$dir/run" PN_SCRIPTS_ASSISTANT_DATA_ROOT="$dir/DATA" \
        PN_SCRIPTS_ASSISTANT_KEYRING=file PN_SCRIPTS_ASSISTANT_SILENT=1 BRAIN_CANCEL_ROOM=false \
        BRAIN_ALWAYS_LISTEN=false BRAIN_ALWAYS_SPEAK=false BRAIN_SETUP_DONE=true BRAIN_LOOK_ONLINE=false \
        OLLAMA_BASE_URL="$ollama" OLLAMA_DEFAULT_MODEL="$MODEL" BRAIN_ADDR="127.0.0.1:$port" PATH=/usr/bin:/bin \
        DBUS_SESSION_BUS_ADDRESS=disabled: NO_AT_BRIDGE=1 DISPLAY="$display" \
        "$PROGRAM" "$@"
}

port_free() { ! curl -s -m 1 -o /dev/null "http://127.0.0.1:$1/health"; }

need_program() {
    [ -x "$PROGRAM" ] || { echo "no program at $PROGRAM: build it first (CGO_ENABLED=1 make build) or set BENCH_PROGRAM" >&2; exit 1; }
}

# --------------------------------------------------------------------- M1
if wanted M1; then
    say "M1 install size"
    DEB="${BENCH_DEB:-$(find "$ROOT/build/packages" -maxdepth 1 -name '*.deb' -printf '%T@ %p\n' 2> /dev/null | sort -n | tail -1 | cut -d' ' -f2-)}"

    if [ -n "$DEB" ] && [ -f "$DEB" ]; then
        bytes="$(stat -c %s "$DEB")"
        installed_kb="$(dpkg-deb -f "$DEB" Installed-Size)"
        mkdir -p "$WORK/deb"
        dpkg-deb -x "$DEB" "$WORK/deb"
        on_disk="$(du -sb "$WORK/deb" | cut -f1)"
        mb() { awk -v b="$1" 'BEGIN { printf "%.1f", b / 1000000 }'; }
        row "M1 download, .deb ($(dpkg-deb -f "$DEB" Version), $(dpkg-deb -f "$DEB" Architecture))" "$(mb "$bytes") MB ($bytes bytes)" "stat of $(basename "$DEB")"
        row "M1 installed, as the package states" "$(awk -v k="$installed_kb" 'BEGIN { printf "%.1f", k / 1000 }') MB (Installed-Size $installed_kb KiB)" "dpkg-deb -f"
        row "M1 installed, files on disk" "$(mb "$on_disk") MB ($on_disk bytes)" "dpkg-deb -x, du -sb"
        note "M1: Ollama and the model are not in the package. Setup fetches Ollama (the pinned release) and the model the person chooses; their sizes are in the document."
    else
        row "M1 download, .deb" "not measured" "no .deb in build/packages: run scripts/build-packages.sh deb, or set BENCH_DEB"
    fi

    if [ -n "${BENCH_WINDOWS_TAG:-}" ]; then
        if command -v gh > /dev/null; then
            if (cd "$ROOT" && gh release view "$BENCH_WINDOWS_TAG" --json assets) > "$WORK/assets.json" 2> "$WORK/gh.err"; then
                python3 -I - "$WORK/assets.json" "$BENCH_WINDOWS_TAG" >> "$TABLE" << 'PY'
import json, sys
assets = json.load(open(sys.argv[1])).get("assets", [])
found = [a for a in assets if a["name"].lower().endswith(".msi") or (a["name"].lower().endswith(".exe") and "setup" in a["name"].lower())]
if not found:
    print("| M1 download, Windows installer | not measured | no installer among the assets of %s |" % sys.argv[2])
for a in found:
    print("| M1 download, Windows installer, of %s | %.1f MB (%d bytes) | gh release view, %s |" % (sys.argv[2], a["size"] / 1e6, a["size"], a["name"]))
PY
            else
                row "M1 download, Windows installer" "not measured" "gh could not read release $BENCH_WINDOWS_TAG: $(head -1 "$WORK/gh.err")"
            fi
        else
            row "M1 download, Windows installer" "not measured" "gh is not installed"
        fi
    fi
fi

# --------------------------------------------------------------------- M2
if wanted M2 || wanted M6; then
    need_program
    say "M2 idle load, $RUNS runs of scripts/load-check.sh (about four minutes each)"

    for state in awake calm resting hidden memory; do : > "$WORK/m2.$state"; done
    loads=""

    for run in $(seq 1 "$RUNS"); do
        load="$(quiet)"
        loads="$loads $load"
        # Budgets wide open: this run measures, M6 judges.
        if LOAD_CHECK_PORT="$PORT" bash "$HERE/load-check.sh" "$PROGRAM" 1000 1000 1000 100000 1000 > "$WORK/m2.$run.log" 2>&1; then
            for state in awake calm resting hidden; do
                grep -oE "^  $state: [0-9.]+" "$WORK/m2.$run.log" | grep -oE '[0-9.]+$' >> "$WORK/m2.$state"
            done
            grep -oE '^  memory: [0-9.]+' "$WORK/m2.$run.log" | grep -oE '[0-9.]+$' >> "$WORK/m2.memory"
        else
            say "load-check run $run failed:"
            tail -5 "$WORK/m2.$run.log" >&2
        fi
    done

    for state in awake calm resting hidden; do
        row "M2 $state" "$(median < "$WORK/m2.$state") % of one core" "median of: $(tr '\n' ' ' < "$WORK/m2.$state")"
    done
    row "M2 memory held while resting" "$(median < "$WORK/m2.memory") MB" "median of: $(tr '\n' ' ' < "$WORK/m2.memory")"
    note "M2: load average before each run:$loads. The program, its page and network processes and the display server are counted together; memory is the proportional set size."
fi

# --------------------------------------------------------------------- M6
if wanted M6; then
    say "M6 the budgets of CI"
    line="$(grep -oE 'scripts/load-check\.sh /usr/bin/pn-scripts-assistant( [0-9]+)+' "$ROOT/.github/workflows/ci.yml" | head -1)"

    if [ -n "$line" ]; then
        # shellcheck disable=SC2086 # the budgets are words on purpose
        set -- ${line#* * }
        resting_b="$1" hidden_b="$2" calm_b="$3" memory_b="$4" awake_b="$5"
        verdict() { awk -v v="$1" -v b="$2" 'BEGIN { print (v + 0 <= b + 0) ? "within" : "OVER" }'; }
        for pair in "awake $awake_b" "calm $calm_b" "resting $resting_b" "hidden $hidden_b" "memory $memory_b"; do
            # shellcheck disable=SC2086
            set -- $pair
            got="$(median < "$WORK/m2.$1")"
            unit="% of one core"
            [ "$1" = memory ] && unit="MB"
            row "M6 CI budget, $1" "$2 $unit; measured here $got: $(verdict "$got" "$2")" "ci.yml, job \"Idle load stays under budget\""
        done
        note "M6: CI's budgets are set for its runner (software drawing on every core), not for this machine; the local defaults of load-check.sh are 45, 12, 6, 3 % and 550 MB."
    else
        row "M6 CI budgets" "not measured" "ci.yml no longer names them where this script reads them"
    fi
fi

# --------------------------------------------------------------------- M3
if wanted M3; then
    need_program
    say "M3 start to ready, $RUNS runs"
    : > "$WORK/m3.served"
    : > "$WORK/m3.window"
    loads=""

    for run in $(seq 1 "$RUNS"); do
        load="$(quiet)"
        loads="$loads $load"
        dir="$WORK/m3.$run"
        scratch "$dir"
        port=$((PORT + 1))
        port_free "$port" || { echo "port $port is busy" >&2; exit 1; }

        exec 9> "$dir/display"
        Xvfb -displayfd 9 -screen 0 1366x768x24 -nolisten tcp > "$dir/xvfb.log" 2>&1 &
        XVFB_PID=$!
        exec 9>&-
        for _ in $(seq 1 100); do [ -s "$dir/display" ] && break; sleep 0.1; done
        display=":$(head -1 "$dir/display")"

        began="$(now_ms)"
        run_in "$dir" "$port" http://127.0.0.1:9 "$display" app --skip-setup > "$dir/app.log" 2>&1 < /dev/null &
        APP_PID=$!

        served=""
        for _ in $(seq 1 1200); do
            if curl -fs -m 1 -o /dev/null "http://127.0.0.1:$port/health"; then served="$(now_ms)"; break; fi
            sleep 0.05
        done

        window=""
        for _ in $(seq 1 600); do
            if DISPLAY="$display" xdotool search --onlyvisible --class pn-scripts-assistant > /dev/null 2>&1; then window="$(now_ms)"; break; fi
            sleep 0.05
        done

        [ -n "$served" ] && echo $((served - began)) >> "$WORK/m3.served"
        [ -n "$window" ] && echo $((window - began)) >> "$WORK/m3.window"

        stop_pid "$APP_PID"; APP_PID=""
        stop_pid "$XVFB_PID"; XVFB_PID=""
    done

    row "M3 launch to the address answering" "$(median < "$WORK/m3.served") ms" "median of: $(tr '\n' ' ' < "$WORK/m3.served")"
    row "M3 launch to the window on the screen" "$(median < "$WORK/m3.window") ms" "median of: $(tr '\n' ' ' < "$WORK/m3.window")"
    note "M3: load average before each run:$loads. A scratch brain that has been opened never before (the first start seals it and installs the built-in skills); polled every 50 ms."
fi

# --------------------------------------------------------------------- M4
if wanted M4; then
    if [ -z "$OLLAMA" ]; then
        row "M4 first token and speed" "not measured" "BENCH_OLLAMA is not set (a scratch Ollama that has $MODEL)"
    elif ! curl -fs -m 5 "$OLLAMA/api/tags" | grep -q "\"$MODEL\""; then
        row "M4 first token and speed" "not measured" "$OLLAMA does not have $MODEL"
    else
        need_program
        say "M4 first token and speed with $MODEL, $RUNS runs raw and $RUNS through the program"
        for f in first tps load total cold warm; do : > "$WORK/m4.$f"; done
        loads=""
        unload() { curl -s -m 30 -o /dev/null "$OLLAMA/api/generate" -d "{\"model\":\"$MODEL\",\"keep_alive\":0}" || true; sleep 2; }

        for run in $(seq 1 "$RUNS"); do
            load="$(quiet)"
            loads="$loads $load"
            unload
            # Cold: the model is loaded by this very request.
            python3 -I - "$OLLAMA" "$MODEL" "$PROMPT" >> "$WORK/m4.raw" << 'PY'
import json, sys, time, urllib.request
url, model, prompt = sys.argv[1:4]
body = json.dumps({"model": model, "prompt": prompt, "stream": True, "options": {"seed": 1, "temperature": 0}}).encode()
began = time.monotonic()
first = None
last = {}
with urllib.request.urlopen(urllib.request.Request(url + "/api/generate", body, {"Content-Type": "application/json"}), timeout=900) as r:
    for line in r:
        if not line.strip():
            continue
        last = json.loads(line)
        if first is None and last.get("response"):
            first = time.monotonic() - began
total = time.monotonic() - began
print("%.0f %.2f %.0f %.0f" % (first * 1000, last["eval_count"] / (last["eval_duration"] / 1e9), last.get("load_duration", 0) / 1e6, total * 1000))
PY
            read -r first tps loaded total < <(tail -1 "$WORK/m4.raw")
            echo "$first" >> "$WORK/m4.first"; echo "$tps" >> "$WORK/m4.tps"
            echo "$loaded" >> "$WORK/m4.load"; echo "$total" >> "$WORK/m4.total"
        done

        dir="$WORK/m4.brain"
        scratch "$dir"
        port=$((PORT + 2))
        port_free "$port" || { echo "port $port is busy" >&2; exit 1; }
        run_in "$dir" "$port" "$OLLAMA" "" serve -addr "127.0.0.1:$port" > "$dir/serve.log" 2>&1 < /dev/null &
        APP_PID=$!
        for _ in $(seq 1 120); do curl -fs -m 1 -o /dev/null "http://127.0.0.1:$port/health" && break; sleep 0.5; done

        ask() {
            local began ended
            began="$(now_ms)"
            curl -s -m 900 -o "$dir/answer.json" -H 'Content-Type: application/json' \
                -d "$(python3 -I -c 'import json,sys; print(json.dumps({"message": sys.argv[1]}))' "$PROMPT")" \
                "http://127.0.0.1:$port/api/chat"
            ended="$(now_ms)"
            # An answer with words in it, or the run does not count.
            python3 -I -c 'import json,sys; d=json.load(open(sys.argv[1])); d=d.get("data",d); sys.exit(0 if len(str(d.get("reply") or d.get("answer") or d.get("message") or "")) > 20 else 1)' "$dir/answer.json" || return 1
            echo $((ended - began))
        }

        for run in $(seq 1 "$RUNS"); do
            load="$(quiet)"
            loads="$loads $load"
            unload
            ask >> "$WORK/m4.cold" || say "the program gave no answer (cold, run $run): $(head -c 300 "$dir/answer.json")"
            ask >> "$WORK/m4.warm" || say "the program gave no answer (warm, run $run): $(head -c 300 "$dir/answer.json")"
        done

        stop_pid "$APP_PID"; APP_PID=""
        unload

        row "M4 raw, first token, model not loaded" "$(median < "$WORK/m4.first") ms" "median of: $(tr '\n' ' ' < "$WORK/m4.first")(of which loading the model: $(median < "$WORK/m4.load") ms)"
        row "M4 raw, speed" "$(median < "$WORK/m4.tps") tokens a second" "median of: $(tr '\n' ' ' < "$WORK/m4.tps")"
        row "M4 raw, whole answer, model not loaded" "$(median < "$WORK/m4.total") ms" "median of: $(tr '\n' ' ' < "$WORK/m4.total")"
        row "M4 through the program, whole answer, model not loaded" "$(median < "$WORK/m4.cold") ms" "median of: $(tr '\n' ' ' < "$WORK/m4.cold")"
        row "M4 through the program, whole answer, model loaded" "$(median < "$WORK/m4.warm") ms" "median of: $(tr '\n' ' ' < "$WORK/m4.warm")"
        note "M4: load average before each run:$loads. Model $MODEL, the same question every time: \"$PROMPT\". The program hands the page a whole answer, not a stream, so there is no first token to time through it; what it adds to the model's own time is its instructions and the tools it offers, which the model reads before it answers."
    fi
fi

# --------------------------------------------------------------------- M5
if wanted M5; then
    need_program
    say "M5 page weight"
    assets="$ROOT/clients/internal/brain/server/assets"
    stage="$ROOT/clients/internal/stage"
    built_in="$(du -sbc "$assets" "$stage"/*.js 2> /dev/null | tail -1 | cut -f1)"
    row "M5 assets built into the program" "$(awk -v b="$built_in" 'BEGIN { printf "%.2f", b / 1000000 }') MB ($built_in bytes)" "du -sb of the page's assets and the stage"

    if [ -n "${BENCH_PLAYWRIGHT:-}" ] && [ -d "$BENCH_PLAYWRIGHT/playwright-core" ] && command -v node > /dev/null && [ -x "$CHROME" ]; then
        dir="$WORK/m5"
        scratch "$dir"
        port=$((PORT + 2))
        port_free "$port" || { echo "port $port is busy" >&2; exit 1; }
        run_in "$dir" "$port" http://127.0.0.1:9 "" serve -addr "127.0.0.1:$port" > "$dir/serve.log" 2>&1 < /dev/null &
        APP_PID=$!
        for _ in $(seq 1 120); do curl -fs -m 1 -o /dev/null "http://127.0.0.1:$port/health" && break; sleep 0.5; done

        cat > "$dir/weigh.cjs" << 'JS'
// The first load of the main page in a browser with nothing kept. The page
// itself (document, scripts, styles, fonts, pictures) is weighed apart from
// the questions it asks the program, counted for ten seconds after loading.
const { chromium } = require(process.argv[2] + '/playwright-core');
(async () => {
  const browser = await chromium.launch({ executablePath: process.argv[3], headless: true,
    args: ['--mute-audio', '--disable-speech-api', '--disable-speech-synthesis-api'] });
  const page = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
  const page_ = { requests: 0, bytes: 0 }, asked = { requests: 0, bytes: 0 };
  const sizes = [];
  page.on('requestfinished', (request) => {
    const own = ['document', 'script', 'stylesheet', 'font', 'image', 'media'].includes(request.resourceType());
    sizes.push(request.sizes().then((s) => {
      const into = own ? page_ : asked;
      into.requests += 1;
      into.bytes += s.responseBodySize + s.responseHeadersSize;
    }).catch(() => {}));
  });
  await page.goto(process.argv[4], { waitUntil: 'load' });
  await new Promise((r) => setTimeout(r, 10000));
  await Promise.all(sizes);
  console.log(page_.requests + ' ' + page_.bytes + ' ' + asked.requests + ' ' + asked.bytes);
  await browser.close();
})();
JS
        for f in requests bytes asked askedbytes; do : > "$WORK/m5.$f"; done
        for run in $(seq 1 "$RUNS"); do
            if out="$(node "$dir/weigh.cjs" "$BENCH_PLAYWRIGHT" "$CHROME" "http://127.0.0.1:$port/" 2> "$dir/weigh.err")"; then
                read -r requests bytes asked askedbytes <<< "$out"
                echo "$requests" >> "$WORK/m5.requests"; echo "$bytes" >> "$WORK/m5.bytes"
                echo "$asked" >> "$WORK/m5.asked"; echo "$askedbytes" >> "$WORK/m5.askedbytes"
            else
                say "the browser did not load the page: $(head -3 "$dir/weigh.err")"
            fi
        done
        stop_pid "$APP_PID"; APP_PID=""

        row "M5 first load, the page itself" "$(median < "$WORK/m5.bytes") bytes in $(median < "$WORK/m5.requests") requests" "median of: $(tr '\n' ' ' < "$WORK/m5.bytes")"
        row "M5 first load, what the page asks the program in its first ten seconds" "$(median < "$WORK/m5.askedbytes") bytes in $(median < "$WORK/m5.asked") requests" "median of: $(tr '\n' ' ' < "$WORK/m5.askedbytes")"
        note "M5: the main page, from the real server, in $(basename "$CHROME") with an empty profile at 1440 by 900. Bytes are the answers as sent (headers and bodies). The page itself is the document, scripts, styles, fonts and pictures; its questions to the program (fetch) are counted apart, for ten seconds after loading."
    else
        row "M5 first load" "not measured" "needs node, $CHROME and BENCH_PLAYWRIGHT (a node_modules folder with playwright-core)"
    fi
fi

# --------------------------------------------------------------------- M8
if wanted M8; then
    say "M8 how much is in Bulgarian"

    if command -v node > /dev/null; then
        node - "$ROOT/clients/internal/brain/server/assets/js/i18n.js" >> "$TABLE" << 'JS'
// Every sentence of the main page's table: how many have both languages.
const fs = require('fs');
const src = fs.readFileSync(process.argv[2], 'utf8');
function table(name) {
  const at = src.indexOf('const ' + name + ' = {');
  if (at < 0) return {};
  let i = src.indexOf('{', at), depth = 0;
  const start = i;
  for (; i < src.length; i++) {
    const c = src[i];
    if (c === "'" || c === '"' || c === '`') { const q = c; i++; while (src[i] !== q) { if (src[i] === '\\') i++; i++; } continue; }
    if (c === '/' && src[i + 1] === '/') { while (src[i] !== '\n') i++; continue; }
    if (c === '/' && src[i + 1] === '*') { i = src.indexOf('*/', i) + 1; continue; }
    if (c === '{') depth++;
    if (c === '}') { depth--; if (!depth) break; }
  }
  return eval('(' + src.slice(start, i + 1) + ')');
}
let all = 0, both = 0, same = 0;
for (const name of ['STRINGS', 'TOOLS']) {
  for (const pair of Object.values(table(name))) {
    if (!Array.isArray(pair) || (!pair[0] && !pair[1])) continue; // an empty line on purpose is no sentence
    all += 1;
    if (pair[0] && pair[1]) both += 1;
    if (pair[0] === pair[1]) same += 1;
  }
}
console.log('| M8 main page, sentences with both languages | ' + both + ' of ' + all + ' (' + (100 * both / all).toFixed(1) + ' %); ' + same + ' read the same in both (names) | i18n.js, STRINGS and TOOLS |');
JS
    else
        row "M8 main page" "not measured" "node is not installed"
    fi

    if command -v go > /dev/null; then
        # The test is run with a scratch home; only Go's own folders are the real ones.
        counted="$(cd "$ROOT/clients" && { GOPATH="$(go env GOPATH)" GOCACHE="$(go env GOCACHE)" GOMODCACHE="$(go env GOMODCACHE)" GOFLAGS=-buildvcs=false HOME="$WORK" XDG_CONFIG_HOME="$WORK/config" XDG_DATA_HOME="$WORK/share" XDG_CACHE_HOME="$WORK/cache" go test ./internal/setup/ -run 'TestTheWizardCountsItsSentences' -v 2> /dev/null || true; } | { grep -oE 'wizard: .*' || true; } | head -1)"
        if [ -n "$counted" ]; then
            row "M8 setup wizard, sentences with both languages" "${counted#wizard: }" "clients/internal/setup/strings.go, counted by its own test"
        else
            row "M8 setup wizard" "not measured" "the count test did not run"
        fi
    else
        row "M8 setup wizard" "not measured" "go is not installed"
    fi
    note "M8: sentences of the interface, not text a model writes, output of the tools setup runs, or names of programs and models."
fi

# ------------------------------------------------------------------ the table
{
    echo "## Measured $(date '+%d.%m.%Y %H:%M') by scripts/benchmark.sh"
    echo
    echo "Machine: $(grep -m1 'model name' /proc/cpuinfo | cut -d: -f2 | sed 's/^ *//'), $(nproc) threads, $(awk '/MemTotal/ { printf "%.0f", $2 / 1048576 }' /proc/meminfo) GB of memory, $(grep -m1 '^PRETTY_NAME=' /etc/os-release | cut -d= -f2- | tr -d '"'), kernel $(uname -r)."
    if [ -x "$PROGRAM" ]; then echo "Program: $("$PROGRAM" version 2> /dev/null | head -1), commit $(git -C "$ROOT" rev-parse --short HEAD 2> /dev/null || echo unknown). Median of $RUNS runs where a measure is timed."; fi
    echo
    echo "| Measure | Result | How |"
    echo "|---|---|---|"
    cat "$TABLE"
    echo
    cat "$NOTES"
} > "$WORK/out.md"

cat "$WORK/out.md"
[ -n "${BENCH_OUT:-}" ] && cp "$WORK/out.md" "$BENCH_OUT"
exit 0
