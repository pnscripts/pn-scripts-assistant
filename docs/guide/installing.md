# Installing it

Български: [installing.bg.md](installing.bg.md)

Two systems: Linux (Ubuntu and Debian) and Windows. Both get the assistant in
its own window (WebKitGTK on Linux, Microsoft Edge WebView2 on Windows).
Memory, typed conversation and most tools work the same on both. These parts
are Linux-only:

- **Listening.** Microphone capture uses PipeWire (`pw-record`) or ALSA
  (`arecord`).
- **Echo cancellation**, which keeps the machine's own sound out of what it
  hears. It routes audio through PipeWire.
- **Desktop control**: typing and clicking on your behalf goes through
  `xdotool`.
- **Confining project work by the kernel**, with Landlock. On Windows a command
  still gets a cleaned environment and no shell, but the folder limit is not
  enforced by the kernel, so project work does not run commands written into
  `cmd /c` or PowerShell there; it writes them to a script first.
- **Telling your voice from others, and opening full web pages.** Both need
  the cgo build, and the Windows build is made without cgo. Plain page
  fetching still works there.

| System | Download | What it does |
|---|---|---|
| Ubuntu / Debian | `pn-scripts-assistant_<version>_amd64.deb` | installs with `apt`, native window, menu entry |
| Windows 10 or newer, 64-bit | `...-windows-setup.exe` | installs for your account, Start menu entry, its own window |

Every file has its SHA-256 in the `SHA256SUMS` published beside it.

Nothing is signed: there is no Windows code-signing certificate behind this,
which costs money every year and identifies a company. Windows says so when
you first open it, and the way past it is written below. That is the honest
state of it rather than something to work around.

## The easiest way

| System | Install (once) | Updates |
|---|---|---|
| Ubuntu 24.04+ | the one line below, or open the `.deb` from the [releases](https://github.com/pnscripts/pn-scripts-assistant/releases/latest) | arrive in **Software Updater** with everything else (`sudo apt upgrade` does the same) |
| Windows 10/11 | run `pn-scripts-assistant-<version>-windows-setup.exe` from the [releases](https://github.com/pnscripts/pn-scripts-assistant/releases/latest) | the assistant says when a new version is out; **Update now** downloads it, checks it and installs it, then opens it again |

Ubuntu, in a terminal:

```bash
sudo wget -qO /etc/apt/sources.list.d/pn-scripts-assistant.sources https://pnscripts.github.io/pn-scripts-assistant/apt/pn-scripts-assistant.sources
sudo apt update && sudo apt install pn-scripts-assistant
```

The first line adds the assistant's own apt repository, signed with its own
key (fingerprint `E7D0 F5EF B64A E571 F126 AAEE 03EC 93CE C2C8 52F1`), and
trusts that key for that repository only. Installing the `.deb` by hand does
the same from version 0.12.0 on, so either way later versions come through
Software Updater.

On both systems the *What it runs on* page (and a line across the top of the window)
says when a new version is out. It asks the public releases page on GitHub
once a day and sends nothing about you; switch it off on that page.
On Ubuntu, `pn-scripts-assistant update --check` asks the same from a terminal.

## On Ubuntu

Ubuntu 24.04 or newer, 64-bit. Nothing else has to be installed first: `apt`
brings in what the window needs.

### From the package

With the repository (the one line above), `sudo apt install pn-scripts-assistant`.
Or download the `.deb` and:

```bash
sudo apt install ./pn-scripts-assistant_*_amd64.deb
```

Check first, if you like, that the file is the one that was built
(`--ignore-missing` because `SHA256SUMS` lists every download and you have
one):

```bash
sha256sum --ignore-missing -c SHA256SUMS
```

What that puts on the machine, and nothing else:

| Path | What it is |
|---|---|
| `/usr/bin/pn-scripts-assistant` | the program, one file |
| `/usr/share/applications/pn-scripts-assistant.desktop` | the applications-menu entry |
| `/usr/share/icons/hicolor/*/apps/pn-scripts-assistant.png` | the icon, five sizes |
| `/usr/share/man/man1/pn-scripts-assistant.1.gz` | `man pn-scripts-assistant` |
| `/usr/share/doc/pn-scripts-assistant/` | the licence and the changelog |
| `/etc/apt/sources.list.d/pn-scripts-assistant.sources` | where updates come from, with the repository's key |

It writes nothing into your home directory until you run it.

### What it needs, and when

The package depends on the GTK and WebKit libraries, so `apt` installs those
with it. Everything else is optional and checked on the first run:

- **[Ollama](https://ollama.com)** with a model that answers and a model for
  memory: without it the assistant opens, says it has no model and what does
  not work without one, and keeps the button that downloads it. Setup picks the model that answers by the memory the computer
  reports (a little less than it was sold with, so a "16 GB" computer is
  under 16 and an "8 GB" one under 8): `llama3.2:3b` (2.0 GB to download)
  from 8 GB to under 16 GB,
  `qwen2.5-coder:7b` (4.7 GB) from 16 GB without a graphics card,
  `llama3.2:1b` (1.3 GB) under 8 GB and `qwen2.5:7b` (4.7 GB) with a graphics
  card; and `bge-m3` (1.2 GB) for memory and documents on all of them. The
  list in setup shows every model with its size, and you may choose another.
  What the first two were measured to do is in the README, under *What it
  needs*.
- **`espeak-ng`** or `speech-dispatcher` to read answers aloud.
- **whisper.cpp** (`whisper-cli` on the PATH) to listen.
- **`xdotool`** to type and click on your behalf.

`apt` lists `xdotool` and `espeak-ng` as *recommended*, so an ordinary
`apt install` takes them unless you said `--no-install-recommends`.
whisper.cpp does not come through `apt`: the first run checks for it and the
assistant offers to fetch and build it, one pinned release.

### Nothing is downloaded before you press

Setup shows the terms first. After you accept them, its first screen lists what
this computer still has to download: Ollama, the model for memory and
documents, and the model that answers, each with its size, all of it together,
and the free space it needs. With nothing installed that is up to
about 7.5 GB, depending on the computer.

- ***Download and continue*** downloads exactly that. If the program or
  the computer stops before it is done, it goes on at the next start. (Ollama
  clears away a model's unfinished part that is more than an hour old when it
  starts, so that model may begin again from its beginning.) Closing
  setup's window before it is done is a change of mind: what it installed
  since it was opened is removed again and nothing goes on. (Packages of
  the system, installed with the administrator's password, stay. So does what
  had come before a restart, and the part of a model that is not finished
  when the assistant is running beside setup, or when Ollama is a service of
  the system or on another computer. A desktop that closes the windows itself
  when you log out has closed this one too,
  and the same happens. Where setup opens in your browser
  because there is no window of its own, closing the tab stops nothing: press
  *Pause* first.)
- ***Pause*** stops it and it does not go on by itself. Ollama itself is
  finished first, and then it stops.
- ***Continue without downloading*** opens the assistant without a model. It
  cannot answer, write or read documents then; it says so over the
  conversation, and the same button is there and in *Settings*. A download
  begun there has a *Stop* beside it, for every part, Ollama's too.

No later start and no update of the assistant downloads a model by itself. In goal mode,
which is off until you switch it on, a model the goal needs may be downloaded,
as its own notice says. A project downloads a model only when its proposal
named it and you approved it. Voices, and the part that knows your voice, that
you installed with an older release are still replaced once by the ones this release
works with (about 63 MB for a voice), unless looking things up online is off.

**From 1.6.0 to 2.0.5 this was not so.** Setup's first screen began the
download as soon as it opened, before the terms and without naming the size,
and each start downloaded a missing model again. 2.0.6 put that right.

### The first run asks for no password

Installing the package is the one step that needs the administrator password
(`sudo apt install`). After it, everything between opening the program and its
first answer is done as you, in your own folders:

- **Ollama** is downloaded as the release pinned in the program, its SHA-256
  checked before anything is unpacked, and unpacked by the program itself into
  `~/.local/bin` and `~/.local/lib/ollama`. (Until 1.6.0 unpacking needed the
  `zstd` package and asked for the password to install it.)
- **It is kept running** by your own systemd session where there is one. Where
  there is none (a container, a desktop without user services) the assistant
  starts it itself each time it opens and stops it when it closes. An Ollama
  you already run is used as it is and is never started over, restarted or
  stopped; one you installed yourself is yours to start.
- **The models** are downloaded by that Ollama into its own folder in your
  home.

What can still ask for the password, each optional and each saying so on its
card in setup before you press anything:

| Part | Why the password |
|---|---|
| Voice (listening) | the build tools for the recogniser (`build-essential`, `cmake`, `git`) come from the system's packages, when they are missing |
| Using the computer, Reading PDFs, Sound from films, Turning the music down | one system package each (`xdotool`, `poppler-utils`, `ffmpeg`, `wireplumber`) |
| Reaching it from outside | `wireguard-tools`, and bringing the tunnel up each time |
| Web engine (headers) | only to build the program from source |

Later, the administrator tool (a command you ask it to run as root) and the
system's own updates of the package ask as well. None of these stands between
you and an answer.

### Building it instead

```bash
sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev dpkg-dev fakeroot lintian desktop-file-utils
make release
```

The package lands in `build/packages` with its `SHA256SUMS`. See
[releasing.md](releasing.md) for what `make release` does, step by step.

### Updating

Nothing to do: Software Updater offers each new version, or

```bash
sudo apt update && sudo apt upgrade
```

The assistant's **Update** button opens Software Updater. To stop updates
through apt, delete `/etc/apt/sources.list.d/pn-scripts-assistant.sources`;
the package respects that on every later install. A downloaded `.deb` still
installs over the older one: `sudo apt install ./pn-scripts-assistant_<newer>_amd64.deb`.

Nothing that was learned is touched: the brain lives in your home directory (or
on whichever drive you moved it to), and the package only replaces the program.
The database migrates itself on first start, forwards only.

### Removing it

```bash
sudo apt remove pn-scripts-assistant
```

That takes away the program, the menu entry, the icons and the manual page, and
**leaves everything it learned**, deliberately: years of somebody's memory
should not disappear with an `apt remove`. When you do mean it:

```bash
pn-scripts-assistant status          # says where the brain is, first
rm -rf ~/.local/share/pn-scripts-assistant
rm -rf ~/.config/pn-scripts-assistant
rm -rf ~/.local/state/pn-scripts-assistant
```

If the brain was moved to another drive, `status` names that folder and the
first path above will not be it.

`apt remove` also keeps the repository file, so reinstalling still gets
updates; `sudo apt purge pn-scripts-assistant` removes that too.

## On Windows

Windows 10 or newer, 64-bit. Two downloads, the same program inside:

- **`...-windows-setup.exe`**: the installer. It installs into your own
  account, so it never asks for an administrator password, puts the assistant
  in the Start menu, and can be removed again from *Settings → Apps*.
- **`...-windows-amd64.zip`**: the folder. Unzip it anywhere and run
  `pn-scripts-assistant.exe`. Nothing is installed.

SmartScreen will stop the first run with "Windows protected your PC". That is
the missing signature, not a verdict on the program: click **More info**, then
**Run anyway**. Once only.

It opens in its own window, drawn by Microsoft Edge WebView2, part of
Windows 11, and already installed on almost every Windows 10. The window needs
`WebView2Loader.dll`, which is in both downloads beside the program. On a
machine without the WebView2 runtime the assistant opens in your browser
instead and works the same; installing the *Evergreen WebView2 Runtime* from
Microsoft's WebView2 download page gives it its window at the next start.
Links that open a new window (sources, downloads) open in your usual browser.

Listening, echo cancellation, desktop control and Landlock
confinement are Linux-only.

Ollama is installed by setup on Windows too, from 1.6.0, with no installer
and no administrator: the standalone zip of the release pinned in the program
(about 1.6 GB, after the same press as above), its SHA-256 checked before anything is unpacked, unpacked
into `%LOCALAPPDATA%\pn-scripts-assistant\ollama`. The assistant starts it
when it opens and stops it when it closes; it answers on this computer only,
so Windows Firewall has nothing to ask. If you already have Ollama (the
installer from [ollama.com/download](https://ollama.com/download)), that one
is used and nothing is downloaded. Tested on 64-bit Intel and AMD; the ARM
build is pinned the same way and has not been run on an ARM machine.

**Updating.** When a new version is out the assistant says so at the top of
its window and on the *What it runs on* page. **Update now** downloads the new
installer from the release, checks it against the release's `SHA256SUMS`,
closes the assistant, installs over it and opens it again; nothing it learned
is touched. The portable folder is never replaced by itself: its button opens
the release page, and you unzip the new folder over the old one (the brain in
`PN-SCRIPTS-ASSISTANT-DATA` stays).

Removing the program leaves what it learned, in
`%USERPROFILE%\.local\share\pn-scripts-assistant` (the same place as on Linux,
under your user folder), for the same reason it does on Linux.
`pn-scripts-assistant status` names the folder. Delete it when you actually
mean it.

### From the Microsoft Store

The program is also packed for the Microsoft Store. Until it is listed there,
use the two downloads above. The copy from the Store is the same program, and
these are the differences:

- **Updates come from the Store**, by themselves. The assistant does not ask
  GitHub about new versions there and offers none; *What it runs on* says so.
- **What it knows about you stays when you remove it.** Windows deletes a
  removed Store program's own folder under `AppData`, so the assistant keeps
  nothing there that you would miss: its brain is in
  `%USERPROFILE%\.local\share\pn-scripts-assistant`, and its settings with
  the key of the brain are in `%USERPROFILE%\.config\pn-scripts-assistant`.
  Installed again, it opens the same brain. *What it runs on* names the
  folder (and says to move the brain if the ordinary copy had it under
  `AppData`), and a brain or a copy of it cannot be put under `AppData`.
- **Claude Desktop is connected by hand.** Windows may keep what a Store program
  newly writes under `AppData` to that program alone, so the Programs page
  shows the entry and the file, and you put it in yourself. The same goes for
  a file you ask the assistant to make under `AppData`: other programs may not
  see it.
- **Ollama goes with it** when setup downloaded it. The models stay in
  `%USERPROFILE%\.ollama` (several GB): delete that folder when you
  do not use Ollama for anything else.
- **A brain from the ordinary copy is found and used**, and the other way
  round. Keep only one of the two installed.

To delete everything it learned, remove the program and then delete the
`pn-scripts-assistant` folders named above, and `%APPDATA%\pn-scripts-assistant`
too if you had the ordinary copy before. The key and the brain belong together: without the
key, only your recovery key opens the brain.

## Building the packages yourself

```bash
make packages
```

That builds the `.deb` and the Windows folder into `build/packages`.
(`bash scripts/build-packages.sh macos` still makes a macOS bundle for anybody
who wants to try one; it is not published, supported or tested.) The Windows *installer* is the one thing
it cannot produce here: Inno Setup only runs on Windows, so the script says so
and builds the rest. The release workflow builds each one on its own system.
The Microsoft Store package is made from the Windows zip by
`packaging/windows/store/build.sh`.
