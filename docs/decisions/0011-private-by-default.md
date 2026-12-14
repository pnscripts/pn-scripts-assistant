# ADR 0011: Private by default, with no root and an Ollama of its own

**Status:** accepted · **Date:** 2026-12-14 · **Supersedes:** the privacy
default of ADR 0007 (decision 1, privacy `open`, and "the profile goes to
hosted models"). `BRAIN_CONFINE=0`, the freedom default of ADR 0009 and
everything else in ADR 0007 are unchanged.

## The request

Plan item 7 of 1.6: the first run without root, an Ollama of the program's
own, and private mode by default. A person who installs an assistant that
"runs on your computer" should get exactly that until they decide otherwise,
and should get it without typing an administrator password.

## Decisions

1. **A new brain is private.** `config.Default()` has `Privacy: "private"`
   and `ProfileToHosted: false`. The model answers on this computer, the web
   tools are not offered, memory and the profile go to no service. Setup
   recommends Private and falls back to it.

2. **"May look things up about itself" stays on.** Considered and kept. The
   program's own documents and its Settings screen define private as being
   about the person's words; the other switch carries nothing about them
   (the daily question whether a new version is out, the model list, the
   download of its own parts) and without it a new install cannot even fetch
   the model it needs to be private with. Both switches off is the machine
   that reaches nothing, and the screens say so.

3. **An existing install keeps exactly what it had.** An upgrade never
   changes what may leave, in either direction. Once, in `config.LoadFrom`,
   marked by the line `BRAIN_PRIVATE_BY_DEFAULT=1`:

   - a file that says `BRAIN_PRIVACY=...` keeps it, whatever it says;
   - a file an earlier release had opened (it carries
     `BRAIN_EVERYTHING_ALLOWED`) and that has no privacy line meant `open`,
     because that release read it so; `open` is written down. The same for
     `BRAIN_PROFILE_TO_HOSTED` (meant on). Setup wrote such partial files, so
     this is the ordinary 1.5 install, not a corner;
   - a file from before ADR 0007, never opened, meant `private` and stays
     private. The one-time opening of ADR 0007 still lifts its approvals and
     confinement (ADR 0009 then moves freedom to asking); it no longer opens
     privacy or the profile, because that would send what stayed here;
   - a new file, and every file setup starts, carries the marker.

   Values from the environment are never written down. A read-only file is
   read the same way in memory. The opening of ADR 0007 writes this
   release's mark in the same rewrite as its own, so a start that ends
   between the steps cannot leave a file that looks opened by an earlier
   release. Setup, which writes into the file itself, writes what an older
   file meant along with the mark where `LoadFrom` could not.

   Two cases have no file that can carry a mark, and a one-word file
   beside the database carries it instead (`brain.born`, `config.Born`):
   `new`, written before a new brain's database is made, so that a first
   start cut short never leaves a database that looks older than it is;
   `before` or `before-opened`, written on an older brain's first start
   under this release, the second where the database already held a
   one-time mark of an earlier release (every release since 1.0 left one,
   and all of those read settings as opened). A database with no word
   beside it is a brain from before. A copy of the brain carries the word,
   and a brain made in a folder whose database was taken away is new
   whatever word was left there. With that:

   - a brain from before with no settings file at all (settings in the
     environment, or the file removed) goes on being read with open, the
     default it always had, and the first thing setup writes for it says so;
   - a file from before ADR 0007 that those releases never marked (its
     folder let nothing be written) is read as open where the word is
     `before-opened`, because they read it so at every start, and as
     private otherwise. The one gap left: such a file whose very first
     command under this release is `setup` or the menu entry, which read
     settings without opening the database, is taken as private.

4. **A private brain reaches no hosted model by any road.** Reading every
   use of the setting found three roads the mode did not close, all now
   closed and tested: work the conductor hands to Claude Code, Codex or
   Cursor's agent (`orchestrator.heldHere`), the tools `ask_coding_agent`
   and `ask_claude` (hidden and refused), and the Code page's *Give to
   another agent*. They need `open`; `research` refuses them too. Each road
   is asked again at the moment it is taken, not only when it is chosen: an
   agent elsewhere is handed nothing once work may not leave
   (`Orchestrator.ExecutorFor`), a session on the Code page asks the router
   for its provider at every turn, and a fix of waiting work is refused. Being held
   is recorded as nothing against the agent (`FailHeld`), so it is chosen
   again when privacy is opened. A reply a hosted model is already writing
   is not cut off.

5. **A key for a paid service does not open anything.** With a key typed in
   and privacy private, the key is kept and not used: setup says so in
   words and does not count it as a model to think with. Widening privacy
   stays the window's own switch (`fromTheWindowOnly`, `onThisComputerOnly`,
   unchanged); setup asks the same question while it is open, and the
   settings file and the environment say it as they say every setting.

6. **No root between the download and the first answer.** The Ollama
   release is a tar compressed with zstd. It was handed to `unzstd`, and
   where that was missing setup asked for the administrator password to
   `apt install zstd`. It is decompressed in the program now.

   *Why a dependency.* Ollama publishes no `.tgz` for Linux any more (checked
   on the pinned release, v0.40.17: `.tar.zst` only), and the Go standard
   library has no zstd reader that may be used outside the toolchain. A
   decompressor is not something to write here. *Why this one.*
   `github.com/klauspost/compress` (v1.20.5; BSD-3-Clause, with an MIT
   xxhash inside) is pure Go, has no dependencies of its own, is the decoder
   containerd and Docker use, and its `zstd` package streams: the archive goes from the checked file straight into the
   same tar extractor as every other archive, with its path checks, and
   nothing is written to disk in between. `govulncheck` reports nothing in
   it. Only the `zstd` package (and what it imports) is compiled in. The
   decoder's window is bounded at 64 MB (the release uses 8) and the stream
   is read to its end, so the frame's checksum is checked after the tar's own
   end marker.

   The bytes are still checked against the pinned SHA-256 and size before
   anything is unpacked.

7. **What can still ask for root, and that it says so.** Installing the
   `.deb` itself. In setup, only optional parts, each of which now says on
   its card "Optional. Installing it needs the administrator password":
   listening (its build tools), `xdotool`, `poppler-utils`, `ffmpeg`,
   `wireplumber`, `wireguard-tools` and the WebKit headers. Later, the
   tunnel and the administrator tool. A test holds that no requirement
   needed for the first answer needs root. Where nobody can be asked (no
   terminal, no pkexec) the recogniser's install says so in words; it used
   to end the program.

8. **An Ollama of its own, kept by the assistant where nothing else keeps
   it** (package `ollamachild`, rule in `preflight/ollama_keep.go`). In
   order: something answers on the address, so it is used and never touched;
   the address is not this computer, so nothing is started; setup never
   installed an Ollama here, so nothing is started (a copy the person
   installed is theirs to run); on Linux, at the usual address, with the
   service setup wrote enabled, it is systemd's and is asked to start once;
   otherwise the assistant starts `ollama serve` as its child, on loopback,
   with the person's own models folder and none of the assistant's keys in
   its environment, restarts it if it dies (not when another Ollama has
   taken the address, and not more than five times in ten minutes), and
   stops it when it stops. A start that failed, or a child that died too
   often, is remembered: the look every twenty seconds does not try it
   again, and the next opening of the assistant or an install does. While
   an install or a removal changes Ollama's files the look starts nothing,
   in this process and in any other of this program (a mark file beside the
   program for each process, believed while that process lives and for
   fifteen minutes at most; on Windows put up only once the new folder is
   unpacked and checked): the other process stops its own
   child so the files can be replaced, the service setup wrote is stopped
   for the unpacking, and both are started again after it.
   The child's environment carries nothing named like a key, a token or a
   password, whatever it is for. On Windows a child that cannot be put in
   its job object is not run. A killed assistant takes it along (a parent-death
   signal on Linux, a job object on Windows). The folder setup installs into
   is added, last, to the program's own PATH, so the next step (`ollama
   pull`) finds it on an account whose desktop does not have `~/.local/bin`.

9. **Windows: installed for one person, with no installer and no
   administrator.** The standalone zip of the same release
   (`ollama-windows-amd64.zip`, 1 618 522 644 bytes, and the arm64 one),
   pinned by SHA-256 the same way; both digests were read from the release's
   `sha256sum.txt` and from GitHub's asset list on 2026-12-14 and agreed, and
   the archive's own file list was read (ollama.exe at the top, the rest
   under `lib/ollama`, nothing outside). Unpacked beside its place and moved
   there whole, into `%LOCALAPPDATA%\pn-scripts-assistant\ollama`, started
   as the assistant's child. It listens on loopback only, so Windows
   Firewall has nothing to ask, and a file the program unpacked carries no
   Mark of the Web.

## Not done

- macOS: setup installs no Ollama there (out of scope; the person installs
  it).
- A copy of Ollama the person installed themselves is not started by the
  assistant. Starting it could collide with however they start it (a system
  service still coming up, the Windows tray app).
- The ARM64 Windows build is pinned and has not been run on an ARM machine.
- An existing install is not moved to private, and is not told about the new
  default in the window. The changelog and the guide say how to choose it.
- Private does not stop what the person tells it to send (mail, calendar,
  an integration they connected).

## Consequences

- Tests that need a hosted model or the web say so (`UsePrivacy("open")`,
  `"research"`); none was removed or loosened. Three tests of the ADR 0007
  opening were rewritten to the new decision (privacy is no longer opened).
- A person who types a key in setup and leaves the recommended Private gets
  a local model and a sentence that says why. That is the cost of the
  default, and it is on the screen.
- One more Go module is compiled in.
