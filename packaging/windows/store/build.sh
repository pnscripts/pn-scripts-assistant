#!/usr/bin/env bash
# build.sh <version> <released windows zip> <out folder> [IdentityName] [Publisher]
#
# Packs the released Windows files, byte for byte, for the Microsoft Store.
# The last two are what Partner Center shows under Product identity; without
# them the package holds a stand-in identity, good for checking and refused by
# Partner Center. It is not signed: the Store signs what it publishes.
#
# The tool is makemsix (MAKEMSIX=<its folder>, Linux) or the Windows SDK's
# makeappx (MAKEAPPX=<makeappx.exe>, in Git Bash).
set -euo pipefail

if [ $# -lt 3 ]; then sed -n '2,11p' "$0"; exit 2; fi

version=$1 zip=$2 out=$3
name=${4:-PNScripts.PNScriptsAssistant} publisher=${5:-CN=PN Scripts}
here=$(cd "$(dirname "$0")" && pwd)

[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "the version must be three numbers: $version" >&2; exit 2; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/unzip" "$work/pkg/Assets" "$out"

if command -v unzip > /dev/null; then
    unzip -q "$zip" -d "$work/unzip"
else
    # Git Bash has none; Windows' own tar reads a zip.
    "$(cygpath "$SYSTEMROOT")/System32/tar.exe" -xf "$(cygpath -w "$zip")" -C "$(cygpath -w "$work/unzip")"
fi
exe=$(find "$work/unzip" -name pn-scripts-assistant.exe)
test -f "$exe"

cp -r "$(dirname "$exe")"/. "$work/pkg/"
cp "$here"/assets/*.png "$work/pkg/Assets/"

# PORTABLE would keep the brain beside the program, in a folder the Store
# keeps read only; README.txt speaks of the zip and of SmartScreen.
rm -f "$work/pkg/PORTABLE" "$work/pkg/README.txt"

# The two values are put in as text, whatever characters they hold.
manifest=$(<"$here/AppxManifest.xml")
xml() { local s=${1//&/&amp;}; s=${s//</&lt;}; printf '%s' "${s//\"/&quot;}"; }
shopt -u patsub_replacement 2>/dev/null || true
manifest=${manifest//@IDENTITY_NAME@/$(xml "$name")}
manifest=${manifest//@PUBLISHER@/$(xml "$publisher")}
manifest=${manifest//@VERSION@/$version}
printf '%s\n' "$manifest" > "$work/pkg/AppxManifest.xml"

package="$(cd "$out" && pwd)/pn-scripts-assistant-$version.0-x64.msix"
rm -f "$package"

if [ -n "${MAKEAPPX:-}" ]; then
    MSYS2_ARG_CONV_EXCL='/d;/p;/o' "$MAKEAPPX" pack /o /d "$(cygpath -w "$work/pkg")" /p "$(cygpath -w "$package")" > "$work/said" || { cat "$work/said" >&2; exit 1; }
else
    : "${MAKEMSIX:?the folder of makemsix, or MAKEAPPX}"
    export LD_LIBRARY_PATH="$MAKEMSIX/lib"
    "$MAKEMSIX/bin/makemsix" pack -d "$work/pkg" -p "$package" > "$work/said" 2>&1 || { cat "$work/said" >&2; exit 1; }

    # What went in is what comes out.
    mkdir "$work/back"
    "$MAKEMSIX/bin/makemsix" unpack -p "$package" -d "$work/back" -ac -ss > /dev/null
    (cd "$work/pkg" && find . -type f -print0) | while IFS= read -r -d '' f; do cmp "$work/pkg/$f" "$work/back/$f"; done
fi

echo "$package"
echo "$(stat -c %s "$package") bytes, sha256 $(sha256sum "$package" | cut -d' ' -f1), identity $name / $publisher"
