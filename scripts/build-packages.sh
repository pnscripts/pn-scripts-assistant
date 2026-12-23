#!/usr/bin/env bash
#
# Builds the thing somebody downloads, for each system they might be on.
#
#   Ubuntu / Debian   a .deb, so it installs and updates like anything else
#   macOS             a .app bundle, so it is dragged to Applications
#   Windows           a folder with the .exe, so it runs from anywhere
#
# One script rather than three, because the differences between these are
# almost entirely in the wrapping: the same Go binary is inside all of them.
# Keeping them together is what stops one of them quietly rotting — a packaging
# script nobody runs is a packaging script that has already broken.
#
# What deliberately stays outside every package: Ollama and the language model.
# Ollama has its own installer and update cycle, and the model is several
# gigabytes that most people will either already have or will want to choose
# for themselves. Bundling either would double the download and go stale
# immediately, so setup checks for them on first run and says what is missing.
set -euo pipefail

# The permissions everything this script creates gets.
#
# Not a tidiness rule — a reproducibility one, and it was found the hard way.
# A package built in CI and a package built on the maintainer's desktop, from
# one commit and with the same toolchain, still differed. Every file inside
# them was byte-identical and so was the control archive. The whole difference
# was one line of the file listing:
#
#     drwxrwxr-x  ./     built here, with a umask of 002
#     drwxr-xr-x  ./     built on the runner, with a umask of 022
#
# The staging root is created by mkdir, mkdir obeys the umask, and dpkg-deb
# records what it finds. So the package carried the personal shell setting of
# whoever built it. Fixed here rather than by chmod-ing the one directory,
# because the next thing this script creates would have the same problem.
umask 022

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$ROOT/build/packages"
# ---------------------------------------------------------------------------
# What to call this build
# ---------------------------------------------------------------------------
#
# A tag when there is one, and something derived when there is not. It cannot
# simply be the commit hash: dpkg refuses a version that does not begin with a
# digit, and more importantly a hash does not sort — so "upgrade" and
# "downgrade" become meaningless to the package manager and it will happily
# install an older build over a newer one.
#
# The date sorts, and the hash after it says exactly which build it was.
# Which version this is, from the one place that says so.
#
# The VERSION file at the top of the repository. It used to be three places
# that disagreed: a number hard-coded here, a commit hash the program reported
# about itself, and nothing at all in the desktop entry.
#
# A build that is not exactly a release says so in the version rather than
# pretending: 0.1.0 at the tag, 0.1.0~git20260923.e9b80e0 anywhere else. The
# tilde sorts *before* the plain number in dpkg's ordering, which is the right
# way round — a build from the middle of the work is older than the release it
# is working towards.
released_version() {
    local declared
    declared="$(tr -d " \t\n\r" < "$ROOT/VERSION" 2>/dev/null)"

    printf '%s' "${declared:-0.0.0}"
}

derive_version() {
    if [ -n "${VERSION:-}" ]; then
        printf '%s' "${VERSION#v}"

        return
    fi

    local declared tag
    declared="$(released_version)"
    tag="$(git -C "$ROOT" describe --tags --exact-match 2>/dev/null || true)"

    if [ "${tag#v}" = "$declared" ] && [ -n "$tag" ]; then
        printf '%s' "$declared"

        return
    fi

    # The time, not only the day, and the hash last.
    #
    # dpkg compares a version in runs of digits and letters: 20260923.983e04f
    # against 20260923.91b8207 comes down to 983 against 91, and the newer
    # build loses. Found by installing one over the other — apt refused it as
    # a downgrade. A commit hash cannot order anything; the second it was
    # committed can, so that is what carries the ordering and the hash is left
    # as the label it always was.
    local when hash
    when="$(git -C "$ROOT" log -1 --format=%cd --date=format:%Y%m%d%H%M%S 2>/dev/null || date -u +%Y%m%d%H%M%S)"
    hash="$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)"

    printf '%s~git%s.%s' "$declared" "$when" "$hash"
}

# What the program says when it is asked which copy it is. Empty parts are
# left empty rather than guessed at; see internal/brain/release.
version_stamp() {
    local pkg="pn-scripts-assistant/internal/brain/release"
    local hash when

    hash="$(git -C "$ROOT" rev-parse HEAD 2>/dev/null || true)"
    when="$(git -C "$ROOT" log -1 --format=%cd --date=format:%Y-%m-%d 2>/dev/null || date +%Y-%m-%d)"

    printf -- "-X %s.Version=%s -X %s.Mark=PNSA-RELEASE[%s] -X %s.Commit=%s -X %s.Built=%s" \
        "$pkg" "$VERSION" "$pkg" "$VERSION" "$pkg" "$hash" "$pkg" "$when"
}

VERSION="$(derive_version)"

# When this build says it happened: the commit's own date, never now.
#
# Reproducibility is the point. A package built twice from one commit should be
# the same package, and it was not: the changelog carried `date -R` — the
# moment the script ran — and dpkg-deb wrote each file's mtime, which is
# whenever the staging directory happened to be created. Two builds of one
# commit therefore had two different checksums, which makes "check what you
# downloaded is what was built" a much weaker statement than it sounds.
#
# SOURCE_DATE_EPOCH is the convention for this and dpkg-deb honours it: it
# clamps every timestamp it writes to that second. Everything else that records
# a time reads it too. Falling back to now when there is no git, because a
# build from a tarball still has to work — it is simply not reproducible, which
# is true of anything built outside the repository.
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-$(git -C "$ROOT" log -1 --format=%ct 2>/dev/null || date -u +%s)}"

log()  { printf '\033[36m→\033[0m %s\n' "$1"; }
warn() { printf '\033[33m!\033[0m %s\n' "$1"; }
die()  { printf '\033[31m✗\033[0m %s\n' "$1" >&2; exit 1; }

want="${1:-all}"

# Asked what it would call this build, without building it. The Makefile and
# CI both need the answer, and working it out twice is how two names for one
# build happen.
if [ "$want" = "--print-version" ]; then
    printf '%s\n' "$VERSION"

    exit 0
fi

# The version stamp for -ldflags, for builds made outside this script.
#
# release.yml builds the plain binaries (the standalone Linux program, the CLI
# and doctor) with lines of its own, and 1.0.0 shipped the Linux one without
# the stamp: it said "built from source" and never offered an update. Those
# lines take the stamp from here now, so there is one place that makes it;
# scripts/release-versions-test.sh keeps it that way.
if [ "$want" = "--print-ldflags" ]; then
    printf '%s\n' "$(version_stamp)"

    exit 0
fi

mkdir -p "$OUT"

# Each target clears its own files, and nothing clears the folder.
#
# It used to be `rm -rf "$OUT"` at the top, which is right for a machine that
# builds everything at once and wrong for the one that does not: asking for
# just the Windows download deleted the .deb that had been built, checked with
# lintian and summed ten minutes earlier. Silently, with an empty folder as
# the only evidence — and it is exactly the sequence somebody follows on the
# evening of a release.
clear_old() {
    local pattern

    for pattern in "$@"; do
        # Unquoted on purpose so the glob expands; rm -f says nothing when a
        # pattern matches nothing, which is the usual case on a clean machine.
        # shellcheck disable=SC2086
        rm -f "$OUT"/$pattern
    done
}

# ---------------------------------------------------------------------------
# Ubuntu and Debian
# ---------------------------------------------------------------------------
#
# Built with cgo so the native window is real. That is the one package where
# the window exists, and a .deb can declare the libraries it needs rather than
# discovering them missing at runtime — which is the entire advantage of using
# the system's own package manager, so it is worth using properly.
# The two files Debian policy asks every package to carry.
#
# Neither is decoration. copyright is required — §12.5 — and a package without
# one cannot go anywhere that checks; the changelog is what somebody reads to
# find out what they just installed, and apt shows it. Both belong in
# /usr/share/doc/<package>, and the changelog is gzipped because policy says so
# and because lintian says so twice.
deb_documents() {
    local stage="$1" doc="$1/usr/share/doc/pn-scripts-assistant"

    mkdir -p "$doc"

    cat > "$doc/copyright" <<'COPYRIGHT'
Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/
Upstream-Name: pn-scripts-assistant
Source: https://github.com/pnscripts/pn-scripts-assistant

Files: *
Copyright: 2026 ПН СКРИПТС ЕООД (PN Scripts)
License: MIT

Files: clients/internal/business/*
Copyright: 2026 ПН СКРИПТС ЕООД (PN SCRIPTS EOOD)
License: Elastic-2.0

License: MIT
 Permission is hereby granted, free of charge, to any person obtaining a copy
 of this software and associated documentation files (the "Software"), to deal
 in the Software without restriction, including without limitation the rights
 to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
 copies of the Software, and to permit persons to whom the Software is
 furnished to do so, subject to the following conditions:
 .
 The above copyright notice and this permission notice shall be included in
 all copies or substantial portions of the Software.
 .
 THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
 IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
 FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
 AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
 LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
 OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
 THE SOFTWARE.

License: Elastic-2.0
 PN Scripts Assistant, Business edition
 .
 Copyright (c) 2026 ПН СКРИПТС ЕООД (PN SCRIPTS EOOD), Bulgaria.
 SPDX-License-Identifier: Elastic-2.0
 .
 Licensor: PN SCRIPTS EOOD (ПН СКРИПТС ЕООД), Bulgaria.
 Contact: office@pnscripts.com
 .
 The software these terms apply to is the folder clients/internal/business of
 the repository https://github.com/pnscripts/pn-scripts-assistant and
 everything in it. It is licensed under the Elastic License 2.0, whose text
 follows below unchanged. The licensor named in that text is PN SCRIPTS EOOD.
 .
 This folder is NOT under the MIT licence of the rest of the repository. The
 rest of the repository stays under the MIT licence (the file LICENSE at its
 top) and nothing here restricts it.
 .
 In short, and the terms below decide:
 .
 - You may read this code, build it, audit it and test it.
 - The Business functions (an office, its shared library, office rules,
   approval rules and the audit log) work with a Business licence key from
   PN Scripts, issued to a company under a written contract against an
   invoice. You may not move, change, disable or circumvent the licence key
   check, and you may not remove or obscure any function it protects.
 - You may not provide the software to others as a hosted or managed service.
 - For a key, an offer or anything about these terms, write to
   office@pnscripts.com.
 .
 --------------------------------------------------------------------------------
 .
 Elastic License 2.0
 .
 URL: https://www.elastic.co/licensing/elastic-license
 .
 ## Acceptance
 .
 By using the software, you agree to all of the terms and conditions below.
 .
 ## Copyright License
 .
 The licensor grants you a non-exclusive, royalty-free, worldwide,
 non-sublicensable, non-transferable license to use, copy, distribute, make
 available, and prepare derivative works of the software, in each case subject to
 the limitations and conditions below.
 .
 ## Limitations
 .
 You may not provide the software to third parties as a hosted or managed
 service, where the service provides users with access to any substantial set of
 the features or functionality of the software.
 .
 You may not move, change, disable, or circumvent the license key functionality
 in the software, and you may not remove or obscure any functionality in the
 software that is protected by the license key.
 .
 You may not alter, remove, or obscure any licensing, copyright, or other notices
 of the licensor in the software. Any use of the licensor’s trademarks is subject
 to applicable law.
 .
 ## Patents
 .
 The licensor grants you a license, under any patent claims the licensor can
 license, or becomes able to license, to make, have made, use, sell, offer for
 sale, import and have imported the software, in each case subject to the
 limitations and conditions in this license. This license does not cover any
 patent claims that you cause to be infringed by modifications or additions to
 the software. If you or your company make any written claim that the software
 infringes or contributes to infringement of any patent, your patent license for
 the software granted under these terms ends immediately. If your company makes
 such a claim, your patent license ends immediately for work on behalf of your
 company.
 .
 ## Notices
 .
 You must ensure that anyone who gets a copy of any part of the software from you
 also gets a copy of these terms.
 .
 If you modify the software, you must include in any modified copies of the
 software prominent notices stating that you have modified the software.
 .
 ## No Other Rights
 .
 These terms do not imply any licenses other than those expressly granted in
 these terms.
 .
 ## Termination
 .
 If you use the software in violation of these terms, such use is not licensed,
 and your licenses will automatically terminate. If the licensor provides you
 with a notice of your violation, and you cease all violation of this license no
 later than 30 days after you receive that notice, your licenses will be
 reinstated retroactively. However, if you violate these terms after such
 reinstatement, any additional violation of these terms will cause your licenses
 to terminate automatically and permanently.
 .
 ## No Liability
 .
 *As far as the law allows, the software comes as is, without any warranty or
 condition, and the licensor will not be liable to you for any damages arising
 out of these terms or the use or nature of the software, under any kind of
 legal claim.*
 .
 ## Definitions
 .
 The **licensor** is the entity offering these terms, and the **software** is the
 software the licensor makes available under these terms, including any portion
 of it.
 .
 **you** refers to the individual or entity agreeing to these terms.
 .
 **your company** is any legal entity, sole proprietorship, or other kind of
 organization that you work for, plus all organizations that have control over,
 are under the control of, or are under common control with that
 organization. **control** means ownership of substantially all the assets of an
 entity, or the power to direct its management and policies by vote, contract, or
 otherwise. Control can be direct or indirect.
 .
 **your licenses** are all the licenses granted to you for the software under
 these terms.
 .
 **use** means anything you do with the software requiring one of your licenses.
 .
 **trademark** means trademarks, service marks, and similar rights.
COPYRIGHT

    cat > "$doc/changelog" <<CHANGELOG
pn-scripts-assistant ($VERSION) unstable; urgency=medium

  * Built from $( git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo "an unknown revision" ).
  * The release notes for this build are in the repository, under docs/.

 -- PN Scripts <office@pnscripts.com>  $(date -R -u -d "@$SOURCE_DATE_EPOCH" 2>/dev/null || date -R)
CHANGELOG

    # -n so the name and timestamp are not written into the gzip header, which
    # is one of the things that would otherwise make two builds of the same
    # source differ. See the release script.
    gzip -9n -f "$doc/changelog"

    chmod 644 "$doc/copyright" "$doc/changelog.gz"
}

build_deb() {
    # The old package and the checksums that describe it, which would otherwise
    # go on describing a file that is no longer here.
    clear_old 'pn-scripts-assistant_*.deb' 'SHA256SUMS'

    command -v dpkg-deb >/dev/null || { warn "dpkg-deb missing; skipping the .deb"; return; }

    local stage="$ROOT/build/deb/pn-scripts-assistant_${VERSION}_amd64"

    log "Ubuntu/Debian package $VERSION"

    if ! pkg-config --exists gtk+-3.0 webkit2gtk-4.1 2>/dev/null; then
        warn "libwebkit2gtk-4.1-dev and libgtk-3-dev are missing."
        warn "The .deb would have no native window. Install them and run again:"
        warn "  sudo apt install libwebkit2gtk-4.1-dev libgtk-3-dev"

        return
    fi

    rm -rf "$stage"
    mkdir -p "$stage/DEBIAN" "$stage/usr/bin" "$stage/usr/share/applications"

    # Every size it is drawn at, 16 for the smallest menus (desktop.Sizes).
    for size in 16 24 32 48 64 128 256 512; do
        mkdir -p "$stage/usr/share/icons/hicolor/${size}x${size}/apps"

        local icon="$ROOT/clients/internal/brain/desktop/icons/pn-scripts-assistant-${size}.png"

        [ -f "$icon" ] && install -m 644 "$icon" \
            "$stage/usr/share/icons/hicolor/${size}x${size}/apps/pn-scripts-assistant.png"
    done

    # -buildmode=pie so the program is laid out somewhere different on every
    # run, which is what every other program Ubuntu ships does and the one
    # hardening measure that costs nothing to turn on.
    CGO_ENABLED=1 go build -C "$ROOT/clients" -trimpath -buildmode=pie -ldflags="-s -w $(version_stamp)" \
        -o "$stage/usr/bin/pn-scripts-assistant" ./cmd/pn-scripts-assistant || die "build failed"

    chmod 755 "$stage/usr/bin/pn-scripts-assistant"

    # What it actually links against, asked of the system rather than
    # remembered by hand.
    #
    # The list was written out once and would have been wrong the first time
    # anything changed — a program that links about sixty libraries
    # transitively cannot have its dependencies maintained by memory.
    # dpkg-shlibdeps reads the binary and names the packages that own the
    # libraries it needs; the hand-written pair stays as the fallback for a
    # machine without it, and both are recorded so the difference is visible.
    local depends="libwebkit2gtk-4.1-0, libgtk-3-0t64 | libgtk-3-0"

    if command -v dpkg-shlibdeps >/dev/null; then
        local computed
        computed="$(cd "$stage" && mkdir -p debian && : > debian/control &&
            dpkg-shlibdeps -O --ignore-missing-info "usr/bin/pn-scripts-assistant" 2>/dev/null |
            sed 's/^shlibs:Depends=//')"

        rm -rf "$stage/debian"

        if [ -n "$computed" ]; then
            depends="$computed"
            log "  dependencies computed from the binary"
        else
            warn "dpkg-shlibdeps said nothing; keeping the written-out dependencies"
        fi
    fi

    # Depends rather than Recommends for the window libraries: without them the
    # program runs but cannot open its own window, and somebody who installed a
    # desktop application has not asked for a thing that only serves a port.
    cat > "$stage/DEBIAN/control" <<CONTROL
Package: pn-scripts-assistant
Version: $VERSION
Section: utils
Priority: optional
Architecture: amd64
Depends: $depends
Recommends: xdotool, espeak-ng
Maintainer: PN Scripts <office@pnscripts.com>
Homepage: https://github.com/pnscripts/pn-scripts-assistant
Installed-Size: $(du -sk "$stage" | cut -f1)
Description: Private assistant that runs entirely on this machine
 PN Scripts Assistant is a personal, self-learning assistant. It keeps
 everything it learns in one folder on your own computer, runs its language
 model locally, and by default sends nothing anywhere.
 .
 Ollama and a language model are not included: setup checks for them on first
 run and installs them for you.
CONTROL

    cat > "$stage/usr/share/applications/pn-scripts-assistant.desktop" <<'DESKTOP'
[Desktop Entry]
Type=Application
Version=1.0
Name=PN Scripts Assistant
GenericName=AI Assistant
Comment=A private assistant that runs entirely on this machine
Exec=pn-scripts-assistant
Icon=pn-scripts-assistant
Terminal=false
Categories=Utility;
Keywords=assistant;brain;voice;memory;
StartupNotify=true
StartupWMClass=pn-scripts-assistant
Actions=setup;

[Desktop Action setup]
Name=Set up again
Exec=pn-scripts-assistant setup
DESKTOP

    # 0644, not whatever the umask left: a desktop entry is read by the
    # desktop for every user on the machine, and group-writable is a finding
    # in every checker there is.
    chmod 644 "$stage/usr/share/applications/pn-scripts-assistant.desktop"

    if command -v desktop-file-validate >/dev/null; then
        desktop-file-validate "$stage/usr/share/applications/pn-scripts-assistant.desktop" \
            || die "the desktop entry is not valid"
    fi

    deb_documents "$stage"

    mkdir -p "$stage/usr/share/man/man1"
    gzip -9nc "$ROOT/packaging/pn-scripts-assistant.1" \
        > "$stage/usr/share/man/man1/pn-scripts-assistant.1.gz"
    chmod 644 "$stage/usr/share/man/man1/pn-scripts-assistant.1.gz"

    # Updates through apt: the repository and its key, as one deb822 file.
    #
    # The same arrangement Chrome and VS Code use, so somebody who installed
    # the .deb once gets every later version from Software Updater with
    # everything else, instead of having to remember to come back. A conffile:
    # a person who deletes it has said "no updates", and dpkg respects that on
    # every upgrade; `apt purge` takes it away with the package.
    mkdir -p "$stage/etc/apt/sources.list.d"
    install -m 644 "$ROOT/packaging/apt/pn-scripts-assistant.sources" \
        "$stage/etc/apt/sources.list.d/pn-scripts-assistant.sources"
    printf '%s\n' /etc/apt/sources.list.d/pn-scripts-assistant.sources > "$stage/DEBIAN/conffiles"
    chmod 644 "$stage/DEBIAN/conffiles"

    # lintian calls a package that installs an apt source an error, and for a
    # package in Debian's own archive it is one: the archive is the source.
    # This package is published outside it, and its own repository is the only
    # way its users are told about a new version — the reason Chrome, VS Code
    # and Signal do the same. Said once, here, with the reason beside it.
    mkdir -p "$stage/usr/share/lintian/overrides"
    printf '%s\n' \
        '# Third-party package: its own repository is how its users get updates.' \
        'pn-scripts-assistant: package-installs-apt-sources [etc/apt/sources.list.d/pn-scripts-assistant.sources]' \
        > "$stage/usr/share/lintian/overrides/pn-scripts-assistant"
    chmod 644 "$stage/usr/share/lintian/overrides/pn-scripts-assistant"

    # The umask on this machine leaves directories group-writable, and what
    # the archive carries is what lands on somebody else's machine.
    find "$stage/usr" "$stage/etc" -type d -exec chmod 755 {} +

    # md5sums, so dpkg can say afterwards which installed file has been
    # changed. Every package built by the usual tools has one; this was built
    # by hand and did not.
    ( cd "$stage" && find usr -type f -print0 | sort -z |
        xargs -0 md5sum > DEBIAN/md5sums ) 2>/dev/null || true

    fakeroot dpkg-deb --build "$stage" "$OUT/pn-scripts-assistant_${VERSION}_amd64.deb" >/dev/null \
        || die "dpkg-deb failed"

    log "  $OUT/pn-scripts-assistant_${VERSION}_amd64.deb"

    if command -v lintian >/dev/null; then
        log "  lintian:"
        lintian --tag-display-limit 0 "$OUT/pn-scripts-assistant_${VERSION}_amd64.deb" 2>&1 |
            sed 's/^/    /' || true
    else
        warn "  lintian is not installed; the package was not checked"
    fi
}

# ---------------------------------------------------------------------------
# What goes in the box beside the program
# ---------------------------------------------------------------------------
#
# Neither the macOS bundle nor the Windows executable is signed, and both
# systems react to that with a dialog that reads like a virus warning. Somebody
# meeting it with no explanation reasonably concludes the download is unsafe
# and deletes it, so the explanation ships in the package rather than living on
# a website they would have to find.
prepare_notes() {
    mkdir -p "$ROOT/build/macos" "$ROOT/build/windows"

    cat > "$ROOT/build/macos/README.txt" <<'MACNOTE'
PN Scripts Assistant for macOS
==================

Open the .dmg and drag "PN Scripts Assistant.app" onto the Applications
shortcut beside it, then open it from Applications.

The .tar.gz beside it holds the same app for anybody who would rather not
mount a disk image: unpack it and move the app into Applications yourself.

The first time, macOS will refuse
---------------------------------
It will say the app "cannot be opened because it is from an unidentified
developer". That is not a fault and not a warning about this program in
particular: it means the app has not been signed with an Apple Developer
certificate, which costs money and identifies a company.

To open it anyway: right-click (or Control-click) the app and choose Open,
then Open again in the dialog. You only do this once.

What happens when it starts
---------------------------
PN Scripts Assistant checks what your machine has and opens setup in your browser. It
will ask you to install Ollama, which it cannot install for you on macOS.
Get it from https://ollama.com/download, then continue. Everything after
that, including the language model, it does itself.

There is no separate window on macOS yet. PN Scripts Assistant runs and shows its
interface in your browser.

Where your data goes
--------------------
Everything it learns lives in one folder, and setup lets you choose which.
Nothing is sent anywhere unless you turn that on. The language models are
kept by Ollama in ~/.ollama/models, which is separate from that folder.
MACNOTE

    cat > "$ROOT/build/windows/README.txt" <<'WINNOTE'
PN Scripts Assistant for Windows
====================

There are two downloads and they hold the same program.

  ...-windows-setup.exe   the installer. It puts the program in your own
                          account, adds it to the Start menu, asks for no
                          administrator password, and can remove itself
                          again from Settings.

  ...-windows-amd64.zip   this folder, the portable copy. Put it anywhere
                          you like, a USB stick included, and run
                          pn-scripts-assistant.exe. Nothing is installed: the
                          brain is kept in PN-SCRIPTS-ASSISTANT-DATA beside
                          the program and goes wherever the folder goes.
                          Delete the file PORTABLE to keep the brain in your
                          account instead.

The first time, Windows will refuse
-----------------------------------
SmartScreen will say "Windows protected your PC". That is not a fault and
not a warning about this program in particular: it means the file has not
been signed with a code-signing certificate, which costs money and
identifies a company.

To run it anyway: click "More info", then "Run anyway". You only do this
once.

What happens when it starts
---------------------------
PN Scripts Assistant checks what your machine has and opens setup in your browser. It
will ask you to install Ollama, which it cannot install for you on Windows
-- get it from https://ollama.com/download, then continue. Everything after
that, including the language model, it does itself.

It opens in its own window, drawn by Microsoft Edge WebView2, which
Windows 11 includes and almost every Windows 10 already has. Where it is
missing, PN Scripts Assistant shows itself in your browser instead; installing
the "Evergreen WebView2 Runtime" from Microsoft gives it its window.

Where your data goes
--------------------
Everything it learns lives in one folder, and setup lets you choose which.
Nothing is sent anywhere unless you turn that on. The language models are
kept by Ollama in its own folder, which is separate from that one.
WINNOTE
}

# ---------------------------------------------------------------------------
# macOS
# ---------------------------------------------------------------------------
#
# A .app is a directory with a particular shape, so it can be assembled from
# here even though it can only be run over there. Both architectures, because
# an Intel-only build on Apple silicon runs under translation and an
# arm64-only one does not run at all on the older machines.
#
# Not signed and not notarised. That needs an Apple Developer account and the
# key belonging to whoever publishes this, so the first launch requires
# right-click → Open. Said plainly in the README beside it rather than left to
# be discovered as a scary dialog.
build_macos() {
    clear_old '*-macos-*'

    local arch
    for arch in amd64 arm64; do
        local app="$ROOT/build/macos/$arch/PN Scripts Assistant.app"

        log "macOS bundle ($arch)"

        # The whole staging folder, not just the bundle inside it.
        #
        # The disk image drops an Applications shortcut in here — that is what
        # makes it an install rather than a download — and clearing only the
        # .app left the shortcut behind for the next build to find. The tarball
        # is made from this folder before the image is, so a second build of
        # the same commit produced a .tar.gz with an absolute symlink to
        # /Applications in it that the first one did not. A build that differs
        # from itself is exactly what a reproducible release is checked for.
        rm -rf "$ROOT/build/macos/$arch"
        mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"

        # CGO off: the window layer is Linux-only, so this serves its interface
        # and opens the system browser. Cross-compiling cgo would need an Apple
        # SDK on this machine and would still not add a window.
        GOOS=darwin GOARCH="$arch" CGO_ENABLED=0 \
            go build -C "$ROOT/clients" -trimpath -ldflags="-s -w $(version_stamp)" \
            -o "$app/Contents/MacOS/pn-scripts-assistant" ./cmd/pn-scripts-assistant || die "darwin/$arch build failed"

        chmod 755 "$app/Contents/MacOS/pn-scripts-assistant"

        cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>PN Scripts Assistant</string>
  <key>CFBundleDisplayName</key><string>PN Scripts Assistant</string>
  <key>CFBundleIdentifier</key><string>com.pnscripts.pn-scripts-assistant</string>
  <key>CFBundleVersion</key><string>$VERSION</string>
  <key>CFBundleShortVersionString</key><string>$VERSION</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleExecutable</key><string>pn-scripts-assistant</string>
  <key>CFBundleIconFile</key><string>pn-scripts-assistant</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <!-- It serves its interface to a browser rather than drawing a window, so
       it has no dock icon of its own to manage. -->
  <key>LSBackgroundOnly</key><false/>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST

        [ -f "$ROOT/assets/pn-scripts-assistant.png" ] &&
            cp "$ROOT/assets/pn-scripts-assistant.png" "$app/Contents/Resources/pn-scripts-assistant.png"

        # The Finder and the Dock read CFBundleIconFile as an .icns.
        cp "$ROOT/packaging/macos/pn-scripts-assistant.icns" "$app/Contents/Resources/pn-scripts-assistant.icns" ||
            die "the macOS icon is missing"

        cp "$ROOT/build/macos/README.txt" "$ROOT/build/macos/$arch/" 2>/dev/null || true

        tar -czf "$OUT/pn-scripts-assistant-${VERSION}-macos-${arch}.tar.gz" \
            -C "$ROOT/build/macos/$arch" . || die "packaging darwin/$arch failed"

        log "  $OUT/pn-scripts-assistant-${VERSION}-macos-${arch}.tar.gz"

        disk_image "$arch"
    done
}

# ---------------------------------------------------------------------------
# The disk image, which is how a program arrives on a Mac
# ---------------------------------------------------------------------------
#
# A .tar.gz is a developer's answer. What somebody expects is a window with
# the application on one side and a shortcut to Applications on the other, and
# dragging one onto the other. So: a .dmg containing the bundle and that
# shortcut.
#
# Built with hdiutil on a Mac and with xorriso anywhere else. The second is
# not a lesser image — a .dmg is a disk image and macOS mounts a plain ISO9660
# one perfectly well — but it is worth saying which made it, because if a Mac
# ever refuses one of these that is the first thing to know.
#
# Nothing here is signed or notarised. macOS will say so: Gatekeeper refuses
# an unsigned application on first open and it takes a right-click and Open to
# pass. That is the honest state of things — notarisation needs a paid Apple
# developer account — and the documentation says the same rather than leaving
# somebody to meet it alone.
disk_image() {
    local arch="$1"
    local staged="$ROOT/build/macos/$arch"
    local dmg="$OUT/pn-scripts-assistant-${VERSION}-macos-${arch}.dmg"

    # The shortcut that makes it an install rather than a download.
    ln -sfn /Applications "$staged/Applications" 2>/dev/null || true

    if command -v hdiutil >/dev/null; then
        rm -f "$dmg"

        hdiutil create -volname "PN Scripts Assistant" -srcfolder "$staged" \
            -ov -format UDZO "$dmg" >/dev/null || die "hdiutil failed"

        log "  $dmg (hdiutil)"

        return
    fi

    if command -v xorriso >/dev/null; then
        rm -f "$dmg"

        xorriso -as mkisofs -quiet -V "PN Scripts Assistant" -r -J \
            -o "$dmg" "$staged" || die "xorriso failed"

        log "  $dmg (xorriso; built off a Mac)"

        return
    fi

    warn "  no hdiutil and no xorriso: the macOS disk image was not built"
}

# archive_zip puts a folder into a zip, with whatever this machine has.
#
# Three ways of doing it because the Windows runner is the one place this has
# to work and is the one place `zip` may not exist: Git Bash does not ship it,
# and the build that produces the Windows download failing for want of a
# Unix archiver would be a silly way to lose a release. 7-Zip is on every
# Windows image, and PowerShell's own Compress-Archive is on every Windows.
archive_zip() {
    local parent="$1" folder="$2" into="$3"

    if command -v zip >/dev/null; then
        ( cd "$parent" && zip -qr "$into" "$folder" )

        return
    fi

    if command -v 7z >/dev/null; then
        ( cd "$parent" && 7z a -tzip -bso0 -bsp0 "$into" "$folder" >/dev/null )

        return
    fi

    if command -v powershell >/dev/null; then
        local from="$parent/$folder" to="$into"

        if command -v cygpath >/dev/null; then
            from="$(cygpath -w "$from")"
            to="$(cygpath -w "$to")"
        fi

        powershell -NoProfile -Command \
            "Compress-Archive -Path '$from' -DestinationPath '$to' -Force"

        return
    fi

    warn "  nothing here can make a zip (zip, 7z, powershell)"

    return 1
}

# ---------------------------------------------------------------------------
# The WebView2 loader
# ---------------------------------------------------------------------------
#
# The Windows window is a WebView2 (clients/internal/brain/window), and
# Microsoft's documented way in is WebView2Loader.dll, shipped beside the
# program. It comes from Microsoft's own NuGet package at a pinned version,
# and the package is checked against the SHA-256 recorded here before
# anything is taken out of it: a download that is not byte for byte the one
# that was read and licence-checked does not go into a release.
#
# Licence: BSD-style (the package's LICENSE.txt, shipped beside the DLL as
# WebView2Loader-LICENSE.txt, as its binary-redistribution clause asks).
#
# Without it the program still runs and shows itself in the browser, so a
# build that cannot fetch it (offline) says so loudly; a release cannot,
# because CI checks for the DLL.
WEBVIEW2_VERSION="1.0.4258.31"
WEBVIEW2_SHA256="56f7f4b8bf9aee4b8efefbbdd4f67d5f74ebd1b100ed0806da71bf76af481aa9"

webview2_loader() {
    local into="$1"
    local cache="$ROOT/build/cache"
    local pkg="$cache/microsoft.web.webview2.$WEBVIEW2_VERSION.nupkg"
    local url="https://api.nuget.org/v3-flatcontainer/microsoft.web.webview2/$WEBVIEW2_VERSION/microsoft.web.webview2.$WEBVIEW2_VERSION.nupkg"

    mkdir -p "$cache"

    if [ ! -f "$pkg" ]; then
        curl -fsSL --retry 3 -o "$pkg.part" "$url" || { rm -f "$pkg.part"; return 1; }
        mv "$pkg.part" "$pkg"
    fi

    local got
    got="$(sha256sum "$pkg" | cut -d' ' -f1)"

    if [ "$got" != "$WEBVIEW2_SHA256" ]; then
        rm -f "$pkg"
        die "the WebView2 package does not match its recorded SHA-256 (got $got)"
    fi

    local tmp="$cache/webview2-$WEBVIEW2_VERSION"
    rm -rf "$tmp"
    mkdir -p "$tmp"

    if command -v unzip >/dev/null; then
        unzip -q -o "$pkg" build/native/x64/WebView2Loader.dll LICENSE.txt -d "$tmp" || return 1
    elif command -v 7z >/dev/null; then
        7z x -bso0 -bsp0 -o"$tmp" "$pkg" build/native/x64/WebView2Loader.dll LICENSE.txt >/dev/null || return 1
    else
        local from="$pkg" to="$tmp"

        if command -v cygpath >/dev/null; then
            from="$(cygpath -w "$from")"
            to="$(cygpath -w "$to")"
        fi

        powershell -NoProfile -Command \
            "Add-Type -A System.IO.Compression.FileSystem; [IO.Compression.ZipFile]::ExtractToDirectory('$from', '$to')" || return 1
    fi

    cp "$tmp/build/native/x64/WebView2Loader.dll" "$into/WebView2Loader.dll" || return 1
    cp "$tmp/LICENSE.txt" "$into/WebView2Loader-LICENSE.txt" || return 1
    rm -rf "$tmp"
}

# ---------------------------------------------------------------------------
# Windows
# ---------------------------------------------------------------------------
#
# A folder with the .exe in it, zipped, and then an installer built from that
# same folder — see windows_installer below.
#
# The zip came first and this used to say an installer was deliberately not
# built, on the reasoning that an unsigned installer asks for more trust than
# an unsigned executable while offering the same binary. That is true and it is
# not a reason to ship no installer: "unzip this and find the exe" is not how a
# program arrives on Windows, and somebody who wants the plain executable still
# has the zip. The lack of a signature is said plainly in the installer and in
# the documentation instead of being worked around by leaving the installer out.
build_windows() {
    clear_old '*-windows-*'

    local dir="$ROOT/build/windows/PN-Scripts-Assistant"

    log "Windows package"

    rm -rf "$dir"
    mkdir -p "$dir"

    # -H windowsgui: linked as a GUI program, so double-clicking it does not
    # put a black console window behind the browser on every single launch.
    # The cost is that stderr goes nowhere, which is why the one message that
    # must not be lost — setup could not be opened — is a message box instead.
    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
        go build -C "$ROOT/clients" -trimpath -ldflags="-s -w -H windowsgui $(version_stamp)" \
        -o "$dir/pn-scripts-assistant.exe" ./cmd/pn-scripts-assistant || die "windows build failed"

    cp "$ROOT/build/windows/README.txt" "$dir/" 2>/dev/null || true

    # Its icon, beside it: the window loads it from there, and the installer's
    # shortcuts and uninstall entry point at it (scripts/make-icon.mjs draws it).
    cp "$ROOT/packaging/windows/pn-scripts-assistant.ico" "$dir/" || die "the Windows icon is missing"

    # The window. Without the loader the program falls back to the browser,
    # which is a working program but not the one the release describes.
    if webview2_loader "$dir"; then
        log "  WebView2 loader $WEBVIEW2_VERSION beside the program"
    else
        warn "  the WebView2 loader could not be fetched: this build shows itself in the browser"
    fi

    # The zip is the portable copy: PORTABLE beside the program keeps the brain
    # in the folder (paths.PortableRoot). The installer lists its files by
    # name, so it never ships this one.
    printf 'This copy keeps its brain beside it, in PN-SCRIPTS-ASSISTANT-DATA.\r\nDelete this file to keep the brain in your account instead.\r\n' \
        > "$dir/PORTABLE"

    # Removed first: zip adds to an archive that already exists rather than
    # replacing it, so building the same version twice would otherwise produce
    # an archive holding both builds.
    rm -f "$OUT/pn-scripts-assistant-${VERSION}-windows-amd64.zip"

    archive_zip "$ROOT/build/windows" "PN-Scripts-Assistant" \
        "$OUT/pn-scripts-assistant-${VERSION}-windows-amd64.zip" || die "zip failed"

    log "  $OUT/pn-scripts-assistant-${VERSION}-windows-amd64.zip"

    windows_installer "$dir"
}

# ---------------------------------------------------------------------------
# The Windows installer
# ---------------------------------------------------------------------------
#
# The zip above is still built and still useful — somebody who wants one file
# and no installation gets exactly that. But "unzip this and find the exe" is
# not how a program arrives on Windows, and the thing most people want is a
# setup that puts it in the Start menu and can uninstall itself.
#
# Inno Setup compiles it, which means this only runs where iscc exists: a
# Windows machine, or the Windows runner in CI. Everywhere else it says so
# and carries on, because a Linux machine not producing a Windows installer is
# not a failed build.
#
# Unsigned, like everything else here, and the script says so where somebody
# will read it.
windows_installer() {
    local from="$1"
    local script="$ROOT/packaging/windows/pn-scripts-assistant.iss"

    local iscc=""

    for candidate in iscc ISCC.exe "/c/Program Files (x86)/Inno Setup 6/ISCC.exe"; do
        if command -v "$candidate" >/dev/null 2>&1; then
            iscc="$candidate"

            break
        fi
    done

    if [ -z "$iscc" ]; then
        warn "  Inno Setup (iscc) is not here, so no Windows installer was built"
        warn "  the zip above is the whole program; CI builds the installer"

        return
    fi

    # Real Windows paths, and Git Bash told to leave the arguments alone.
    #
    # It rewrites anything that looks like a Unix path on its way to a native
    # program, which is right for `go build -C` and wrong here: "/DVersion=..."
    # looks like a path to it and arrives at the compiler mangled. cygpath
    # gives the paths in the form ISCC wants; MSYS2_ARG_CONV_EXCL stops the
    # switches being touched at all.
    local from_win="$from" out_win="$OUT" script_win="$script"

    if command -v cygpath >/dev/null; then
        from_win="$(cygpath -w "$from")"
        out_win="$(cygpath -w "$OUT")"
        script_win="$(cygpath -w "$script")"
    fi

    MSYS2_ARG_CONV_EXCL='*' "$iscc" \
        "/DVersion=$VERSION" "/DSourceDir=$from_win" "/O$out_win" "$script_win" >/dev/null ||
        die "the Windows installer would not compile"

    log "  $OUT/pn-scripts-assistant-${VERSION}-windows-setup.exe"
}

case "$want" in
    deb)     build_deb ;;
    macos)   prepare_notes; build_macos ;;
    windows) prepare_notes; build_windows ;;
    # Linux and Windows are what is released (decided 17.10.2026); the macOS
    # bundle still builds on request, unsupported and unpublished.
    all)     build_deb; prepare_notes; build_windows ;;
    *)       die "unknown target: $want (deb, macos, windows, all)" ;;
esac

log "Done. Packages in $OUT"
ls -lh "$OUT" 2>/dev/null | tail -n +2 | awk '{printf "    %-52s %s\n", $9, $5}'
