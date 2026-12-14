#!/usr/bin/env bash
# The tests leave the account they run under as it was.
#
#   scripts/account-untouched.sh before <file>   write down what is there
#   scripts/account-untouched.sh after  <file>   fail if anything is new or changed
#
# On 08.12.2026 a run of the tests overwrote the file in which the owner's
# computer remembers where his brain is. Package account now moves every
# test binary away from the account before its first test, and its own
# tests hold that; this is the same promise checked from outside, on the
# machine CI runs on: the program's settings and data folders, the places
# it installs things for one person, and the settings files of the other
# programs it can write to, listed before the tests and again after.
#
# Runs in bash on Linux, macOS and Windows (Git Bash).
set -euo pipefail

what=${1:-}; file=${2:-}
[ -n "$what" ] && [ -n "$file" ] || { echo "usage: $0 before|after <file>" >&2; exit 2; }

home=${HOME:-${USERPROFILE:-}}
config=${XDG_CONFIG_HOME:-$home/.config}
data=${XDG_DATA_HOME:-$home/.local/share}
state=${XDG_STATE_HOME:-$home/.local/state}
cache=${XDG_CACHE_HOME:-$home/.cache}

places=()
for name in pn-scripts-assistant pn-brain; do
    places+=("$config/$name" "$data/$name" "$state/$name" "$cache/$name"
        "$home/Library/Application Support/$name" "$home/Library/Caches/$name")
    [ -n "${APPDATA:-}" ] && places+=("$APPDATA/$name")
    [ -n "${LOCALAPPDATA:-}" ] && places+=("$LOCALAPPDATA/$name")
done

# Where it installs for one person, and what it writes of other programs.
places+=(
    "$config/systemd/user" "$config/autostart" "$config/pipewire" "$data/applications" "$home/.local/bin"
    "$home/.claude.json" "$home/.claude/settings.json" "$home/.cursor/mcp.json" "$home/.codex/config.toml"
    "$config/Claude/claude_desktop_config.json" "$home/Library/Application Support/Claude/claude_desktop_config.json"
)
[ -n "${APPDATA:-}" ] && places+=("$APPDATA/Claude/claude_desktop_config.json" "$APPDATA/Microsoft/Windows/Start Menu/Programs/PN Scripts Assistant.lnk")

listing() {
    for place in "${places[@]}"; do
        [ -e "$place" ] || continue
        # Each thing with its kind, size and when it last changed. A folder's
        # time moves when something is made or removed in it, so a file
        # written and taken away again shows too.
        find "$place" -printf '%p\t%y\t%s\t%T@\n' 2>/dev/null || find "$place" -exec ls -ld --time-style=full-iso {} +
    done | LC_ALL=C sort
}

case "$what" in
before)
    listing > "$file"
    echo "The account before the tests: $(wc -l < "$file" | tr -d ' ') things written down."
    ;;
after)
    [ -f "$file" ] || { echo "$file was never written: run '$0 before $file' first" >&2; exit 2; }
    listing > "$file.after"
    if ! diff -u "$file" "$file.after" > "$file.diff"; then
        echo "The tests changed the account they ran under:" >&2
        cat "$file.diff" >&2
        echo >&2
        echo "A test binary must never reach the real account: see clients/internal/account." >&2
        exit 1
    fi
    echo "The account is as it was before the tests ($(wc -l < "$file" | tr -d ' ') things)."
    ;;
*)
    echo "usage: $0 before|after <file>" >&2; exit 2
    ;;
esac
