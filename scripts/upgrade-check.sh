#!/bin/bash
#
# Upgrade check: a brain written by an earlier release, opened by this tree.
#
#   scripts/upgrade-check.sh [old-tag]        (default v0.8.1)
#
# Run from v0.8.1, v1.4.1, v1.6.0 and v1.7.0. UPGRADE_CHECK_PORT chooses the
# port (default 8851).
#
# 1. Builds the old release and this tree (CGO, as released).
# 2. Lets the old program create a sealed brain in a scratch folder — its own
#    HOME, settings folder and key file, no display, no D-Bus, no microphone,
#    no sound, no Ollama — then fills every kind of record through the old
#    store (scripts/upgrade-check/seed.go.txt).
# 3. Starts this tree's program on that brain (with the old run's marker still
#    there, as after a crash) and asks its API for the records.
# 4. Reads every record back through this tree's store, checks the schema is at
#    the newest migration and that no seeded word is in the clear on disk
#    (scripts/upgrade-check/verify.go.txt).
#
# Never touches a real brain: everything lives under a new temporary folder,
# both helpers refuse a root outside it, and the servers are stopped by pid.
# The seed uses the old store's API, so a release that changes it needs its
# own copy of seed.go.txt.
set -euo pipefail

OLD="${1:-v0.8.1}"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/pnsa-upgrade-check.XXXXXX")/scratchpad"
PORT="${UPGRADE_CHECK_PORT:-8851}"

mkdir -p "$WORK"/{old,new,bin,home,config,DATA,pathbin}
echo "→ scratch: $WORK"

git -C "$HERE" archive "$OLD" | tar -x -C "$WORK/old"
git -C "$HERE" archive HEAD | tar -x -C "$WORK/new"

mkdir -p "$WORK/old/clients/internal/zzseed" "$WORK/new/clients/internal/zzverify"
cp "$HERE/scripts/upgrade-check/seed.go.txt" "$WORK/old/clients/internal/zzseed/main.go"
cp "$HERE/scripts/upgrade-check/verify.go.txt" "$WORK/new/clients/internal/zzverify/main.go"
printf 'package store\n\nfunc Migrations() int { return len(migrations) }\n' > "$WORK/new/clients/internal/brain/store/zz_export.go"

echo "→ building $OLD and this tree"
(cd "$WORK/old/clients" && CGO_ENABLED=1 go build -o "$WORK/bin/old" ./cmd/pn-scripts-assistant && CGO_ENABLED=1 go build -o "$WORK/bin/seed" ./internal/zzseed)
(cd "$WORK/new/clients" && CGO_ENABLED=1 go build -o "$WORK/bin/new" ./cmd/pn-scripts-assistant && CGO_ENABLED=1 go build -o "$WORK/bin/verify" ./internal/zzverify)

echo '{"id":"upgrade-check","schema":1}' > "$WORK/DATA/.brain-root.json"
for b in sh git node; do p="$(command -v "$b" || true)"; [ -n "$p" ] && ln -sf "$p" "$WORK/pathbin/$b"; done

run_env() {
    env -i HOME="$WORK/home" XDG_CONFIG_HOME="$WORK/config" XDG_DATA_HOME="$WORK/home/.local/share" \
        XDG_CACHE_HOME="$WORK/home/.cache" PN_SCRIPTS_ASSISTANT_DATA_ROOT="$WORK/DATA" \
        PN_SCRIPTS_ASSISTANT_KEYRING=file PN_SCRIPTS_ASSISTANT_SILENT=1 BRAIN_CANCEL_ROOM=false \
        BRAIN_ALWAYS_LISTEN=false BRAIN_ALWAYS_SPEAK=false BRAIN_SETUP_DONE=true BRAIN_LOOK_ONLINE=false \
        OLLAMA_BASE_URL=http://127.0.0.1:9 BRAIN_ADDR="127.0.0.1:$PORT" PATH="$WORK/pathbin" \
        DBUS_SESSION_BUS_ADDRESS=disabled: "$@"
}

serve() {
    local bin="$1" log="$2"
    shift 2
    # Anything after the log is more environment for this run (NAME=value).
    run_env "$@" /usr/bin/setsid "$bin" serve > "$log" 2>&1 < /dev/null &

    for _ in $(seq 1 60); do
        curl -s -m 2 "http://127.0.0.1:$PORT/health" > /dev/null && break
        sleep 1
    done

    curl -s -m 2 "http://127.0.0.1:$PORT/health" > /dev/null || { echo "did not start:"; tail -20 "$2"; exit 1; }
}

stop() {
    local pid
    pid="$(ss -ltnpH "sport = :$PORT" | grep -o 'pid=[0-9]*' | head -1 | cut -d= -f2)"
    [ -n "$pid" ] && kill "$pid"

    for _ in $(seq 1 20); do
        ss -ltnH "sport = :$PORT" | grep -q . || return 0
        sleep 0.5
    done
}

# Nothing else may be answering on the port: a server an earlier run left
# behind would be asked instead of the one started here, and every check
# after that would be about the wrong program. And whatever happens below,
# the server this run started is stopped when the run ends.
if ss -ltnH "sport = :$PORT" | grep -q .; then
    echo "port $PORT is busy: stop what is listening there (ss -ltnp \"sport = :$PORT\") and run again"
    exit 1
fi
trap 'stop || true' EXIT

echo "→ $OLD creates the brain"
# An OpenAI key only in the environment, and a setting saved on the Models
# page: older versions copied that key into the settings file. Nothing can
# prove afterwards that it was not typed, so this tree must keep it.
serve "$WORK/bin/old" "$WORK/old.log" OPENAI_API_KEY=zz-old-env-copy-key-1111
# From 1.0.4 the older release asks for its terms of use before it is used:
# accepted here as its person did, and then this tree must not ask again.
old_terms="$(curl -s -m 5 "http://127.0.0.1:$PORT/api/terms" | python3 -c 'import json, sys; print(json.load(sys.stdin)["version"])' 2>/dev/null || true)"
if [ -n "$old_terms" ]; then
    curl -fs -m 5 -X POST -H 'Content-Type: application/json' -d "{\"version\":$old_terms,\"language\":\"en\"}" \
        "http://127.0.0.1:$PORT/api/terms" > /dev/null || { echo "  FAIL  accepting the terms in $OLD"; exit 1; }
fi
curl -fs -m 5 -X POST -H 'Content-Type: application/json' -d '{"provider":"openai","model":"zz-old-model"}' \
    "http://127.0.0.1:$PORT/api/providers/connect" > /dev/null || { echo "  FAIL  the old program did not save a model"; exit 1; }
# What the older release lets leave this computer, as it says itself: this
# tree must say the same after the upgrade (a new brain is private from
# 1.6.0, and an upgrade changes nothing about what may leave).
privacy_of() {
    curl -s -m 5 "http://127.0.0.1:$PORT/api/status" | python3 -c '
import json, sys
data = json.load(sys.stdin)
data = data.get("data", data)
privacy = data.get("privacy", "")
print(privacy.get("mode", "") if isinstance(privacy, dict) else privacy)
' 2>/dev/null || true
}
old_privacy="$(privacy_of)"
[ -n "$old_privacy" ] || { echo "  FAIL  $OLD does not say what may leave"; exit 1; }
stop
# A Gemini key typed in setup, written as setup writes it: this tree must
# keep it through every save (it used to be dropped by the first one).
echo 'GOOGLE_API_KEY=zz-typed-google-key-2222' >> "$WORK/DATA/brain.conf"

echo "→ $OLD fills it"
run_env "$WORK/bin/seed"

# The groups of tools (1.5.0). An older release that had no groups left a
# record of what it used (the seed: a VAT month done, a click asked for),
# and this tree switches those groups on at its first start. A release from
# 1.5.0 on did that itself when the brain was new, so nothing is switched
# on for it again: its person's own switches are in the settings file, and
# this tree must keep exactly those. Written here as that release's window
# writes them (books and computer, the same two).
since_groups=0
case "$OLD" in
    v[0-9]*) [ "$(printf '%s\n' v1.5.0 "$OLD" | sort -V | head -1)" = v1.5.0 ] && since_groups=1 ;;
    *) since_groups=1 ;;
esac
if [ "$since_groups" = 1 ]; then
    if grep -q '^BRAIN_EXTRAS=' "$WORK/DATA/brain.conf"; then
        sed -i 's/^BRAIN_EXTRAS=.*/BRAIN_EXTRAS=books,computer/' "$WORK/DATA/brain.conf"
    else
        echo 'BRAIN_EXTRAS=books,computer' >> "$WORK/DATA/brain.conf"
    fi
fi

# A voice chosen from the three 0.13 installed, which this tree withdrew
# (trained from research-only recordings): it must become the robot. The
# old program may not have written its settings file in this run; then the
# file is made as 0.13 would write that one line.
if [ -f "$WORK/DATA/brain.conf" ] && grep -q '^BRAIN_VOICE=' "$WORK/DATA/brain.conf"; then
    sed -i 's/^BRAIN_VOICE=.*/BRAIN_VOICE=en_GB-alba-medium/' "$WORK/DATA/brain.conf"
else
    echo 'BRAIN_VOICE=en_GB-alba-medium' >> "$WORK/DATA/brain.conf"
fi

# "Answer only me" on, with the model, its runtime and a taught voice where
# 1.0.0 put them (stand-ins). 1.0.1 withdrew the model (trained on recordings
# licensed for research only): the setting must be switched off, nothing
# fetched, nothing loaded, and the files left where they are.
if grep -q '^BRAIN_ONLY_ME=' "$WORK/DATA/brain.conf"; then
    sed -i 's/^BRAIN_ONLY_ME=.*/BRAIN_ONLY_ME=1/' "$WORK/DATA/brain.conf"
else
    echo 'BRAIN_ONLY_ME=1' >> "$WORK/DATA/brain.conf"
fi
SPEAKER="$WORK/home/.local/share/pn-scripts-assistant/voice"
mkdir -p "$SPEAKER"
echo stand-in > "$SPEAKER/voiceprint.onnx"
echo stand-in > "$SPEAKER/libonnxruntime.so"
echo 1.29.0 > "$SPEAKER/libonnxruntime.version"

# The voice files 0.13's setup put in place (stand-ins: nothing here speaks).
# With looking online off this tree must not fetch anything and must report
# the voice as out of date, offering Update.
VOICES="$WORK/home/.local/share/piper/voices"
mkdir -p "$VOICES"
for v in en_GB-alba-medium en_GB-jenny_dioco-medium en_GB-northern_english_male-medium; do
    echo stand-in > "$VOICES/$v.onnx"
    echo '{}' > "$VOICES/$v.onnx.json"
done

echo "→ this tree opens it"
# Keys only in the environment of this run: used, and never written down
# by the saves this run makes (the voice moved, a model chosen below).
serve "$WORK/bin/new" "$WORK/new.log" OPENAI_API_KEY=zz-new-env-openai-3333 \
    OPENROUTER_API_KEY=zz-new-env-openrouter-4444 GROQ_API_KEY=zz-new-env-groq-5555

missing=0

# An upgraded brain is asked to accept the terms of use (1.0.4) before it is
# used: the API refuses until then, and opens once they are accepted.
refused="$(curl -s -m 5 -o /dev/null -w '%{http_code}' "http://127.0.0.1:$PORT/api/todos")"
terms_version="$(curl -s -m 5 "http://127.0.0.1:$PORT/api/terms" | python3 -c 'import json, sys; print(json.load(sys.stdin)["version"])')"
if [ -n "$old_terms" ] && [ "$old_terms" = "$terms_version" ]; then
    # The same terms were accepted in the older release: not asked again.
    if [ "$refused" = 200 ]; then
        echo "  ok    the terms accepted in $OLD are still accepted"
    else
        echo "  FAIL  the upgraded brain answered $refused although its terms were accepted in $OLD"
        missing=$((missing + 1))
    fi
else
    if [ "$refused" = 403 ] && curl -s -m 5 "http://127.0.0.1:$PORT/api/todos" | grep -q '"terms":"not accepted"'; then
        echo "  ok    the upgraded brain asks for the terms of use before it is used"
    else
        echo "  FAIL  the upgraded brain answered $refused before its terms were accepted"
        missing=$((missing + 1))
    fi
    curl -fs -m 5 -X POST -H 'Content-Type: application/json' -d "{\"version\":$terms_version,\"language\":\"en\"}" \
        "http://127.0.0.1:$PORT/api/terms" > /dev/null || { echo "  FAIL  accepting the terms"; missing=$((missing + 1)); }
fi

curl -fs -m 5 -X POST -H 'Content-Type: application/json' -d '{"provider":"openrouter","model":"zz-new-model"}' \
    "http://127.0.0.1:$PORT/api/providers/connect" > /dev/null || { echo "  FAIL  saving a model"; missing=$((missing + 1)); }

# After a save by this tree too (the model above): what may leave is what the
# older release had, in what the program says and in the file it reads.
new_privacy="$(privacy_of)"
kept_privacy="$(grep '^BRAIN_PRIVACY=' "$WORK/DATA/brain.conf" | tail -1 | cut -d= -f2)"
if [ "$new_privacy" = "$old_privacy" ] && [ "$kept_privacy" = "$old_privacy" ] && grep -q '^BRAIN_PRIVATE_BY_DEFAULT=1' "$WORK/DATA/brain.conf"; then
    echo "  ok    what may leave is as $OLD had it ($old_privacy)"
else
    echo "  FAIL  $OLD had privacy '$old_privacy'; this tree says '$new_privacy' and its file '$kept_privacy'"
    missing=$((missing + 1))
fi

# Mail drafts are read only in the assistant's own window since 1.6.0, so a
# program on this computer (this script) is refused them by name; that the
# seeded draft is there is read through the store further down ("mail
# drafts: 1").
if curl -s -m 5 "http://127.0.0.1:$PORT/api/mail/drafts" | grep -q '"desk":"not the window"'; then
    echo "  ok    /api/mail/drafts is the window's own to read"
else
    echo "  FAIL  /api/mail/drafts was not refused to a program that is not the window"
    missing=$((missing + 1))
fi

for route in conversations conversations/1 todos study research care books goals deeds; do
    if ! curl -s -m 5 "http://127.0.0.1:$PORT/api/$route" | grep -q ZZUPGRADEMARK; then
        echo "  FAIL  /api/$route does not show the seeded record"
        missing=$((missing + 1))
    else
        echo "  ok    /api/$route"
    fi
done

voice_state="$(curl -s -m 10 "http://127.0.0.1:$PORT/api/parts" | python3 -c '
import json, sys
data = json.load(sys.stdin)
parts = data if isinstance(data, list) else data.get("parts", [])
print(next((p.get("state", "") for p in parts if p.get("name") == "Voice (speaking)"), "absent"))
' 2>/dev/null || echo unreadable)"
if [ "$voice_state" = outdated ]; then
    echo "  ok    the voice 0.13 installed is out of date, with Update"
else
    echo "  FAIL  the voice part is '$voice_state', want outdated"
    missing=$((missing + 1))
fi
speaker_state="$(curl -s -m 10 "http://127.0.0.1:$PORT/api/voiceprint" | python3 -c '
import json, sys
data = json.load(sys.stdin)
data = data.get("data", data)
print("withdrawn" if data.get("withdrawn") is True and data.get("only_me") is False else json.dumps(data))
' 2>/dev/null || echo unreadable)"
if [ "$speaker_state" = withdrawn ]; then
    echo "  ok    answer only me is withdrawn and off"
else
    echo "  FAIL  the voiceprint state is $speaker_state, want withdrawn and off"
    missing=$((missing + 1))
fi
if [ "$(ls "$SPEAKER" | wc -l)" -ne 3 ] || ! grep -qx stand-in "$SPEAKER/libonnxruntime.so"; then
    echo "  FAIL  the speaker model folder changed: $(ls "$SPEAKER" | tr '\n' ' ')"
    missing=$((missing + 1))
fi
if [ "$(ls "$VOICES" | wc -l)" -ne 6 ]; then
    echo "  FAIL  something was fetched with looking online off: $(ls "$VOICES" | tr '\n' ' ')"
    missing=$((missing + 1))
fi
# 1.5.0: the groups of tools the older brain had used stay switched on (the
# seed left a VAT month done and a click asked for; from 1.5.0 on, the two
# its settings file had on), the rest are off, and a program that is not the
# window cannot switch one on. 67 tools: the 58 offered by default since
# 2.0.0 and the nine of those two groups.
groups_on="$(curl -s -m 5 "http://127.0.0.1:$PORT/api/extras" | python3 -c '
import json, sys
data = json.load(sys.stdin)
data = data.get("data", data)
print(",".join(sorted(g["id"] for g in data["groups"] if g["on"])), data["offered"])
' 2>/dev/null || echo unreadable)"
if [ "$groups_on" = "books,computer 67" ]; then
    echo "  ok    the groups of tools used before stay on (books, computer), 67 tools offered"
else
    echo "  FAIL  groups on and tools offered: '$groups_on', want 'books,computer 67'"
    missing=$((missing + 1))
fi
if curl -s -m 5 -X POST -H 'Content-Type: application/json' -d '{"id":"admin","on":true}' \
    "http://127.0.0.1:$PORT/api/extras" | grep -q 'not the window'; then
    echo "  ok    a program that is not the window cannot switch a group on"
else
    echo "  FAIL  /api/extras was not refused without the window's key"
    missing=$((missing + 1))
fi
if curl -s -m 5 "http://127.0.0.1:$PORT/api/upkeep/use" | grep -q '"total":0'; then
    echo "  ok    the count of calls starts empty"
else
    echo "  FAIL  /api/upkeep/use: $(curl -s -m 5 "http://127.0.0.1:$PORT/api/upkeep/use" | head -c 200)"
    missing=$((missing + 1))
fi
# 2.0.0: an upgraded brain is in no office. Business adds nothing to it:
# no office, no office file in the brain, nothing of it applies.
business="$(curl -s -m 5 "http://127.0.0.1:$PORT/api/business" | python3 -c '
import json, sys
data = json.load(sys.stdin)
data = data.get("data", data)
print(data["state"], data["applies"])
' 2>/dev/null || echo unreadable)"
if [ "$business" = "none False" ] && [ -z "$(find "$WORK/DATA" -name office.json 2>/dev/null)" ]; then
    echo "  ok    the upgraded brain is in no office and has no office file"
else
    echo "  FAIL  /api/business says '$business'; office files: $(find "$WORK/DATA" -name office.json 2>/dev/null | tr '\n' ' ')"
    missing=$((missing + 1))
fi
stop

if grep -qx 'BRAIN_EXTRAS=books,computer' "$WORK/DATA/brain.conf"; then
    echo "  ok    the settings file keeps the groups that stayed on"
else
    echo "  FAIL  the settings file says $(grep '^BRAIN_EXTRAS=' "$WORK/DATA/brain.conf")"
    missing=$((missing + 1))
fi

if grep -qx 'BRAIN_VOICE=robot' "$WORK/DATA/brain.conf"; then
    echo "  ok    a voice 0.13 installed became the robot"
else
    echo "  FAIL  the voice setting is $(grep '^BRAIN_VOICE=' "$WORK/DATA/brain.conf")"
    missing=$((missing + 1))
fi

if grep -qx 'BRAIN_ONLY_ME=0' "$WORK/DATA/brain.conf"; then
    echo "  ok    answer only me, on in the older release, is switched off"
else
    echo "  FAIL  the setting is $(grep '^BRAIN_ONLY_ME=' "$WORK/DATA/brain.conf"), want BRAIN_ONLY_ME=0"
    missing=$((missing + 1))
fi

echo "→ reading every record back"
run_env UPGRADE_FROM="$OLD" "$WORK/bin/verify"

[ "$missing" -eq 0 ] || { echo "$missing routes failed"; exit 1; }

echo "→ upgrade from $OLD: OK (scratch kept in $WORK)"
