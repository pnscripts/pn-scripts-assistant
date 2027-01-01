# Known limits

Български: [known-limits.bg.md](known-limits.bg.md)

What this version does not do, or has not been seen doing, written down so
nobody has to find it out. Each item says what happens instead. Checked
against the code on 9 November 2026.

## Systems

- **Linux and Windows only.** Ubuntu 24.04 or newer and Debian with the same
  libraries, 64-bit Intel/AMD (`amd64`); Windows 10 or 11, 64-bit Intel/AMD.
  There is no macOS download and no Windows on ARM build. The source still
  compiles for macOS, where it shows its interface in the browser, untested.
- **Nothing is signed.** Windows SmartScreen stops the first run ("Windows
  protected your PC"); *More info → Run anyway* passes it once.
  [installing.md](installing.md) says more. A checksum and a GitHub provenance
  attestation are published for every file instead.
- **The list of programs: dpkg only for Linux packages, nothing on macOS.**
  It reads menu programs, snaps and Flatpaks on any Linux, and packages
  through `dpkg-query` (Debian, Ubuntu); rpm and pacman packages are not
  listed yet. On Windows it reads the Start menu, the installed programs
  (Settings, Apps) and the app packages installed for the user; app packages
  installed only for another user are not listed, and Start menu shortcuts
  more than four folders deep are not read. A folder that does
  not exist when it starts (for example the Flatpak folders before the first
  Flatpak is installed), or one the system refuses to watch, is looked at
  every 10 minutes instead of at once. Menu entries more than three folders
  deep are not read.
- **Choices per program: three kinds of use.** A program's card decides
  starting it, typing and clicking in its windows (the window under the click,
  or the one in front for typing, read from X11; on Wayland and Windows the
  window's program is not known, so typing and clicking are asked) and running
  it as a command (the program the command names; a program started by a
  script file or by another program is not followed). A command is read
  through `env`, `nohup`, `setsid`, `nice`, `ionice`, `timeout`, `stdbuf`,
  `sudo`, `doas`, `pkexec`, `xargs`, `busybox`, `script -c`, `systemd-run`,
  `su -c`, `runuser`, `taskset`, `chrt`, `flock`, `strace`, `ltrace`, `watch`,
  `unshare`, `nsenter`, `chroot`, `dbus-run-session`, `xvfb-run`,
  `find -exec`, a terminal's `-e`, `-x` or `--`, `cmd /c`, PowerShell's
  `-Command`, `-EncodedCommand` and `-File`, `eval` and a shell given a line
  (`sh -c "..."`). A "never" reaches every command of such a line, the lines
  inside it too, and every program a one-line script names (`python3 -c`,
  `perl -e`, `node -e`, `php -r`); it does not reach what a script file
  starts, a name the line puts together while it runs (from a variable, or in
  pieces), a second `-exec` of one `find`, or a wrapper not named here.
  `open_app` opens applications by name only: a place (`/tmp/gimp`) is
  refused there and is run, if at all, as a command, where it is ruled on as
  a file elsewhere. A name that finds a menu entry is started as that entry
  or not at all; it is never run as a command instead. "Always" answers only for the program itself, run
  plainly: the file its name runs here (the first one found where programs are
  looked for, your own folders such as `~/.local/bin` included). Run through
  any of those wrappers, or as administrator, a program can be refused by its
  card and is never allowed by it, so it is asked about. A file elsewhere that
  only shares the name (in `/opt` too) is asked about and is not shown under
  the program's name, and a menu entry that starts its program through another
  one (`flatpak`, `python3`, `sh`, `env`, `java` and the like) is known by its
  menu entry, Flatpak or snap, not by that other program's file. An "always"
  on a menu entry, which has no version, is given to its Exec line and to the
  file that line really starts (where it is, its size and its times; its
  contents are not read): after an update, a changed Exec line, or a
  same-named file put earlier where programs are looked for, it is asked
  again, and an "always" given by 1.1.0 is asked about once. What stands
  behind an entry is followed too: a snap's revision, a Flatpak's deployed
  commit, an entry started over D-Bus by its service file and the program
  that file runs, the files a wrapper script names by their whole place (at
  most 16; a place the script puts together while it runs is not seen), and
  a same-id entry put earlier in the menu folders, which starts instead from
  the moment it is there. Updating to the version that brought this asks
  once more about an "always" on such an entry. Desktop ids and Flatpak ids
  are told apart by case on Linux. Outside Linux a file is followed by where
  it is, its size and when it was written (there is no change time to read).
  Typing and clicking are tied to a window's program through the process id
  the window states about itself (X11's `_NET_WM_PID`), which a program can
  state falsely. On a snap, a
  Flatpak or a package it is asked again after an update. A Windows program
  that states no version has nothing of the kind to follow yet, so its
  "always" stays. Typing approved at the desk goes to the window in front at
  that moment; a "never" on that window's program still refuses it. A
  package's choice is found through `dpkg-query -S` only when some package has
  one. A question about a program offers "Always for <program>" only when the
  program is known (a window or command it cannot place offers the tool-wide
  "Always" alone). Scrolling is not tied to a program.
- **"Stop using other programs" covers the program tools.** It stops
  opening, typing, clicking, scrolling and running commands, as administrator
  too, and none of these is started in the background. It does not
  stop the assistant's own helpers (reading the screen, recognising text,
  its own browser), MCP servers that are already approved, or a coding agent
  already at work: stop those on the Organisation page. Nor does it stop
  asking a coding agent or your own Claude, building a game (also with
  Godot), installing a part or what a task needs, or stopping a leftover
  process; the page and what the model is told say so.
- **Other programs asking the assistant: four questions, this computer
  only.** `pn-scripts-assistant mcp` (for Claude Code, Claude Desktop,
  Cursor) answers whether the assistant is running, which programs are
  installed, a question to the assistant itself (in words, by the model on
  this computer only, one at a time, with no tools: it does nothing for the
  program) and a search of what it remembers (a few short pieces a search).
  No file, mail or conversation is handed over as such, and nothing that
  changes anything; what was remembered from them can be, and a remembered
  thing can name the file it came from. An answer that takes longer than
  most of a minute is fetched by the asking program with a ticket; an
  answer nobody fetches is dropped after 15 minutes or when the next
  question is taken. The ticket is all that guards an answer: any program
  on this computer that has it can fetch it. The record keeps the question
  and the first 600 characters of the answer. With no model on this computer a question is not answered, and
  the memory cannot be searched. At most 30 questions a minute are
  answered, from all programs together; permission questions (below) are
  counted by themselves, at most 12 a minute, so neither kind uses up the
  other's. Both numbers are for all programs together: a program that asks
  one kind in a loop makes the next program's question of that kind a
  refusal for that minute. It needs the assistant
  running, and asks it only on this computer's own address
  (`--api http://127.0.0.1:<port>` when the port was changed; the address in
  an encrypted settings file is not read). It passes on only what carries
  the running assistant's seal. When the assistant starts it keeps a key in
  a file that only your account can read (`answers.key` in its settings
  folder: `~/.config/pn-scripts-assistant` on Linux,
  `%AppData%\pn-scripts-assistant` on Windows (in the copy from the
  Microsoft Store `%USERPROFILE%\.config\pn-scripts-assistant`),
  `~/Library/Application Support/pn-scripts-assistant` on a Mac), and seals
  each answer with
  it together with the question it answers; so a program that listens on
  the assistant's port while the assistant is not running is not believed,
  and cannot answer a permission question "allow". This does not stop a
  program running under your account: it can read that file, as it can
  read your other files. On Windows the file is as private as that folder
  is. An assistant that was already running when it was updated seals
  nothing until it is closed and started again, and until then other
  programs are told that what answered could not be shown to be the
  assistant. The same is said for good when the asking program starts
  `pn-scripts-assistant mcp` under another account, or with another
  settings folder than the assistant's (a program packaged in its own
  confinement may): it cannot read the key there. What it answers is passed by the
  asking program to the model it uses, usually a service on the internet.
  Everything but whether it is running is off until you allow it on the
  Programs page, each thing by its own switch.
  Every question is on the record with the name the asking program gave;
  that name is the program's own word and nothing checks it. The switch
  and the record are for programs that ask through `pn-scripts-assistant
  mcp`: a program running under your account on this computer can reach
  the assistant's own address, so it can ask under any name, or read the
  list of programs or search the memory there. It cannot turn a switch:
  the switches are set only in the assistant's own window (see "Answers on
  cards and the switches" below). Every
  change of the switch is on the record. On Windows give the program's
  full path in the entry.
- **Claude Code's permission questions: asked through the assistant, only
  for runs without a window.** With the switch "Their own permission
  questions, put to you here" on, Claude Code started as `claude -p ...
  --permission-prompt-tool mcp__pn-scripts-assistant__permission_prompt`
  puts each permission question on a card in the assistant's window, and
  only the answer given there goes back; the assistant answers none, a question
  nobody answers in ten minutes is a no, at most three wait at once. The
  card shows what Claude Code asks to use (the command, the file, the
  address), not what it will write into a file, and a command over 1,500
  characters is shown cut; a line break in a command is shown as ↵ and
  whatever else the tool would be given is named, not shown. A question
  refused because three already wait, or because of too many in a minute,
  is on the record as refused. Nothing is said out loud when a question
  arrives: it appears under "Waiting for you" within a few seconds. The
  questions Claude Code wants to ask you itself are not carried. It was
  built from Claude Code's documentation and from what its 2.1.303 release
  hands a permission tool, and tested with a stand-in for it and with the
  MCP project's own client; a signed-in Claude Code session was not part of
  the tests. As with every question from another program, the name on the
  card is the program's own word.
- **Other programs handing the assistant things: six kinds, no model, and
  what a program's words can still do.** Since November 2026
  `pn-scripts-assistant mcp` also takes a thing to remember, a reminder, a
  line for a to-do list, a message for you, a line to say aloud and the
  name of one of your actions to run, each behind its own switch (off
  until you allow it) and each on the record with the name the program
  gave. None of this runs a model for the program and none of it is a way
  to approve anything: a thing to remember is believed by nobody until you
  accept it on its card in the assistant's own window, and a message is a
  card you read. What that leaves: a reminder and a line of the list are
  written without asking you again, with "From another program" and the
  program's name in front, and the assistant's own model can later read
  them when you ask it about your reminders or lists, as it reads
  everything else there; treat those two switches as letting a program
  write a short note the assistant will see. Their numbers are bounded (20
  reminders waiting and 50 set in a day, 30 open lines, all programs
  together; the day's number starts again when the assistant is started
  again), but each reminder is said aloud when due, so the switch for
  reminders is also a way for a program to make the assistant speak. What
  is said for a program, a line or one of its reminders, is said with
  listening for you cutting in held, so what the microphone hears over it
  is not taken for something you said; it can still reach another
  device listening nearby (the voice assistant of a phone), and it cannot
  be interrupted by voice, only with the Stop button or Escape. A
  thing you accepted is known from then on with "Told by another program"
  and the name in front. The name is the program's own word: the fixed
  words stand before it and it cannot close their bracket, and nothing
  more is known about who it is. An action runs the command you
  wrote, as you wrote it, through the shell and with your account's
  rights, without asking again; the program adds nothing, but a command
  that reads something a program can change (a file in a project it
  works in) does what that file says, so write actions that take no input
  from such places. Its output goes to the program and on to the model it
  uses, with what looks like a key or a token taken out; what it prints
  beyond 64 kB is dropped as it comes. An action has 45 seconds;
  one that starts longer work must start it in the background and return,
  and is then told as ended about three seconds later. "Stop using other
  programs" stops actions being started, not one that is running. On Windows
  the command runs through `cmd /C`; that path is built and vetted but
  was not run on a Windows machine for this change, and a command with
  quotation marks in it may reach `cmd` quoted differently from how it
  was typed: on Windows, put such a command in a script file and name
  the file.
- **Connecting a program writes into that program's settings file.** The
  button on the Programs page writes one entry into Claude Code's
  `.claude.json` or Claude Desktop's `claude_desktop_config.json`, after
  showing the file and the entry and copying the file as it was beside
  it. The names in the file keep their order and every value is kept as
  written, but its spacing is rewritten (two spaces a level). A file that
  is not plain JSON, is a link, or is larger than 32 MB is left alone. If
  the other program writes its settings in the same instant, the
  assistant writes nothing and shows the file again; an instant between
  its last look and the writing remains, as for any two programs sharing
  a file, and the copy beside the file is the way back. The entry names
  the full path of the program that was running, so after moving or
  reinstalling it elsewhere, connect again. Cursor and VS Code are
  connected by hand.
- **Pairing a phone: what listens, and for how long.** With the assistant
  answering only on this computer, asking for a pairing code in the window
  makes it listen on the network (the next port up, encrypted, with its
  own certificate) for as long as that code is on the screen: three
  minutes, or until the code is used or taken back. In that time a device
  that is not paired is given the pairing page, its scripts and the door
  for a code, and nothing else; every other address answers "not paired".
  A wrong code from another device spends the code, as before, so somebody
  on the network who keeps guessing can stop a pairing and cannot complete
  one: there are about a thousand million codes and each guess ends the
  code. A post from a page of another site is not read as a claim, and
  neither is one larger than a claim can be. While it listens, it listens
  on every network this computer is connected to, not only the one at
  home, as it does when you allow the network; the window lists each
  address with the name of its connection (as the system calls it), real
  connections before those of containers, virtual machines and tunnels,
  and you choose. Somebody not let in is shown the pairing page under the
  assistant's usual name, not the one you gave it; the certificate the
  connection is made with does carry this computer's name and its network
  addresses, as it always has, and whoever connects in those minutes reads
  them. The QR code holds the address and the code; whoever sees the
  screen or a photograph of it in those minutes holds the code. The code
  is in the part of the link after `#`, so it is not in the request the
  phone sends, and the page takes it out of the address bar as soon as it
  loads; it is still in the phone browser's memory of that moment
  if the browser keeps one before the page runs. The phone's browser warns
  about the certificate, and nothing proves to the phone that it reached
  your computer except the fingerprint you compare by eye. If the port is
  taken, the code is still given and the window says that a phone cannot
  reach it. A firewall is different: the program cannot tell that one
  stands in the way, the window shows the picture as usual, and the phone
  finds nothing. Allowing the home network, and
  closing it again, now take effect at once, without a restart.
- **The phone as an app: what the computer's certificate is, and what was
  not checked.** A phone keeps the assistant as an app only after you ask
  the computer, in Settings, Phone, to vouch for itself, and install its
  certificate on the phone. From then on that phone believes, without a
  warning, whoever holds this computer's key at an address of a home
  network (10.x, 172.16 to 172.31, 192.168.x, the tunnel's and the other
  private ranges, this computer itself, names ending in .local), and
  nobody at an address on the internet. The key stays on
  the computer, sealed with the assistant's memory. The limit to home
  networks is applied by the program that checks the certificate: Chrome
  applies it; other apps on Android do not trust certificates you install
  unless they choose to, and one that does might not apply the limit.
  Phones connected before you asked show their warning once more, because
  the certificate changed. Notices come only while the app is open or was
  left a short while ago: there is no notification service behind it. What
  you say into the phone's microphone is sent to the computer as sound, up
  to a minute at a time, and turned into text there. Photos and documents
  from the phone are kept as ordinary files in the folder from-phone of
  the assistant's folder, not sealed, up to 25 MB each and 2 GB in all;
  when it is full the phone is told and nothing is deleted for you. A file
  or a recording from a phone that sends nothing for 30 seconds is given up
  on. If the certificate's key can no longer be read, Settings says so and
  offers to start over; every phone that trusted the computer then needs
  the new certificate.
  Installing as an app, notices, the microphone and photos were checked in
  Chrome with a phone's screen size on Linux, not on a real Android phone
  or an iPhone. Approving from the lock screen is not there.
- **Answers on cards and the switches for other programs: only from the
  assistant's own window, and what that does not stop.** When the window
  opens it is given a key that lasts until it closes. Without that key
  these are refused when they come from this computer: an answer posted to
  a card (Approve, Reject, Always for a program), a change of "What other
  programs may ask", a pairing code (asking for one and taking it back),
  and opening the assistant to the network or the internet. A wrong
  pairing code sent from this computer itself (its own addresses on your
  network included) does not spend the code on offer, and only three such
  guesses are looked at for one code: after them no code is read from this
  computer, the right one included, until you ask for a new code, so a
  program here can still get in the way of pairing through this computer's
  own address (a forwarded port), not of pairing a device elsewhere. "From
  this computer" is what arrives from its own addresses; a program in a
  container with a network of its own arrives like another device. A wrong
  code from another device on
  a network you opened the assistant to still spends the code, so somebody
  on that network can keep a device from being paired for as long as they
  keep guessing; ask for a new code, or close the assistant to the
  network. A device paired with every right can still ask for a code and
  take one back. A card another program put there (its permission
  questions among them) is answered in that window only, not in words to
  the assistant and not from a paired device; that includes Claude Code.
  Not stopped: a program running under your account that types and clicks
  in the window as you would, that works the window through UI automation
  as assistive technology does (the assistant's own Windows check ticks a
  switch that way), that reads the memory or the files of the window, or
  that starts the window itself or replaces or reaches into its web view
  (the window keeps the key in its session storage, which some web
  views hold in their profile folder until the window closes). The record
  therefore says a question was answered "on its card", not "by you".
  Everything else at the assistant's address is open to programs on this
  computer as before: a conversation, the settings, what the assistant may
  do without asking. So a program can still talk to the assistant as you do,
  and have it approve its own waiting cards in words ("approve everything
  waiting") or change what it asks about; the key protects what other
  programs ask, not the assistant's own actions. In a browser instead of
  the window (`pn-scripts-assistant serve`, macOS, a build without a
  window) the page shows everything and answers no card, until that browser
  tab is opened by a link that works once. Started in a terminal, the
  assistant prints the link there; whoever can read the terminal before you
  use it can use it instead, and the page then says the link no longer
  works. Started any other way it prints none unless asked with
  `-desk-link`, and the link is then wherever that output is kept. On
  Windows, when the window cannot be drawn and the browser is opened
  instead, the link is handed to the browser on its command line. A device
  paired with every right answers the assistant's own cards with its token,
  as before.
- **MCP servers from other programs: four programs, their own settings
  only.** Claude Desktop, Claude Code (`~/.claude.json`, or the folder
  `CLAUDE_CONFIG_DIR` names), Cursor (`~/.cursor/mcp.json`) and VS Code (the
  default profile's `mcp.json`) are read. Project files (`.mcp.json`,
  `.cursor/mcp.json`, `.vscode/mcp.json`), other VS Code profiles, VS Code
  Insiders and VSCodium, Claude Desktop installed from the Microsoft Store
  (its settings live inside the package), and the Windows on-device agent
  registry (`odr.exe`, a preview) are not. A server written to start through
  a shell (`cmd /c npx …` is common on Windows), with a variable only that
  program fills in, an environment file, a working folder, the SSE transport
  or several headers is listed with the reason and not imported. So is one
  whose settings would make it load other code (`NODE_OPTIONS`, `LD_PRELOAD`,
  `PYTHONSTARTUP` and the like), and one with a key or password written into
  its command or address: put the key in a setting (`env`) or a header there
  and it is kept sealed here. A setting is kept sealed when its name says it
  holds a key (`API_KEY`, `GITHUB_TOKEN`, `DB_PASSWORD`) or its value carries
  one (`sk-...`, an address with a password or `?api_key=`, a connection
  string with `Password=`); a name that only mentions a key and names a
  place, an address or a command (`AUTH_URL`, `KEY_FILE`, `TOKEN_COMMAND`,
  `XAUTHORITY`) is shown, and a change to it is asked about again. A key
  renewed under a key's own name keeps the approval. Every other setting is
  shown with its value on the card. The settings files are read only when
  they are regular files (a link to one is followed), never past 32 MB. An imported program is treated as one that may reach the
  internet, so it is held back while privacy keeps everything on this
  computer. Its command and the settings that are not secrets are kept as
  plain words in the integrations file.
- **Signing in to an MCP server elsewhere: the ways the specification
  names.** A server that asks for a sign-in is signed in to the way the MCP
  authorization specification describes: OAuth 2.1 with PKCE (S256), the
  sign-in service the server names in its own metadata, and your own browser
  for the sign-in page, opened only after you press "Open in my browser" on
  the card that shows its address. The program names itself there in the
  order the specification gives: a client you made by hand with that service
  and gave it on the card ("Use my own client"), then its client document (a
  page of ours at pnscripts.github.io that the service reads), then
  registering itself. A service that allows none of these and one without
  PKCE with S256 are not supported: the card says which. The client document
  names port 47380 on this computer for the answer; when another program
  holds that port, a service that also lets programs register is used that
  way, and one that does not must accept another port on this computer (the
  OAuth security rules require it, but a service may not follow them). A
  client made by hand is kept sealed, is used only with the sign-in service
  it first signed in with, and its secret is never shown again; it is used
  only for the server address it was given for, so a server whose address
  you change needs it given again. Clients that Claude Code and other
  programs keep in their own settings are not imported. The client document
  is public, as such documents are meant to be: another program on your
  computer could start a sign-in that names itself PN Scripts Assistant
  through it, so sign in only from the card, where you started it. Only the
  first sign-in service a server names is used. A sign-in reaches no nearer
  than its server: a server on the internet cannot name a sign-in service,
  or any address of one, on this computer or on your own network (a private,
  link-local or shared address, or a name that leads there), and a server on
  your network cannot name this computer. Every address is checked when it
  is dialled; through a proxy, names are checked before the proxy is asked,
  and a name only the proxy can look up is left to it. So an office sign-in
  service whose name leads to a private address only inside the office does
  not work for a server on the internet, and a server reached through a
  forwarded port on this computer counts as being on it. The access is kept
  sealed in the integrations folder and is never kept at all when the
  brain's key is not in force; it is sent to that server's exact address and
  nowhere else, so a server whose address you change asks for a new sign-in.
  A server that wants more permissions while it runs asks for a new sign-in
  on its card; nothing is asked for in the middle of an answer.
- **A server's own page: shown, opened on your yes, nothing more.** A server
  may ask you to open a page of its own while it works (URL elicitation), to
  connect another account or enter a key there. Its card in Integrations
  shows the whole address with the host set apart, a warning when the name
  is written in other alphabets, and the server's reason as its own words;
  the page opens in your own browser only after you press "Open in my
  browser", and the card waits five minutes. Only web pages (https) are
  opened, and a page on this computer only for a server on this computer.
  Servers are offered pages only: not forms, not a model's answers, not your
  folders. One page waits per server at a time. A server that refuses an
  answer until its page is done is not asked again by itself: tell the
  assistant when you have finished there, and it asks again. It does not
  listen for the notice older servers may send when a page is done.

## On Windows

- **Listening and speaking aloud, echo cancellation, desktop control and
  kernel confinement are Linux-only.** Typed conversation, memory, documents,
  mail, research and the other tools work the same.
- **Confinement.** Without Landlock, work on a project may not run a command
  written into `cmd /c` or PowerShell (nothing below the program could hold
  what it writes to the project's folder), so it writes a script into the
  project and runs that. Deleting through `cmd` or PowerShell is asked about
  like any deletion.
- **Telling your voice from others' and reading full web pages in a browser**
  need the Linux build. Plain page fetching works.
- **A batch file is started only with plain words.** Windows runs `.bat` and
  `.cmd` files through `cmd.exe`, which acts on quotes, `%`, `!`, `&`, `|`,
  `<`, `>`, `^` and new lines inside the words it is given. The assistant does
  not start a batch file with such a word, and says which file and which word.
  A coding agent installed through npm is such a file. Claude Code and Codex
  are given the task on their standard input (from 2.0.3), so any task reaches
  them; Cursor's agent takes it only as a word, so there a task with one of
  those characters, or with more than one line, is refused. Proved with a
  real batch file on a Windows runner, not yet with the agents themselves. The
  folder the batch file is in counts too: with `&`, `^` or two percent signs
  in a folder's name on the way to it (a profile folder called `R&D`, say), no
  batch file from there is started, and that takes the npm tools with it
  (`npx.cmd` for MCP servers, the agents): the files npm writes break in such
  a folder by themselves. Install Node, or the tool, in a folder without those
  characters. A junction is followed like
  a link when a path is checked against the protected places; a hard link is
  not.
- **The window needs Microsoft Edge WebView2**, which Windows 11 has and almost
  every Windows 10 has. Without it the assistant opens in your browser and
  works the same.
- **Moving the window to a screen with different scaling** resizes it to what
  Windows suggests for that screen, and minimising it tells the page it is not
  seen. Both are proved on a Windows runner by sending the window the messages
  Windows sends; neither has yet been watched by a person on two real monitors.

## Processor

- **While you are using it**, the window animates and keeps itself current:
  on four cores without a graphics card that is about half a core for the
  program and its page, and a third of one more in the display server. A
  minute after you stop it rests at about 2 %, and minimised at about 0.5 %
  ([troubleshooting.md](troubleshooting.md) has the measurements).

## Models and providers

- **A local model needs Ollama.** Setup installs it, on Linux and on Windows
  (the release pinned in the program, with no administrator; an Ollama you
  already have is used instead). On a machine without a graphics card the
  first answer after a start can take minutes while the model loads.
- **Models are chosen and judged by the memory the system reports.** If
  setup cannot read it, it says so, suggests a small model that runs on most
  computers and calls no model too large; the choice is yours.
  Settings and Models say the same if the running program cannot read it
  (until 2.0.3 they showed 0 GB and called every model too large). Until 2.0.2 the memory was never read on Windows: setup
  offered every Windows computer the smallest model, and Settings showed
  0 GB. A model chosen then stays until you choose another under Models.
- **Setup installs Ollama 0.40.17, not the newest.** Like the voice, the
  listening parts, Godot and Node.js, it is one fixed release checked against
  its SHA-256, so a model published after it may need a newer Ollama. An
  Ollama you install or update yourself is kept: setup never replaces a newer
  one with its own.
- **An install from before 1.6 keeps its models.** A new install remembers
  and reads documents with one model, `bge-m3`. An older install goes on
  answering with the model it had and remembering with `nomic-embed-text`;
  nothing is downloaded or changed by the update. To answer with another
  model, pick it on the Models page.
- **Memory is searched with the model that made it.** Whatever the settings
  name, a question is compared only with vectors of the same model, so the
  model a memory was made with has to stay installed. A memory with nothing
  in it yet follows the settings. Moving a memory to another model means
  working every vector out again; the program can do it (all of them
  together, or none), but no page offers it yet.
- **The default models were measured on one computer.** Four processor
  threads, no graphics card, 31 GB of memory, Ollama 0.34.0, with other work
  running on it. Nothing was measured with a graphics card, and the model
  for a computer that reports under 8 GB (`llama3.2:1b`) was not measured at
  all; the figures for smaller computers come from that one computer made to
  report less memory. Method and numbers:
  `docs/decisions/0012-default-models-for-1.6.md`.
- **A small model answers questions about your contracts less surely than it
  sounds.** We asked 28 questions about deadlines, sums and parties, in
  Bulgarian and English, about three short invented documents in each
  language. In those runs the program had put the answer before the
  model for 27 of the 28, and now does for all of them;
  `llama3.2:3b`, the model for a computer sold as 16 GB, answered 20 of them
  right in one run and 17 in another, and in Bulgarian 7 and 6 of 14. It asks
  for a tool it does not need, or says a wrong name or sum in good sentences.
  `qwen3:8b` answered 27 right, in about three minutes a question on a busy
  computer without a graphics card. *Sources* under an answer has the place in
  the document: read it before you rely on a date or a sum. Long contracts, scans
  and tables were not measured. Method and numbers:
  `docs/decisions/0014-the-clause-and-not-its-heading.md`.
- **What was not done is told from what the program can see.** It keeps a
  record of what its own mail, calendar, reminder and file tools did, and tells
  you when one of them failed, was refused or waits for your yes. When a mail
  server took a message and never answered, it says that this was not
  confirmed, not that it failed: check before you send it again. When a first
  try failed and a different one followed, both are named, because the program
  cannot tell a corrected try from a second email you wanted.
- **Of a command, a program or a connected service it knows only how it
  ended**: by its exit code, or by the error it reports itself. A code is told
  as a failure only when the command was plainly meant to change something
  (`git push`, `rm`, an installation). For any other the code may be the
  answer itself ("no, it is not running"), so *What I did* keeps "ended with
  code 4", and you read it above the answer only when the answer says
  something was done that no record of the turn accounts for ("I've copied the
  file" after a copy that worked says nothing of a failed check beside it). A
  command that ends well and did the wrong thing looks like one that worked.
  What was clicked or typed in another window is not checked at all.
- **The line "Nothing was sent in this answer" goes by the words of the
  answer.** It is written when nothing of the kind was tried and the answer
  still says it was done, in English and Bulgarian. It is written only when
  you asked for such a thing, or asked whether it was done. So the line can be
  missing: a rarer wording passes it by ("I let Bob know"), and so does an
  answer to a question about a story, a note or a translation. In rare cases
  the line stands over a right answer, for one when you asked for a text that
  says something was sent. It is true then too: the program sent nothing. A
  claim about a reminder or an appointment that was never tried is not noticed
  at all: "I've set a reminder" stands as it is, so look at the calendar when
  it matters. One that was tried and failed is told. In Bulgarian "Изпратих го
  в понеделник" is taken for something done in the past, though it can also be
  a claim about now. A wrong detail in an answer (a longer notice than the
  lease asks for) is not caught.
- **An email fetched only after your yes has to be read again before a reply.**
  The program replies to a message it opened or listed in this conversation,
  and what a card brought afterwards does not count as opened. Ask it to read
  the message once more.
- **Very long and damaged documents are read in part, and that is said.** From
  one document up to 32 MB of text are read when you ask about it, and up to 4
  MB are kept for searching; of a sheet, up to 250,000 rows and 20 million
  cells of the same total size. A total over a sheet that is longer is
  refused, not guessed. A damaged text document is read up to the damage; a
  damaged table is refused whole, because a part of it would give wrong
  totals. The answer, the row of the document and the search say so. A
  document that was read before version 2.0.9 gets this mark only when it
  changes.
- **A computer sold as 8 GB gets the smallest model, one sold as 16 GB the
  second.** Setup counts the memory the system reports in whole gigabytes,
  rounded down, and a computer reports a little less than it was sold with:
  "8 GB" is under 8 and gets `llama3.2:1b`, "16 GB" is under 16 and gets
  `llama3.2:3b`. Choose a larger model in setup's list if you want one; the
  list says which fit.
- **How much the model reads again each turn depends on the model.** With
  `qwen2.5-coder` and `qwen3` a turn offered the same tools as the one before reads only
  what is new (418 tokens measured, of about 4,400); offered other tools it
  reads the conversation again (about 2,500). `llama3.2` reads its tools
  again with every question (about 3,200 to 4,200 tokens measured), because
  of where its own template writes them; so does every model that was not
  measured (`qwen2.5:7b` among them). Small talk and a reminder to keep a
  promise are still sent the old way and are read from the top.
- **A document that waits is known only by its name, and the model may still
  guess.** The words of a new document are read before the program's own
  guides, and one your message names is read at that moment. If it cannot be
  read yet (the reading is paused, a long PDF), or never (a scan, an empty
  file, one with a password), the assistant says that first, above the answer:
  nothing below comes from there, and a price, a date or a name from it would
  be a guess. The answer itself is still the model's, and a small model does
  guess. So can what it writes in that turn, an offer or a mail: check it once
  the document has been read. A document counts as named by its file name, by
  its name in quotes, or by all the words of its name together with the word
  "document" or "file". That can be one you did not mean: "how do I file tax
  returns" names "Tax returns.pdf". A name without that word ("the price in
  Prices 2027"), or only a part of it, gives at most a line under the answer,
  and only when you ask and the answer names no source. When nothing in your
  message is like the name, nothing is said. Of a document read before and
  saved again since, the line says instead that what is below may be out of
  date. Of a job ("as a task: ..."), it stands over the start and over the
  report, and says that it holds unless the job opened the document itself:
  which of the two it was, the report does not say.
- **What you agreed to from an office's document comes back when that document
  opens again in the same office.** A document that is slow to open and gives
  nothing is tried three times; after that its lines wait until it changes,
  you press *Read again* on the Documents page, or the assistant is started
  again. While you are in the office, something both its document and your own
  copy say is remembered twice, so that either stays without the other.
- **A document that changed is learned from again, at its turn.** What it no
  longer says is not believed any more, and what it says now is asked about
  (or taken in, from the `knowledge` folder). A line you agreed to or
  corrected gets a card of its own: keep it all the same, or let it go. Until
  you answer it is not used. That happens when the background reading comes to
  the document; while the reading is paused, or two hundred things or more wait
  for your yes, the old line is still believed. Only whole sentences are
  compared, so a sentence with one word changed counts as another.
- **Two memories are taken for one only when they are the same words.** A
  number, a name or a "not" makes another memory. So does the same thing said
  otherwise: "1 200" and "1,200", "28.12.2026" and "28 December 2026", or the
  sentence in other words, are remembered side by side; forget one of them in
  *Memory*. The other way round, the same sentence in two contracts is one
  memory, also where each means its own contract. Words you corrected, forgot
  or said no to are asked about when another document says them, also in the
  `knowledge` folder, where nothing else is asked. If you said no to a line in
  one document and yes to it in two others, you may be asked about it a second
  time when one of those two stops saying it.
- **What was marked as your "no" before version 1.6.0 may not have been one.**
  Older versions kept no difference between a line you said no to and one that
  was known already. In the `knowledge` folder such a line now counts as known.
  In any other folder it still counts as your no: it is not asked about again
  in that document, and a copy of it is asked about once.
- **Which documents say the same is looked up once after the update to this
  version.** Earlier versions did not write down that a fourth document in the
  `knowledge` folder says what three others say. Each of them is opened once
  for that, up to twenty seconds at a time, and not while the reading is paused
  or waits for the quiet hours. A document that cannot be opened then is tried
  again when the assistant is started again. If the other three stop saying
  the line before that, it is not believed until the fourth is opened.
- **Without the model for the memory no folder is learned from.** Documents are
  still found by their words. What waits is learned, and its cards come, when
  the model answers again. A line at which the model stops answering three
  times is left out until the document is saved again.
- **Hosted providers have only been tested against stand-ins.** All twelve
  are tested against fakes that answer like them; none has been watched
  answering with a real key. If one misbehaves, the error it returns is shown
  as it came.
- **Which tools a request is offered is decided by its words.** A small
  model is shown only the tools a request plainly asks for, found by words in
  English and Bulgarian. A Bulgarian verb that is also a past tense
  („оправи", „одобри", „отвори") counts as a request only where a request
  stands: at the start of a sentence or of a part of it that follows a
  punctuation mark (a comma, a colon, a bracket, a dash), after „моля",
  „сега" or „хайде", or after „и", „а", „или", „после", „тогава" or „след
  това" joining it to another request. „Ти оправи файла" is read as said
  about the past and the tool is not offered; say „Оправи файла". A story
  with a phrase set off by commas („Шефът, както винаги, одобри отпуската
  ми") can still be read as a request. What waits for you is refused with
  „Отхвърли чакащото" or „Откажи чакащите". English words are found inside
  sentences too, and every form of „файл" is a cue, so "I sent you the file"
  and „Изпратих ти файла" may still be offered the tool for writing a file.
  Offering a tool does not change what it needs your yes for.

- **Coding agents** that can be asked are Claude Code, Codex and Cursor's
  agent. Gemini CLI is not one yet: Google replaced it with Antigravity CLI for
  most accounts in June 2026, and its event stream is not documented well
  enough to read what it changed. Whether Cursor's agent is signed in is only
  known when it is asked, because asking starts its login.
- **Asking your own Claude** is tested against stand-ins for Claude Code
  and the Anthropic API on Linux and Windows. A real Claude Code (2.1.303,
  Linux, 14.11.2026) accepted exactly the way it is started (no tools, no MCP
  servers, only an empty folder's settings, its own system prompt) and was
  sent about 620 tokens for a one-line question, so none of your personal
  Claude Code files went with it; it has not been watched with a real Claude
  Code on Windows. A Claude Code whose configuration lives in a folder named
  by CLAUDE_CONFIG_DIR is seen as not signed in. Signing in or out shows
  within a minute.

## Safety and privacy

- **A key typed in setup before the assistant has ever started is sealed at
  its first start**, which *Continue* does at once: until then the brain has
  no key to seal it with. The same goes for a brain from another computer that
  has not been opened here with its recovery key.
- **A command that installs is asked about when it is recognised.** The
  package managers of Linux, Windows and macOS, pip, npm with `-g` and their
  like, `make install`, and a script fetched and handed straight to a shell
  are asked about every time, whatever you allowed (goal mode and *Never, just
  record everything* have their own rules). Not recognised, and asked about
  like any other command: a program fetched and run at once without being
  installed (`npx`, `npm exec`, `pnpm dlx`, `bunx`, `uvx`, `pipx run`); an
  upgrade of what is already here (`brew upgrade`, `flatpak update`, `pipx
  upgrade`, `npm update -g`); an installer that is a program or a script of
  its own; and what a project installs into its own folder (`npm install`, a
  virtual environment). A command is recognised by how it is written, so one
  hidden in a script or put together while it runs is not. The same goes for
  recognising a command that deletes. After `source .venv/bin/activate` in a
  line, the `pip` of that line is taken for the project's own, also where
  entering the environment failed or stood in brackets.
- **A link into a protected place is asked about every time.** A link called
  `out` that leads to `~/.ssh` can be pointed elsewhere tomorrow, so your yes to
  it is for that call and is not remembered. Name the real place to be asked
  only once. When the link is only above the protected place
  (`/home/you/.ssh/config`, where `/home/you` is a link), your yes is remembered
  for the real place, and you are asked again if the link leads elsewhere. What was
  changed through such a link can be put back only by asking for it in the
  conversation. A link changed at the very moment a tool writes is not seen.
- **In a goal a deletion is judged by the paths it names**, from the folder
  the line is in at that moment. One whose paths cannot be read from the line
  (`rm -rf "$D"`, `rm -rf $(cat list)`, `cat list | xargs rm`) is asked
  about, also when it would have stayed in the goal's folder; so are `rm -rf
  "$PWD/build"` and a deletion in a `for` loop over names. Not seen, and so not
  asked about:
  - what a program or a script deletes by itself, and what a command deletes on
    another computer (`ssh host 'rm x'`);
  - a deletion that another program starts later: `echo 'rm x' | at now` or
    `| batch`, and others like them. These are not recognised as deleting
    outside a goal either;
  - commands that reach a shell in another way than straight from `echo`,
    `printf` or a text in the line: from a file or a program (`cat clean.sh |
    bash`, `cat list | parallel`), from brackets (`(echo "rm x") | bash`), from
    `<( )` (`bash < <(echo "rm x")`, `source <(echo "rm x")`), with signs
    written by their number (`echo -e 'cd x\x0arm y' | sh`), or as what
    another command writes out (`eval "$(echo rm x)"`, `bash -c "$(echo rm x)"`,
    and `iex $x` in PowerShell);
  - a folder changed by `time cd`, by `eval "cd ..."`, by a `cd` that fails or
    by a second value of the same variable;
  - where a link in the goal's folder leads (`rm -rf link/../x`, `rm */x`);
  - what empties or replaces files without a deleting command (`rsync
    --delete`, `mv x /other/y`, `> /other/x`), and a folder git is given in a
    setting (`GIT_WORK_TREE=/other git clean -fdx`);
  - on Windows, a folder changed by a batch file, a script or a command that
    does it on the side, when the deletion behind it has no switches (`call
    leave.bat & del x`), and in PowerShell `Remove-Item` on the line after a
    `|`.

  On Windows `rd /s /q build` and `del /q x` go without a question only in a line
  in which every command is one of `cmd`'s own that leaves the folder alone
  (`echo`, `dir`, `mkdir`) and every `cd` goes further into the goal's folder.
  After any program (`npm run build & rd /s /q dist`), `call`, `cd..` or `D:`, and
  with a value (`%X%`, `!X!`), you are asked, also when the deletion would have
  stayed inside: `npm` may be a batch file of the project, and one can change the
  folder. You are asked too when the output of such a line goes to a file outside
  (`del /q x > ..\y`), and when it would delete outside only because a `cd` in it
  fails. Without `/s` and `/q` a failed `cd` is still not seen, as above.

  On Linux the kernel also holds what the work on a goal may write, where it
  has Landlock and unless you have allowed everything. Outside the goal's
  folder and the output folders set for the project these stay writable: the
  temporary folders (`/tmp`, `/var/tmp`), the device files in `/dev`, and in
  your home folder what the tools keep there (`~/.cache`, `~/.npm`, `~/go`,
  `~/.cargo/registry`, `~/.local/share/uv`, and the settings and data of Godot
  and Unity). A deletion that is not seen can still reach all of these.
- **A very long command line is asked about, whatever it does** (on *Never,
  just record everything* only in goal mode and where a rule of yours asks).
  One over 64 KB is not read at all, and a shorter one that takes too much to
  read through, or in which more than fifty commands stand in front of each
  other, is not read to its end. Both are asked about as if they could
  delete anything and, where you made a rule about committing, as if they
  commit. This happens when a whole file is written out inside the command.
- **Private is about your words, not about every connection (from 1.6.0 the
  default for a new install).** In `private` no hosted model is asked, no
  coding agent that sends what it reads to its own service (Claude Code,
  Codex, Cursor's agent) is given anything, the web tools are not offered and
  your profile and memory go nowhere. What you tell it to send still goes: a
  mail through your mail server, a calendar change to your calendar's
  service, a call to an integration you connected. And with *May look things
  up about itself* on (a separate switch, on by default) it asks GitHub once
  a day whether a new version is out, reads the model list and downloads its
  own parts; that carries nothing about you. Both switches off is a machine
  that reaches nothing.
- **An upgrade keeps what may leave exactly as it was.** A settings file
  from before 1.6.0 that says `open` stays open; one that an earlier release
  had opened and that carries no privacy line (setup wrote such files) is
  read as open, as that release read it, and the line is written down once.
  Nothing is moved to private for you, and nothing is opened. To have the new
  default on an older install, switch *Private mode* on in Settings.
- **The assistant starts only the Ollama that setup installed.** A copy you
  installed yourself (the system package, the Windows app) is yours to run;
  it is used when it answers and never started, restarted or stopped. Where
  your systemd session keeps the service, the assistant asks it to start once
  when it opens and otherwise leaves it alone. Setup installs Ollama on
  64-bit Linux and Windows; on macOS you install it yourself. A model runner
  that a killed assistant's Ollama had started is ended with it on Windows
  and, on Linux, by Ollama itself when it is told to stop.
- **Some optional parts of setup may need the administrator password, and
  each card says so**: listening (on a machine without build tools),
  `xdotool`, `poppler-utils`, `ffmpeg`, `wireplumber`, `wireguard-tools` and
  the WebKit headers. Nothing the first answer needs is among them, and the
  first answer never waits for any of them.
- **"Local" means the Ollama address in your settings, wherever that is.**
  Private mode asks only the provider called local. With `OLLAMA_BASE_URL`
  set to another computer, your words go to that computer; and a model whose
  name Ollama itself serves from its cloud is answered there. The assistant
  does not check either. Leave the address as it is, and choose models that
  are downloaded, for a machine that keeps everything.
- **In private, the installed coding agents are still asked whether they are
  signed in.** The assistant runs `claude auth status` and `codex login
  status` to show their state; it hands them nothing. What those commands
  contact is theirs to say.
- **Closing privacy holds work already waiting.** A task on the Code page
  that was given to an agent or a model elsewhere keeps what it has done, to
  be accepted or turned down, and is handed nothing more; a project step
  that would have gone to such an agent goes to the next one that may take
  it. A reply already being written by a hosted model when you close it is
  not cut off.
- **A brain from before 1.6.0 with no settings file stays open.** One run
  with its settings in the environment, or whose file was removed, is read
  with the default it always had. Write `BRAIN_PRIVACY=private` or use the
  switch to change it. The assistant tells such a brain from a new one by a
  one-word file beside the database (`brain.born`); a database restored
  without that file and without its settings file is read as a brain from
  before. A settings file from before 0.4.0 that no release since could
  write to (a read-only folder) is read as open only where one of those
  releases is known to have run this brain.
- **The profile is sent with a hosted turn only by a line in the settings
  file.** `BRAIN_PROFILE_TO_HOSTED=1`; there is no switch for it in the
  window yet. A new install has it off.
- **The assistant's own Ollama may take up to a minute to answer at the
  first start**, and the window opens after it does or after that wait. One
  that does not start is said once in the log and not tried again until the
  assistant is opened again or Ollama is installed again. Installing Ollama
  again while one runs waits up to half a minute for it to stop first. A
  service file
  for Ollama of your own in `~/.config/systemd/user/ollama.service` is put
  back as it was if systemd does not take setup's; a copy of Ollama you put
  in `~/.local/bin/ollama` yourself is the place setup uses, so it is
  treated as setup's.
- **More tools are off until you switch them on (from 1.5.0).** Nine
  groups under System, More tools, each switched on by hand or by a profile
  that needs it. None of them is removed in 2.0.0: 1.5.0 said five might go
  (projects, hiring and games; originality checks; invoices and VAT;
  lessons and quizzes; subtitles) if they were not used, and since 1.6.0
  each of the five has a profile that switches it on, so they stay. The
  switch decides what the model is
  offered and may run; the Invoices & VAT and Learning pages work whether
  their group is on or off, and so does the Organisation page, but work
  started there (a hire, a project, a goal) cannot use the group's tools
  while it is off; the page says so. A group stays on after the
  upgrade only if this brain's own record shows one of its tools was asked
  for or run before: a brain whose record was emptied, or that used a group
  only through its page, starts with it off. A conversation and a paired
  device cannot switch a group on, and a program on this computer cannot do
  it through the assistant; the switch is the line `BRAIN_EXTRAS` in the
  settings file, which, like every setting there, a program running as you
  could edit, and which is read when the assistant starts. A skill you
  taught it under a name that is now a built-in tool's (`remind`, `install`,
  `teach`, `taught`, `read_mail`, `send_mail`, `calendar_read`,
  `calendar_write`, `voice_status`, `voice_setup`, `machine_status`,
  `machine_needs`, and from 2.0.0 `pdf_form`, `integrations`) is no
  longer offered until you rename it.
- **The count of calls holds names and numbers, and is as readable as the
  record.** It is sent nowhere, but like "What I did" it can be read by
  programs on this computer and by paired devices. It says which built-in
  tools were called and how often, by day; skills and integrations are
  counted together under one word each. "Empty the count" deletes it. It
  travels with a copy of the brain that you make.
- **The older tool names stay, in 2.0.0 too.** 1.5.0 said they would go in
  2.0.0. They were measured first: an older name is not offered to the
  model, so keeping it costs nothing in what the model reads, and removing
  it would break a skill, a rule or an automatic task that names
  `list_todos` or `remind_me`. So they still work, and the two tools 2.0.0
  folded keep theirs as well (`pdf_form_fields`, `fill_pdf_form`,
  `list_integrations`, `read_integration`, `activate_integration`,
  `acquire_integration`). A standing permission you gave for an older name
  (for example always allowing `put_in_the_diary`) still applies, because a
  call is carried out under that name whichever way the model asked for it.
- **One tool was removed in 2.0.0: `stop_leftover`.** The assistant lists
  processes left running and stops none; you stop one with the button
  beside it on the page What it runs on. A skill or a rule that names
  `stop_leftover` is told there is no such tool, a question for it that was
  still waiting when you upgraded ends with "the tool no longer exists"
  whichever way you answer, and a standing permission for it permits
  nothing. What it did before the upgrade stays in the record and in the
  count, where it is marked "Removed in 2.0.0".
- **Goal mode** works on its own and asks only before paying, sending or
  publishing in your name, deleting outside the goal's folder, changing the
  whole system, and before opening a protected file (keys, passwords, the
  vault). While it is on, that applies to conversation turns too, not only to
  goal work. Unless the assistant is set never to ask, a goal asks once at
  its start, on one card, for the programs its plan will install that are
  not on the computer yet (found by the names the plan uses); it installs
  only those, and anything else it tries to install for that goal is
  refused. A goal told no goes on without them. Switching goal mode on,
  opening privacy further, moving the quiet hours, the morning mail summary
  and the resources policy are changed only in the assistant's own window.
- **Everything allowed** ("never stop") means exactly that: nothing is asked,
  protected files included. Everything is still recorded under *What I did*.
- **Web pages are fetched without a proxy** while the check that keeps them off
  this computer and the local network is on. Behind a proxy that is the only
  way out, plain page fetching fails; reading a page in the full browser still
  uses the system's settings.
- **Reading a page in the full browser** checks the address before it opens it,
  but the browser then looks the name up itself; a name that changes its
  address in between is not caught there. Plain page fetching checks the
  address it actually connects to.

- **Rules are checked by what an action is and the words it carries**:
  sending, posting, commits, changing files, paying and deleting, the names,
  addresses and words a rule lists, and the days it names. A condition it
  cannot see ("clients", "late at night") makes a "never" rule ask you
  instead of stopping on its own. Clicks and typing in other programs are
  read from their words only. Standing instructions are noticed in English and
  Bulgarian.
- **The last look before sending** is applied to every email the assistant
  sends. A draft you send yourself with the Send button on the Mail page goes
  as you see it; use *Last look before sending* on the Writing page first.

- **Looking after the computer** (leftover processes, stopping them, and
  whether a restart is safe) reads Linux's own records; on Windows the card
  says it does not look yet. Goals that start themselves and the reading of
  places wait for the quiet hours and start in them by themselves, and so does
  a coding agent question held for them alone. The program checks for those
  questions at most every ten minutes, so one can start up to ten minutes
  after the window begins when the window was changed while it waited; it
  starts only while the program is running.

- **Using a program on a file (ImageMagick, FFmpeg, LibreOffice, GIMP) is
  Linux-only for now, and its fence has gaps.** The program is shut in by the
  kernel (Landlock for what it reads and writes, a seccomp filter for the
  network and for changing a file's permissions or dates), and Windows and
  macOS have other means that are not built yet: there the assistant says so
  and starts nothing. What the fence leaves open on Linux:
  - the program reads the system's own folders (`/usr`, `/etc`, `/opt`) and
    the names and arguments of running programs, as any program can;
  - it can learn the real path of the file it was handed, and (all but
    LibreOffice) ask whether another file exists, how large it is and when
    it was changed, without reading it;
  - it is not kept from using memory, the processor, or disk space in its
    own folder, for the time its recipe gives it. The result is copied to
    you, so it takes that much of your disk as well; one larger than 64 GB,
    or than the room left where it is to go, is not handed over;
  - on a kernel older than 6.12 a program tricked by such a file can stop
    your other programs (send them signals), and on any kernel it can reach memory that
    programs of your session share in the old System V way (all but
    LibreOffice, in both cases).

  LibreOffice is used only where an ordinary program may have namespaces of
  its own, which some systems switch off; the assistant says when that is
  why. There it may make local sockets, which it needs for its own helpers,
  in a temporary folder that is its own.

## Telling voices apart

- **"Answer only me" is not offered in this version.** The model that told
  voices apart (1.0.0 downloaded it when the feature was first turned on)
  was trained on recordings licensed for research only, so 1.0.1 withdrew it
  until there is one made only from recordings free for any use. Updating
  switches the setting off, and the assistant answers any voice that
  addresses it, as it did before the feature existed. Nothing is
  downloaded. The model, its runtime and a voice you taught it stay where
  1.0.0 left them and are not used; the Privacy page can forget the voice,
  and the files under the program's machine folder (`voice`) can be deleted
  by hand.
- **Documents 0.13 read only in part stay that way until they change.** 0.13
  could stop reading a long document in the middle. This version reads every
  document whole, but a document already read is read again only when it
  changes: save it again (any change) to have the rest of it read. The review
  queue 0.13 filled with readings of its own guides is tidied by itself, once,
  on the first start.

- **Two pieces of background work at once share one progress line.** When
  one finishes (for example a voice download while a folder is
  being read), the line is cleared, and the other's progress shows again only
  with its next step. The work itself is not affected.

## The voices it speaks in

- **The neural voices are Cori (the robot, the default, a British woman), LJ
  Speech (the woman, American) and Norman (the man, American).** Each was
  trained from scratch on recordings in the public domain, so they may be
  used for anything. There is no British man's voice with such a lineage
  yet, so the woman and the man are both American, to match each other.
- **The voices 0.13 installed are no longer used.** They were fine-tuned from
  recordings licensed for research only. After the update the new voices are
  fetched when the program first starts (about 190 MB, in the background,
  only while *May look things up about itself* is on), and a voice chosen in
  0.13 becomes the robot. Until they arrive it speaks in the system voice;
  with that setting off, *Voice (speaking)* shows as out of date and its
  Update button fetches them. The old files stay on the disk until you remove
  the part, and are never spoken with.
- **A spoken answer is short and can stop before its end.** What you ask by
  voice is answered in at most about two or three sentences, and nothing says
  that there was more. Ask in writing when you need all of it.
- **Bulgarian is spoken by espeak-ng**, the system's own voice, as before.
  Piper's Bulgarian voice is not installed: it too was fine-tuned from the
  research-only recordings. A Piper voice you add yourself is offered as you
  add it, under its own licence.

## Mail, devices, storage

- **Mail** is read over IMAP with TLS (port 993) and sent over SMTP, with an
  app password. Signing in with a Google or Microsoft account (OAuth) is not
  offered. Nothing is sent without your yes to the exact words.
- **The AI mark** is in the headers of every mail it sends
  (`AI-Disclosure: mode=ai-originated`) and in the properties of the PDF and
  Word documents it writes. Plain text, Markdown and spreadsheets have no
  place for it, and text you copy out of the page (a draft pasted into your
  own mail program, a translation) carries no mark: say it yourself where it
  matters.
- **Paired devices and the tunnel** work across one network and are tested
  there; using them across the internet has not been exercised. A device
  paired for talking can read and talk; changes are made at the computer.
- **One drive per brain.** A brain lives in one folder; when its drive fills,
  it is moved, not spread across drives.
- **A move that is killed or loses power leaves its copies.** The brain stays
  whole where it was until everything is copied and read back. What was copied
  by then stays in the new folder, which is then refused for having files of
  the same names: empty it, or choose another. A move that fails by itself
  takes its copies back. A brain with a link in it to a file or folder
  elsewhere is not moved; put the file or folder itself there first.
- **Every brain, copy and storage has its own number.** A brain is opened
  only when its copy's number, the storage it is on (the disk's serial and
  world wide name, the partition's and filesystem's UUIDs on Linux; the
  volume's GUID and serial on Windows; a network share by its server and
  export) and how far it was written agree with what this computer last
  saw; otherwise you are asked. Limits: on macOS, and on storage that has
  no numbers of its own (a RAM disk, some overlays), only the brain's and
  the copy's numbers and how far it was written are compared. A card
  cloned whole in the same card reader carries every number of the first
  card, and is told apart only when it is older. The brain's own marker
  names the storage it was last opened on, so a computer that never saw
  it compares that; a brain last opened by a version before 1.6.0 carries
  no storage in its marker, and such a computer opens it as before. A
  brain folder copied by hand to a new computer carries the old one's
  storage in its marker: the first start there asks once whether it is
  the brain, and remembers the answer.
  On Windows a clone written byte for byte keeps the disk's signature, and
  Windows may give it the same volume GUID and serial: it is then told
  apart only when it is older. A cheap stick that ignores the request to
  write its cache and is pulled out straight after a save can come back
  one step behind: you are asked once whether it is the brain.
  A stick or disk in an enclosure that gives no real serial is told apart
  from its clone by the enclosure's model and by the partition's size and
  start. Cloned whole onto another one of the same model, with the same
  partition, while the original is not plugged in, it carries every number
  the first one has and is taken for it: it holds what the first one held,
  so nothing is lost, and when the first one comes back it is the older
  one and you are asked; it is never written or merged by itself.
  A copy of the brain somewhere else with the very same numbers, written
  no further than the brain and holding nothing the brain does not (the
  folder copied by hand, a dated backup made each day, a backup stick, a
  clone of its drive), is its backup: it is never asked about and never
  holds the brain back. A copy written further than the brain, or holding
  anything written elsewhere (used on a laptop, say, however often; what
  the brain let go of since, a lesson tidied or a fact deleted, does not
  count; the newest things forgotten after a backup was taken, such as
  the last exchange, cannot be told from things said on the copy under
  the same numbers, so that backup is asked about once; and a copy
  written on a computer whose clock is behind, under numbers the brain
  forgot, can pass for a backup), is asked about at start, and holds the brain back while the
  assistant runs until you choose; the one chosen keeps its numbers, the other is given a copy
  number of its own when it is next opened. What was remembered for a
  folder is kept while its drive is out, and let go when the folder is
  there without a brain, or after 30 days. At start such
  a copy is looked for where this computer knew the brain and two folders
  down on every drive plugged in; one further down is found by the daily
  look or when its drive is plugged in, and the brain is then held back
  until you choose.
- **A brain moved while the assistant is open.** Nothing it saves makes the
  brain's folder again at the old place. If a folder was made there all the
  same (by a version before 1.6.0), the next start where the brain is now
  takes it in: what only it holds goes into the brain, and what it holds
  differently is kept in the brain's folder `.left-behind`, never over
  what the brain has. Only a folder holding nothing but what the assistant writes in a
  brain, all of it written after the brain moved away from there, is
  taken in; a folder with anything else (your own files, a link, a file
  from before the move) is left exactly as it is, and you are told. A
  folder made again by a version before 1.6.0 is, in practice, from before
  the move as far as 1.6.0 knows: it is reported, not taken in, and its
  files can be moved into the brain by hand.
- **A drive taken out and put back unnoticed.** On Linux 5.8 and later the
  brain's file is known by its device, its file number and the mount it was
  reached through, so the same drive put back, or a stick cloned from it,
  is noticed and the brain is opened again. On Windows, macOS and older
  Linux only the drive's serial and the file number are compared: a clone
  made byte for byte (same volume serial) put in while the first drive is
  out, between two looks at the drive, is taken for it.

## Business

For an office of the Business edition. The whole list, with what happens
instead, is in [the Business guide](business.md#what-business-does-not-do).

- **Signed, not encrypted.** Files in the office folder show who wrote them
  and whether they were changed; whoever can open the folder can read them,
  a waiting request for an approval with what its card says included.
- **The log shows what was written.** A line changed, moved, written by
  another key or missing from the middle is shown, and so is a log that got
  shorter than a computer remembers it. A line never written is not.
- **Approval rules catch what the assistant recognises** as one of the six
  actions: its own tools and the commands it knows. Not every way a command
  line or a script can send, change or delete.
- **Office rules are not switched off in the program**, and removing the
  office's file from the assistant's folder, or writing another over it,
  does not shed them. A person can still leave the office; when the office
  keeps a log that is written to it, at once or when the folder can next be
  reached (kept for up to 30 days).
- **That hold is as strong as the assistant's own lock.** What the
  assistant remembers about its office is encrypted with the key of its
  data, and that key is kept on the same computer, in the keyring of the
  person's user account. Somebody who takes the key there and edits the
  data with other tools can take the office out of it, and the rules with
  it, with no line in the log.
- **A licence key is taken out of what the program writes by its shape**
  when it is whole or wrapped over lines. A key broken up by plain spaces
  is not recognised by shape; the key this computer holds is still taken
  out by its exact text. A key cut short and followed on the next line by
  a word of exactly the missing length that ends in A, Q, g or w takes
  that word out with it.
- **An office folder that became a link to another place** is treated as
  away and is not followed, unless the place it leads to is the very same
  folder on its disk, as the system reports it, and holds the same office,
  signed by its key and no older than what the computer believes: then
  that is the folder's place from now on, and one line "folder moved" says
  so in the log. A copy of the office is not followed, however current.
  The check is made when each piece of work in the folder begins, not for
  every file within it. A folder that moved without such a path is away
  until it is back (see "The folder moved" in the Business guide). Shown
  on Linux; on Windows and macOS the same rule applies, not yet tried
  there.
- **The same folder, as the disk reports it.** A share mounted again under
  another name, a FAT or exFAT drive on Linux, a folder renamed to a longer
  name on a FAT drive on Windows, or a path longer than Windows' old limit
  of 260 characters can make the same folder look like another one: it is
  then not followed, and is mounted or mapped back where it was. The other
  way is rarer: on FAT, exFAT and ReFS drives, and for a writable btrfs
  snapshot shown inside the same network share, a copy put where a folder
  was removed can be reported as that folder, and is then followed when
  the link the office was chosen through is also pointed at it.
- **How long lines wait.** Up to 5000 of the office's own lines and up to
  5000 of what the assistant did wait for a folder that cannot be reached,
  and what a person who left still owes the log is kept for 30 days. Lines
  over a limit are counted in one line of the log instead.
- **Each computer's own clock.** Times in the log and on requests, and the
  end of the licence, go by the clock of the computer concerned. A seat
  whose office ended early is seen by the administrator from its last log
  line.
- **An old list put back.** A seat that was away while somebody was removed
  may believe an older list of the office put back by somebody who can write
  to the folder, until it sees the newer one.
- **"Private only" keeps to the model address** the person set as local and
  does not check that the address is this computer.
- **A paired phone** shows where the office stands, its rules and counts.
  Requests are listed and decided at the computer.
- **The office's key is on one computer.** It is not moved or copied, and a
  lost administrator's computer means starting the office again.
- **A test licence** works for at most 62 days.

## Languages

- The program and its built-in guides are in English and Bulgarian. Of these
  guides, installing, setting up, troubleshooting and this list are in both;
  the guides for developers and for making a release are in English only.
- With the page in Bulgarian, the menu and the pages behind it are in
  Bulgarian: Command centre, Models, System, Operations, The room, Teaching,
  Organisation, Tasks, Reaching it and Privacy among them, with the parts on
  What it runs on, the one-time recovery key notice and the status lines of
  the conversation. What still reads in English there is what the program
  shows as it came: model descriptions from the model library, the
  descriptions of capability packages and integrations, most jobs of the
  built-in classification below the ones the organisation chart uses, the
  names of programs and what they print about their own version. So do the
  details a tool or the model writes under a step, the rare error message
  from the server (shown after "That did not work:"), and, when no model
  answers, the plain list of facts the first introduction falls back to.
  Built-in skills are named in Bulgarian where they come with a Bulgarian
  description.
- Question cards are in Bulgarian on a Bulgarian page, around what they
  are about, which is shown as it will be used. Inside a card, what was
  written elsewhere stays as it came: the details of a proposed hire or
  project that the model wrote, facts a tool read (an error, a download's
  source), and the names of skills and programs. A question asked before
  1.1.0 is shown in English.
