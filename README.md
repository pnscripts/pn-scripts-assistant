# PN Scripts Assistant

[![CI](https://github.com/pnscripts/pn-scripts-assistant/actions/workflows/ci.yml/badge.svg)](https://github.com/pnscripts/pn-scripts-assistant/actions/workflows/ci.yml)
[![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/go-1.26-00ADD8.svg)](clients/go.mod)

PN Scripts Assistant is a [PN Scripts](https://pnscripts.com) product ([product page](https://pnscripts.com/marketplace/pn-scripts-assistant)).

A personal, self-learning AI assistant that runs entirely on your own machine.

One binary. No database server, no container runtime, no cloud account. It
remembers what it learns about you, and what it learns stays here.

For Ubuntu 24.04 or newer and Windows 10 or 11 (64-bit Intel or AMD); the
version and what changed in it are in the [changelog](CHANGELOG.md). What it
does not do yet is written down in
[known limits](docs/guide/known-limits.md)
([на български](docs/guide/known-limits.bg.md)).

## What it does

- **Terms you accept once.** The first time it opens it shows its
  [terms of use](docs/guide/terms.md)
  ([на български](docs/guide/terms.bg.md)) before anything else: that it is an
  AI system whose answers can be wrong, what stays on this computer, that it
  acts for you, and that what it sends is marked. One button accepts them;
  until then it does nothing. After that it behaves as an assistant and does
  not keep repeating it. Mail it sends carries an `AI-Disclosure` header and
  the PDF and Word documents it writes say "AI-generated" in their
  properties, as article 50 of the EU AI Act asks; the words you approved are
  left as they are.
- **Answers with memory.** It recalls what it already knows about your projects
  and documents, and uses that to answer, so "where does that project live"
  gets a real path rather than a guess.
- **Learns on its own.** It scans your code and documents, and proposes things
  worth remembering after conversations. Anything it inferred waits for you to
  approve; anything it can verify against the disk promotes itself.
- **Acts.** It can read files, list directories, run commands, search and read
  the web, and control a smart home. Out of the box it asks before it changes
  anything you have not allowed, and every time before it sends mail,
  installs or removes a program with its own tools, or runs a command it
  recognises as installing, as deleting or as one that cannot be undone (goal mode, which
  you switch on yourself, has an agreement of its own). Everything it does is written
  down, and a file it changed can be put back. The Permissions panel has four
  settings: ask about everything, about anything new (the default), only
  about what matters, or never.
- **Writes, proofreads and translates, in English and Bulgarian.** Proofreading
  is done by rules, offline, each correction with its reason; a tone and a
  word limit are checked too, and a rewrite is shown as changes before it is
  kept. Files are translated into new files with their layout (Word,
  OpenDocument, subtitles, Markdown), following your own glossary, and
  checked for terms, numbers and links that did not survive.
- **Reads scans and writes spreadsheets.** Text in scans and photos is read on
  this machine (Tesseract or a local model that can see); tables become real
  `.xlsx` files and workbooks are read with their numbers.
- **Sorts your mail and drafts replies.** New mail is sorted from its headers
  (suspicious, needs a reply, people, newsletters), and replies wait as drafts
  until you press Send on each one.
- **Plans.** To-do lists, the diary, reminders and your online calendar
  (CalDAV) in one "what is next", in time order.
- **Teaches.** The built-in study skills (a study plan, quizzes and
  flashcards, explaining a concept, planning a lesson) work in any
  conversation. The older lesson and quiz tools, with practice questions
  marked by rules and the missed ones coming back, are switched off by
  default from 1.5.0: System, More tools, "Lessons and quizzes".
- **Looks things up properly.** A research report from the best sources it
  can find, with a number after every claim, and every sentence checked
  against the source it cites; any text with numbered sources can be checked
  the same way.
- **Answers your customers from your own words.** Replies come from your
  answer book and your business documents; what only you can decide (a
  question your words do not answer, a refund, a price you never gave) is
  marked, and nothing is sent until you say yes.
- **Calculates with your tables, and checks every total.** Budgets and sales
  in .csv, .xlsx or .ods are worked out with exact arithmetic (the model
  never adds anything up), and every total is checked a second way, including
  the sheet's own.
- **Explains invoices and VAT.** The built-in skills on Bulgarian VAT,
  invoices and bookkeeping explain the rules in a conversation. The invoice
  register and the month's VAT (information, not tax advice; nothing is ever
  filed) are switched off by default from 1.5.0: System, More tools,
  "Invoices and VAT". The Invoices page and everything already in the
  register stay as they are.
- **Fills in PDF forms.** Into a new file beside the form, any language drawn
  with a font that has it, every value read back before it is saved.
- **Follows skills.** 152 built-in skills in English and Bulgarian, the skill
  folders of other agents on the computer (SKILL.md, as Claude Code keeps
  them) and your own, each with a switch; a skill is offered only when your request matches it, and
  anything it changes still asks you first.
- **Says where answers came from, and what it did.** Answers list their
  sources by number; a page lists every action with who did it, which model and
  why, and whether anything left the machine; every capability can be switched
  off under Control.
- **Draws what it knows.** The interface renders a live map of memory, built
  from real embedding similarity, not decoration.
- **Listens and speaks.** Conversation mode hears you until you stop talking,
  answers, reads the answer aloud, and listens again. Both halves are local.
- **Offers what you use, and counts it.** The model is offered 58 built-in
  tools by default (95 with every group on), where 1.4.1 offered 121 and
  1.6.0 offered 62: a small
  local model chooses better from a short list, and reads it faster. Tools
  that did one job under several names are one tool now (the diary,
  reminders and to-do lists were eleven and are four; PDF forms and
  integrations were six and are two); the
  older names still work, in 2.0.0 too, so skills and rules you taught it
  keep working. Nine groups are switched off until you switch them on under
  System, More tools, or choose a profile that needs them: projects, hiring and
  games; originality checks; invoices and VAT; lessons and quizzes;
  subtitles; pictures and video; controlling the computer (seeing the
  screen, clicking, typing); a browser signed in as you; administrator
  rights. A group you had already used before upgrading stays on. Only you
  switch one on, in the assistant's own window: nothing said in a
  conversation can. The page What it runs on shows how often each tool is
  called: a name and a number, counted on this computer and sent nowhere,
  never what was asked or answered. No group is removed in 2.0.0: each of
  the five that 1.5.0 said might go has a profile that switches it on, and
  a group with a profile stays.
- **Hires and equips experts** (off by default from 1.5.0, see above). "Hire a game-development expert", "hire an
  electrician to help me plan this installation": it proposes who, what they
  may and may not touch, what the machine needs (with size, source, licence and
  cost), and who else is needed, and hires nobody until you say so. Advisory
  and regulated work never touches anything, and says which licensed person
  takes over.
- **Starts and builds projects** (off by default from 1.5.0). "Make me a Tetris game" asks where, chooses
  the engine from what you asked and what this machine can really do, and shows
  the whole plan. Once you approve, the work is confined to that folder (by the
  kernel, not only by checking arguments), its settings live in `.pn-assistant/`
  beside the code, and it is finished only on fresh evidence: the latest check
  passed after the last change, a run that did not fail, a picture that shows
  something.
- **Chooses how work is done** (for those projects). Who writes the code (Claude Code or Codex on
  your subscription, or a model on this machine) is decided per piece of work,
  subscriptions first, switching before a limit is hit and falling back when a
  service is signed out or out of allowance, with every decision and switch
  recorded. How much of a subscription is left is shown only when its service
  says. Checking, running and building are this program's own work with the
  engine, never a model's word. See
  [ADR 0005](docs/decisions/0005-choose-how-work-is-done.md).
- **Follows your rules.** Say "always…", "never…" or "ask me before…" and it
  proposes a rule in your words, kept only when you say yes. Rules are read
  before every answer and checked before anything is sent, posted, committed,
  changed, paid or deleted; a rule that forbids an action stops it and says
  which. Every email it sends gets a last look first: what the reader
  already sees, filler, repetition, slips, a placeholder left in.
- **Asks other coding agents.** Claude Code, Codex or Cursor's agent, signed
  in with your account, can be given one task in a folder you choose (only
  reading, changing files there, or full access, which is asked every time),
  and the answer comes back with every file it changed.
- **Looks after the computer.** "Can I restart?" is answered from the machine
  (a waiting kernel and its DKMS drivers, installs, running and unpushed
  work); processes left running whose job is over are listed, and you stop
  one yourself on the page What it runs on (the assistant looks and stops
  nothing: from 1.5.0 it no longer offered to, and 2.0.0 removed the tool
  `stop_leftover`); after a power cut it says so and parks what
  it was doing.
- **Integrations, gated.** MCP servers, approved one by one, granted per agent
  and per project, confined to their own folders, with every call recorded. See
  [ADR 0004](docs/decisions/0004-hire-equip-and-confine.md).
- **Claude Code, Claude Desktop and Cursor can ask it.** Add
  `pn-scripts-assistant mcp` to one of them and it can ask the running
  assistant whether a program is installed here, in which version, and what
  was removed; put it a question it answers in words with the model on this
  computer; or search what it remembers about you. Nothing changes anything.
  Claude Code run without a window can also put its own permission
  questions to you in the assistant's window (`--permission-prompt-tool`):
  the assistant answers none of them, and the answer given on the card
  there goes back.
  They can hand it things too: a thing to remember (which waits for your
  yes in the window), a reminder, a line for a to-do list, a message for
  you on a card or aloud, and the name of an action you wrote for them to
  run. One button on the Programs page connects Claude Code or Claude
  Desktop, after showing you the file and the entry it would write.
  Each of these is off until you allow it on the Programs page, by its own
  switch, and every question is on the record with the name of the program
  that asked. The switches and the answers on cards are given in the
  assistant's own window only: a program on this computer cannot give them
  by posting to the assistant itself, and a paired phone does not answer
  what another program asked for. Started without a window (`serve`), the
  assistant prints a link that works once for the browser tab that decides.
- **Uses the MCP servers you already set up.** Servers set up in Claude
  Desktop, Claude Code, Cursor or VS Code are found by themselves and listed
  under Integrations. Import one with a button and approve it before it runs;
  its key is sealed, and it follows its entry there: removed there, it stops
  at once; changed, it asks you again.
- **Signs in to MCP servers that need an account.** A server elsewhere that
  asks you to sign in gets a "Sign in" button on its card; the sign-in page
  opens in your own browser only when you press it, your password stays
  there, and the access is kept sealed and sent to that one server only.
  Where the service does not let programs register, the assistant names
  itself with its own client document, or takes a client you made by hand
  ("Use my own client"). A server that needs you on a page of its own shows
  that page's whole address first and opens it only on your press. A
  sign-in reaches no nearer than its server: a server elsewhere cannot send
  it to this computer or into your home or office network.
- **Knows which programs you have, and asks what it may do with each.** On
  Linux and Windows it keeps a list of the installed programs with their
  versions and notices installs, updates and removals within seconds. Each
  program's card on the Programs page says whether it may start it, type and
  click in its windows or run it as a command: Ask me, Always (for that
  version only) or Never. One button stops every use of other programs.
- **Uses your programs for one thing with a file.** "Resize holiday.jpg to
  800 pixels wide and save it as holiday-small.png" uses ImageMagick, FFmpeg,
  LibreOffice or GIMP from a recipe written beforehand, never a command of
  its own. You are asked first; your file is only read, the result is a new
  file, and the program is shut in without network while it works (Linux).
- **Asks your own Claude about your files.** "Ask Claude to summarise
  notes.md and save the summary as summary.md" gives one question and only
  the files you name to your own Claude (Claude Code signed in on this
  computer, or the Anthropic key you typed into the assistant). Every
  hand-off is asked, the question shows exactly what goes, and the answer is
  saved only as a new file.
- **On your phone, as an app.** A phone you connect in Settings reaches
  the assistant in your home network: it can keep it on the home screen,
  tell you when an answer is ready, take what you say through its own
  microphone and send a photo into the conversation. To install it the
  phone has to trust your computer, which has no name on the internet, so
  the computer makes, when you ask, a certificate able to vouch only for
  home network addresses. No account, no relay, no notification service of
  Google or Apple. From outside the house: the built-in WireGuard tunnel.
- **Keeps heavy work for the quiet hours.** Set a window (for example 22:00
  until 07:00) and goals that start themselves, the reading of the places it
  learns from and a coding agent that is spending its allowance too fast wait
  for it; one press or your yes starts any of them at once.
- **Stays out of the way.** Ten seconds after you stop touching the window
  it goes calm, and a minute later it rests: no timers, no animation, one
  quiet connection that wakes it when something happens. Measured on four
  cores with no graphics card: in use about 30 % of one core, calm about
  6 %, resting about 2 %, minimised under 0.5 %; CI fails if any of these
  or the memory it holds grows past its budget.

## Privacy

A new install is private: the model runs on this computer, the web is not
read, and your profile and memory go to no service
([ADR 0011](docs/decisions/0011-private-by-default.md)). Setup recommends it
and says what each wider choice sends; opening it is one switch in Settings,
in the assistant's own window (and the same question in setup, while setup is
open); a conversation, a paired device and a program asking through the
assistant cannot press it. The choice is kept in the settings file, which a
program running as you could edit, like every setting there. An install that
was already here keeps exactly what it had: an upgrade never changes what may
leave, in either direction. Since 1.6.0 it also asks before it acts: whatever
you have not allowed waits for your yes, and sending, installing programs and
deleting are asked every time ([ADR 0009](docs/decisions/0009-asking-by-default.md)).
Nothing is confined and everything is recorded
([ADR 0007](docs/decisions/0007-everything-allowed.md)).

| mode | what leaves the machine |
|---|---|
| `private` (default for a new install) | **nothing of yours**: local model, local embeddings, no web, no hosted model, no coding agent that sends what it reads to its own service |
| `research` | search queries and the pages it reads; conversations and memory stay here |
| `open` | your messages, the memory recalled for that turn and, with the line `BRAIN_PROFILE_TO_HOSTED=1` in the settings file (there is no switch for it yet), your profile go to the hosted provider you chose; Claude Code, Codex and Cursor's agent may be given work; the web may be read |

Private is about your words. What you ask it to send still goes where you
send it (a mail goes through your mail server), and with *May look things up
about itself* on (a separate switch, on by default) it still asks whether a
new version is out and downloads its own parts, which carries nothing about
you. Switch that off as well for a machine that must reach nothing.

| setting | default | what it does |
|---|---|---|
| `BRAIN_FREEDOM` | `granted` | asks about what you have not allowed (*About anything new*); `ask` asks about every change, `important` only about what cannot be put back, `everything` about nothing. An upgrade keeps a choice; a brain that only had the old default `everything` is moved to `granted` once and says so |
| `BRAIN_CONFINE` | `0` | `0` lifts every limit below; `1` puts all of them back |
| `BRAIN_PRIVACY` | `private` | what may leave (the table above); only the window's own switch widens it |
| work privacy (`resources/policy.json`) | `cloud_preferred` | with privacy `open`, Claude Code, Codex and hosted models are preferred for project work; otherwise the work stays with a model on this computer |

With `BRAIN_CONFINE=0` and freedom `everything` (chosen under Permissions), none of these stop or ask:
installing software or a model, sending mail, a permanent hire, switching an
integration on (switching it on approves it), project work outside its folders
or the kernel sandbox around it, a hire's tool list, an integration granted to
somebody else, protected files such as keys and mail folders, and addresses on
this machine or the local network. Claude Code runs with
`--dangerously-skip-permissions` and Codex with
`--dangerously-bypass-approvals-and-sandbox`.

**What is kept:** a tool its owner refused by name stays refused, what he
switched off (`BRAIN_TURNED_OFF`) stays off, and every tool call is still
written down with what it was given and what came back. Files it overwrites are
still kept so they can be put back.

**What that means:** in open mode your messages, the memory recalled for a turn
and `profile.md` are sent to the hosted provider you chose; the memory database
itself stays on your machine. With nothing confined, a web page the assistant
reads can try to talk it into reading a key and sending it somewhere, and
nothing stops to ask. Set `BRAIN_CONFINE=1` (or privacy to `private`) on a
machine where that matters.

**What it keeps about you is encrypted at rest** so that only this program
can read it ([ADR 0008](docs/decisions/0008-every-permission-and-sealed-at-rest.md)):
conversations, memories and their embeddings, the record of every tool call,
reminders, tasks, the profile, the voiceprint, integration credentials, the
secrets and your name in `brain.conf`, and the log. It uses AES-256-GCM with a key
kept in this computer's keyring (Secret Service, DPAPI or Keychain; a 0600 key
file where there is none). The first time, you are shown a **recovery key**
once: the brain's drive travels and the key does not, and on another computer
the brain opens only with it. This protects the drive, copies and backups,
other users and other machines; it does not protect against a program running
as you, which can ask the same keyring.

Root is asked for, not taken: `run_as_admin` has the system show its own
password dialog (polkit, UAC) each time.

An unrecognised privacy value is still treated as `private`, because the safe
reading of a typo is the strict one.

**Everywhere it connects to on its own is written down**, with a reason beside
each entry, in [`clients/internal/outside/outside.go`](clients/internal/outside/outside.go),
and a test reads the whole program and fails if an address is written into it
that is not on the list. That list documents; it blocks nothing at run time.
There is no telemetry and nothing reporting to this project. Addresses its owner
asks for (a page, a mail server, an integration) are his and are not listed.
With a Pro licence key typed in, the program asks Freemius about that key
about once a day (below); without one it never does.

## Requirements

- [Ollama](https://ollama.com) with a model that answers and a model for
  memory; setup downloads all three after one press, which names each part,
  its size and the free space it needs (how large: *What it needs* below)
- For the native window: `libwebkit2gtk-4.1-dev` and `libgtk-3-dev` (Linux);
  on Windows the Microsoft Edge WebView2 runtime (part of Windows 11) and
  `WebView2Loader.dll` beside the program, which both Windows downloads carry
- For speech: any of `speech-dispatcher`, `espeak-ng`, or `piper`
- For listening: [whisper.cpp](https://github.com/ggml-org/whisper.cpp) with
  `whisper-cli` on your PATH and a model of 50MB or more

None of it is required. The assistant reports what it cannot do rather than
refusing to start, and controls for capabilities that are missing are not shown
at all. The first run checks for all of this and offers to install what it can;
the package does not carry a separate checker, because the program is one.

### What it needs

Measured on 14.12.2026 on four processor threads with no graphics card and
31 GB of memory (Ollama 0.34.0; the method and every number are in
[ADR 0012](docs/decisions/0012-default-models-for-1.6.md)):

| | The system reports 8 GB to under 16 GB (sold as 12 or 16 GB) | It reports 16 GB or more (sold as 24 GB or more), no graphics card |
|---|---|---|
| The program | 10 MB (the `.deb`; 11 MB the Windows installer) | the same |
| The model that answers | `llama3.2:3b`, 2.0 GB | `qwen2.5-coder:7b`, 4.7 GB |
| The model for memory and documents | `bge-m3`, 1.2 GB | the same |
| Memory the two models hold while it works (a window of 8,192 tokens) | 4.1 GB | 6.4 GB |
| Reads / writes a short prompt, tokens a second | 205 / 5.1, and 113 / 6.7 measured again | 92 / 5.7 |
| Tool turns right (12 need a tool, 6 need none) | 17 of 18, and 15 measured again | 18 of 18: it writes its 12 calls out as text, and the program reads each back into the call |
| Bulgarian answers right | 22 of 30, and 21 measured again | 27 of 30 |

The two measurements of `llama3.2:3b` show how far these numbers move from
one run to the next on a computer that is doing other things as well.

A question with tools offered is about 4,000 tokens to read the first time,
so on this computer the first answer of a conversation takes minutes
(2 minutes 57 seconds measured with `llama3.2:3b`, 5 minutes 16 seconds with
`qwen2.5-coder:7b`, 79 seconds of that loading the model from a USB disk;
other work was running beside both), and a later one as long as the part of
it that changed takes to read: from half a minute to two and a half minutes
with the 7B model, two to a little over three minutes with `llama3.2:3b`,
which reads its tools again with every question. A graphics card, or a
hosted model, are what change the order of magnitude: see *Speed, honestly*
below.

Setup picks the column from the memory the system reports, which is a
little less than the computer was sold with: one sold as 16 GB gets the
first column, and one sold as 8 GB reports under 8 and gets `llama3.2:1b`
(1.3 GB). With a graphics card it installs `qwen2.5:7b` (4.7 GB). Neither of
those two was measured here. Setup lists the other models with their sizes
and says which fit. These are the models earlier releases installed too: the
newer ones measured (`qwen3:4b`, `qwen3:8b`) were not clearly better on this
computer, and `qwen3:8b` is in setup's list for whoever wants it. An install
from before 1.6 keeps the models it has: the update downloads nothing and
changes nothing.

### One Ollama setting worth checking

```
OLLAMA_HOST=127.0.0.1:11434   # not 0.0.0.0, see Privacy below
```

This brain binds to loopback and refuses to do otherwise, but it sends every
conversation and every recalled memory to Ollama. An Ollama on `0.0.0.0` is
unauthenticated and reachable by anything on your network, which undoes the
careful part.

Earlier versions of this page asked for `OLLAMA_MAX_LOADED_MODELS=2`, so that
embedding a question would not put the chat model out of memory. Measured on
Ollama 0.34.0 with its defaults, on this computer made to report the memory
of one sold as 8 GB and as 16 GB: the chat model and `bge-m3` stay loaded together and the chat model is
not loaded again. The assistant's own Ollama is started with room for three.

## Installing it

Two systems: Linux (Ubuntu and Debian) and Windows. On Ubuntu it installs as
a package and draws its own window; on Windows it installs for your account
and opens in its own window too (Microsoft Edge WebView2, falling back to your
browser where WebView2 is missing). There is no macOS download.

| System | Install (once) | Updates |
|---|---|---|
| Ubuntu 24.04+ | the one line below, or `sudo apt install ./pn-scripts-assistant_<version>_amd64.deb` | Software Updater, with everything else |
| Windows 10+ | run `…-windows-setup.exe`; no administrator password | the assistant says when one is out; **Update now** installs it |

Ubuntu, the one line (adds the assistant's signed apt repository, then installs):

```bash
sudo wget -qO /etc/apt/sources.list.d/pn-scripts-assistant.sources https://pnscripts.github.io/pn-scripts-assistant/apt/pn-scripts-assistant.sources && sudo apt update && sudo apt install pn-scripts-assistant
```

The `.deb` adds the same repository when installed by hand (from 0.12.0).
Both: [installing.md](docs/guide/installing.md) · [на български](docs/guide/installing.bg.md).

Nothing is signed (there is no Windows certificate behind this), so Windows
refuses the first open and takes one extra click to pass.
[installing.md](docs/guide/installing.md) says exactly which click.

### On Ubuntu

Ubuntu 24.04 or newer, on a 64-bit machine. Download
`pn-scripts-assistant_<version>_amd64.deb` from the
[releases](https://github.com/pnscripts/pn-scripts-assistant/releases) and:

```bash
sudo apt install ./pn-scripts-assistant_*.deb
```

`apt` pulls in the libraries the window needs (the package says which ones,
having been asked of the binary rather than remembered) and puts **PN Scripts
Assistant** in the applications menu with its icon.

To check what you downloaded is what was built:

```bash
sha256sum --ignore-missing -c SHA256SUMS
```

### Checking that a download is genuinely ours

A checksum proves a file matches a published number. It does not prove the
number came from here, so every released file also carries a **provenance
attestation**: a statement, signed by GitHub with a key nobody here holds,
binding that file to this repository, the workflow that built it and the commit
it was built from. Check any download with nothing installed but the GitHub
CLI:

```bash
gh attestation verify pn-scripts-assistant_*_amd64.deb --repo pnscripts/pn-scripts-assistant
```

Nothing is signed with a code-signing certificate: an Apple one and a Windows
one cost money every year and identify a company, and this project has neither.
That is why the attestation is here: it is free, it needs no secret, and it is
the one form of "this really is the file that workflow built" that can honestly
be offered. [SECURITY.md](SECURITY.md) says the same and what else is not there
yet.

### Building the packages yourself

```bash
make release
```

That formats, vets, runs every test, builds the `.deb`, checks it from the
outside with `lintian`, and writes `SHA256SUMS` beside it in `build/packages`.
It needs `libgtk-3-dev`, `libwebkit2gtk-4.1-dev`, `dpkg-dev`, `fakeroot` and
(for the check) `lintian`.

Or just the binary, without a package:

```bash
CGO_ENABLED=1 go build -C clients -trimpath -o ../build/pn-scripts-assistant ./cmd/pn-scripts-assistant
```

`CGO_ENABLED=0` builds too: on Linux you get the assistant without a native
window, reachable in any browser at `127.0.0.1:8790`. The Windows build needs
no cgo for its window; `bash scripts/build-packages.sh windows` puts the
WebView2 loader beside it.

## Running it

Press the Ubuntu key, type the first few letters of its name, and press Return.
The first run opens setup. It shows the terms of use, asks what the assistant
is for, and names what this computer still has to download, with the size of
each part. **Nothing is downloaded before you accept the terms and press
*Download and continue*.** *Continue without downloading* opens the assistant
without a model, and the same button stays in Settings.

From a terminal, the same thing:

```bash
pn-scripts-assistant
```

If it is already running, that brings the existing window forward rather than
starting a second copy: one assistant per brain, and the second says where the
first is answering. `pn-scripts-assistant serve` runs it without a window, for a
machine with no desktop; the address is printed when it starts.

A few things worth knowing:

| | |
|---|---|
| Which copy is this | `pn-scripts-assistant version` |
| Everything it can do from a terminal | `man pn-scripts-assistant` |
| Where the data is, and how much | `pn-scripts-assistant status` |
| Why it did not start | `~/.local/state/pn-scripts-assistant/logs/pn-scripts-assistant.log` |
| Somewhere else | `PN_SCRIPTS_ASSISTANT_ADDR=127.0.0.1:9000 pn-scripts-assistant` |

Everything else is in the window. The terminal is for people who prefer one.

## Updating and removing it

On Ubuntu new versions come through Software Updater (`sudo apt update &&
sudo apt upgrade` does the same). On Windows the assistant says when a new
version is out, and **Update now** downloads the installer, checks it against
the release's `SHA256SUMS`, installs it and opens the assistant again. It asks
GitHub's public releases page once a day and sends nothing about you; the
switch is on the *What it runs on* page, and on Ubuntu `pn-scripts-assistant
update --check` asks from a terminal. Updates keep everything learned.

After an update, close the assistant and start it again if it was running:
the copy that was running keeps the old program until it is restarted, and
other programs that ask it are told so.

Removing the program leaves the brain alone, deliberately: years of somebody's
memory should not go with an `apt remove`:

```bash
sudo apt purge pn-scripts-assistant           # the program and its apt repository file
rm -rf ~/.local/share/pn-scripts-assistant    # and the memory, if you mean it
rm -rf ~/.config/pn-scripts-assistant ~/.local/state/pn-scripts-assistant
```

If the brain was moved to another drive, `pn-scripts-assistant status` says
where it is before you remove anything.

## Where the data lives

The brain finds itself. It looks for a `.brain-root.json` marker across mounted
drives, so the data can live on an external disk, be unplugged, reattached at a
different path, or moved to another computer; nothing is pinned to a machine.
With no marker anywhere, it creates one under
`~/.local/share/pn-scripts-assistant/data`. A brain made before the program was
renamed from PN Brain stays where it was, in `~/.local/share/pn-brain`, and is
still found there.

Settings live beside the data in `brain.conf`, not beside the program, because
they describe *this brain* rather than this installation.

It writes down where the brain was (`last-root.json` in your settings
folder) and believes that note only when it names the brain it says,
somewhere that is not a temporary folder, a copy or the trash. Otherwise it
looks: the home folder, every drive plugged in and the folders in
`PN_SCRIPTS_ASSISTANT_SEARCH_PATHS`, to a bounded depth, never through a
link and without changing anything it looks into. It follows a brain you
moved by its id and contents (never a backup of it), waits for a drive that
is not plugged in, and when two brains could be yours it asks, with each
one listed, rather than guess or make an empty one. `pn-scripts-assistant
where` shows what it would open and why; every note it replaces is kept for
30 days and `where --undo` puts the last one back.

What you say goes first to a journal on this computer
(`~/.local/share/pn-scripts-assistant/journal`), flushed to the disk, and
then into the brain, so a drive pulled out mid-conversation loses nothing:
the conversation goes on and the journal is written into the brain when the
drive is back. The journal holds conversations and messages; anything else
the brain learns while its drive is away is not kept. Once a day it looks
for moved brains and skills at the lowest priority, within 5 % of one core
and 150 folders a second, and only while you are not using it. Drives are
noticed through the system's mount table, not through UDisks, so nothing
else has to be running.

What it costs, measured on 14.12.2026 on four threads with a home folder of
57 600 files: a start whose note is believed reads one small file and adds
nothing that can be measured (`status` took 0.13 s either way); a start that
has to look adds 0.4 s and 0.4 s of processor time, reading no more from the
disk than the cache already held. The daily look is held to its budget by a
test that fails when it takes more.

## Talking to it

Type in the box, or use your voice. Three controls appear in the Engine panel,
and only when the machine can actually do them:

- **Microphone**: which input to listen through. Worth setting: the system
  default is often an empty analog jack rather than the microphone you own.
- **Read replies aloud**: answers are spoken as well as shown.
- **Conversation mode**: listens until you stop talking, answers, speaks, and
  listens again, until you switch it off.

Silence detection calibrates to your room at the start of every turn, because a
fixed threshold is either deaf in a quiet room or triggered by a fan in a noisy
one.

**Spoken turns can use the same tools as typed ones, under the same permission
setting.** What was said decides whether tools are offered, not how it arrived:
small talk is answered without them either way, and a request is
understood in Bulgarian as well as in English. A Bulgarian verb that is also
a past tense („оправи") counts as a request only where a request stands, so
a plain story („Той оправи колата") is not taken for one. A spoken request
that changes something waits for your yes like a typed one, and is recorded
like any other; only with Permissions set to *never* does it change
something without stopping to ask.

If it does not hear you, `pn-scripts-assistant mic-test` reports the three numbers that make
that answerable: your room's noise floor, what therefore counted as speech, and
how loud you actually got.

## Speed, honestly

On a CPU with no GPU this is slow, and the shape of the slowness is worth
knowing. Measured on four cores for 1.6 (the table under *What it needs*): a
typed question with tools offered is about 4,000 tokens, some 2,600 of them
the descriptions of 15 to 18 tools, and inside a prompt that long
`llama3.2:3b` read about 40 tokens a second and wrote 4.5, well under what
it reads on a short one. Prompt size is therefore very nearly the whole reply time,
which is why the program keeps the start of the prompt the same from turn to
turn: what the model has already read it does not read again.

A turn answered without tools, which is most small talk and much of what is
said aloud, takes around 40 seconds. A turn that needs tools takes longer,
spoken or typed, because tool schemas add roughly 530 tokens to the prompt. Trimming what is sent
helps and has limits; the floor is the hardware. A GPU, or `open` mode with a
hosted model, are the only things that change the order of magnitude. In
`open` mode your messages and the memory recalled for that turn are sent to the
hosted provider you chose; the memory database itself stays on your machine.

## Commands

The interface does everything; these exist for people who prefer a terminal.

```
pn-scripts-assistant                    run the app: serve, and open the window
pn-scripts-assistant serve              serve only, without a window
pn-scripts-assistant status             where the data lives and what is in it
pn-scripts-assistant where              which brain opens and why, and every brain found  (--undo, --history, --compare)
pn-scripts-assistant ingest <dir>...    learn about the projects and documents in a folder
pn-scripts-assistant ingest --browser   learn which websites you use (domains only, never URLs)
pn-scripts-assistant promote            turn validated lessons into durable knowledge
pn-scripts-assistant tidy               clear what is not worth remembering out of the queue
pn-scripts-assistant mic-test           listen once and report what the microphone heard
pn-scripts-assistant drives             where the brain could live, and how much room is left
pn-scripts-assistant move <dir>         move the brain to another drive, verifying every byte
pn-scripts-assistant rewrite-paths      repair stored paths after a move, then re-embed
pn-scripts-assistant copies             where copies of the brain are kept, and copy now
pn-scripts-assistant places             the drives and folders it learns from  (--read)
pn-scripts-assistant menu               put it in the applications menu  (--remove to take it out)
pn-scripts-assistant setup              choose the drive, the model and the keys again
pn-scripts-assistant version            which copy of the program this is
```

`man pn-scripts-assistant` has all of them, with the files and the environment
variables.

## How it is built

Go, and a SQLite file. Vectors are stored as float32 blobs and similarity is
computed in process: exact, and fast enough at this size that an index
would be a dependency bought for nothing.

Nothing else has to be running for it to start: no database server, no
container runtime, no background stack. The program, one file of memory, and
whichever model you point it at. How it came to be built this way is in
[docs/ROADMAP.md](docs/ROADMAP.md).

## The rest of it

На български: [инсталиране](docs/guide/installing.bg.md),
[настройка](docs/guide/configuring.bg.md),
[условия за ползване](docs/guide/terms.bg.md),
[когато нещо не е наред](docs/guide/troubleshooting.bg.md),
[известни ограничения](docs/guide/known-limits.bg.md),
[издание Business](docs/guide/business.bg.md).

| | |
|---|---|
| [Installing, updating, removing](docs/guide/installing.md) | the package and what it puts where ([на български](docs/guide/installing.bg.md)) |
| [Setting it up](docs/guide/configuring.md) | the first run, privacy, environment ([на български](docs/guide/configuring.bg.md)) |
| [Terms of use](docs/guide/terms.md) | what you accept the first time it opens ([на български](docs/guide/terms.bg.md)) |
| [Models](docs/guide/how-it-thinks.md) | which one answers, and why the second question is faster |
| [When something is wrong](docs/guide/troubleshooting.md) | the log first ([на български](docs/guide/troubleshooting.bg.md)) |
| [Known limits](docs/guide/known-limits.md) | what it does not do yet, written down ([на български](docs/guide/known-limits.bg.md)) |
| [The Business edition](docs/guide/business.md) | an office for a company: the folder, rules, approvals, the library, the audit log ([на български](docs/guide/business.bg.md)) |
| [Working on it](docs/guide/developing.md) | building, tests, expectations |
| [Making a release](docs/guide/releasing.md) | `make release` |
| [What changed](CHANGELOG.md) | between versions, in the terms you would notice |
| [Decisions](docs/decisions/) | why things are the way they are |
| [Audits](docs/audit/) | what was measured, and when |
| [Security](SECURITY.md) | the trust model, how to report a fault, and what is honestly not there yet |
| [Contributing](CONTRIBUTING.md) | what a change is expected to carry |
| [Code of conduct](CODE_OF_CONDUCT.md) | short, because a long one would not be read |

## How this project checks itself

Stated here because "trust me" is not a thing a program that reads your files
gets to say.

- **Every push and every pull request** runs formatting, `go vet`, the whole
  test suite under the race detector, a build for each system it claims to
  build for, `govulncheck`, and the `.deb` put through `lintian`:
  [ci.yml](.github/workflows/ci.yml).
- **Every released file** is built by a workflow on the system it is for, is
  published with its SHA-256, and carries a signed provenance attestation
  anybody can check.
- **The package is reproducible.** The same commit built on a GitHub runner and
  on the maintainer's desktop produces a byte-identical `.deb`, so you can
  check out that commit, run `make package`, and compare, rather than trusting
  a published number.
- **Every action in CI is pinned to a commit**, not to a tag somebody could
  move, and only the job that publishes a release can write anything.
- **`main` requires those checks to have passed**, and refuses force-pushes and
  deletion.
- **The audits in [docs/audit/](docs/audit/)** use a fixed vocabulary
  (VERIFIED, IMPLEMENTED, NOT VERIFIED, BROKEN), so what was measured is
  distinguishable from what was merely written. They are the maintainer's own;
  nobody independent has audited this, and that is said rather than left to be
  assumed.
- **Three dependencies**, each with a reason written down, and no new one
  without another.

## Pro

Everything above is free and stays free. **PN Scripts Assistant Pro** adds
three things:

- **Five ready automatic tasks** for running a small business: a weekly
  invoice summary, overdue invoices with a polite reminder drafted for each,
  a month end list for the accountant, subscriptions and bills due next
  month, and a Friday review of the week. Each runs like any automatic task:
  whatever would send or change something waits for your yes.
- **A workbook for the accountant**: a period of invoices and VAT kept as an
  .xlsx file in your documents folder (the VAT by rate with the result, the
  sales, the purchases). A working list with the same numbers as the
  Invoices screen, not a VAT return.
- **Notes away from home**: when a connected phone cannot reach the
  computer, the app keeps what you write and puts it on your list the next
  time it can. Until then a note lies in the phone's browser as typed.

The phone app itself (home screen, notices, microphone, photos) is free.

- **Getting it:** Settings, *PN Scripts Assistant Pro*, then *Yearly* or
  *Monthly*. Pro is a subscription. The Freemius checkout opens in your browser with
  the price and any VAT. [Freemius](https://freemius.com) is the seller: it
  takes the payment, mails the invoice and the licence key, and handles
  refunds and renewals at [users.freemius.com](https://users.freemius.com/).
- **Activating it:** paste the key from the mail into the same card and press
  *Activate*. It is typed in the assistant's own window at the computer.
- **What is sent:** the key, a hashed id of this computer (never the machine
  id itself), the program's version and "PN Scripts Assistant on Linux"
  (Windows, macOS) as the device's name. Nothing about you or your files.
- **Without the internet:** Pro keeps working for 14 days after the last good
  check, and 3 days past a subscription's end so a renewal can be learned.
  A cancelled or refunded licence ends Pro at the next check.
- **Moving to another computer:** *Remove from this computer* frees the
  key's place; activate it on the other one. A brain folder carried to
  another computer asks for the key there.
- **When Pro ends**, the automatic tasks you made from the Pro templates stay
  yours; only setting up new ones from those templates needs Pro.

How it is built, and the options it was chosen from:
[ADR 0010](docs/decisions/0010-pro-through-freemius.md). The program holds no
secret key: only the public ids of the product and the plan.

## Business

For a company whose people each have the assistant: the **Business edition**
joins them into one office. The office sets rules that reach every
assistant, asks for a second person's yes before the actions it chooses
(sending, posting, committing, changing files, buying, deleting), shares a
library of documents and skills, and keeps a signed audit log of what each
assistant did, never of what was said or answered. Approval rules catch what
the assistant recognises as one of those actions (its own tools and the
commands it knows), not every way a command line can send or delete.

- **No server.** An office works through one folder the company already has
  (a network share, or a folder its own tool keeps in step). Every file in it
  is signed, not encrypted: whoever can open the folder can read it. Nothing
  about the office is sent to PN Scripts.
- **It needs a licence key from PN Scripts**, issued to the company against
  an invoice and checked on its own computers, with no internet needed. For
  a key or an offer write to office@pnscripts.com; the current price is on
  the [product page](https://pnscripts.com/marketplace/pn-scripts-assistant).
- **Nothing free is locked.** Everything above works without a key, with an
  office or without. Pro is for individuals and is not part of Business.
- **Its source is here to read**, in `clients/internal/business`, under
  the [Elastic License 2.0](clients/internal/business/LICENSE), not MIT.

How to use it: [the Business guide](docs/guide/business.md)
([на български](docs/guide/business.bg.md)). How it is built, the options it
was chosen from and its limits:
[ADR 0013](docs/decisions/0013-business-edition.md).

## Licence

MIT, see [LICENSE](LICENSE), for everything in this repository except the
folder `clients/internal/business`. What is MIT is yours to read, run, fork
and sell.

`clients/internal/business` is the Business edition and is under the
[Elastic License 2.0](clients/internal/business/LICENSE), with PN SCRIPTS EOOD
as the licensor: you may read, build, audit and test it; the Business
functions need a licence key from PN Scripts, and the key check may not be
moved, changed, disabled or circumvented.
The packages and installers are one build and carry both.
