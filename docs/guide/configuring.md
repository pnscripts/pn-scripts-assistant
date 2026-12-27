# Setting it up

Български: [configuring.bg.md](configuring.bg.md)

Everything is in the window. The terminal is for people who prefer one, and
nothing here is a step you are required to take at a prompt.

## The first run

Press the Ubuntu key, type the first letters of the name, press Return. Setup
opens by itself. It shows the [terms of use](terms.md) before anything else:
that it is an AI system whose answers can be wrong, what stays on this
computer, that it acts for you and that what it sends is marked. One button
accepts them, and until then it does nothing and downloads nothing. After an
update that changes them the assistant asks again. They stay readable on the
*What it runs on* page.

Then one screen asks what the assistant is for and names what this computer
still has to download, with the size of each part, all of it together and the
free space it needs. ***Download and continue*** is the only press needed;
nothing is downloaded before it. ***Continue without downloading*** opens the
assistant without a model: it says so over the conversation, and the same
button stays there and in *Settings*.

Behind *Details* are the choices for whoever wants them:

1. **Where the brain lives.** Any folder, on any drive. A memory on an external
   disk can be unplugged, carried to another machine and opened there: the
   program finds it by a marker file rather than by a remembered path. When
   setup is finished, what it has made so far moves to the folder you chose. A
   folder that already has a brain is opened as it is, with its own settings.
   A temporary folder, one inside the brain and one with other files under the
   same names are not used, and the assistant says why. With setup opened
   again beside a running assistant the folder does not change there; close the
   assistant and run `pn-scripts-assistant move` with the new folder.
2. **Which model does the thinking.** It looks for Ollama, says what is
   installed, and offers to install one that suits this machine. What it
   recommends depends on what it measured: cores, memory, and whether there is
   a graphics card.
3. **Keys, if you want them.** None is required. Without any key it works
   entirely on this machine, which is the default and the point.

Once, the window asks three short things. Each can be
skipped, and it does not ask again once you finished or skipped it:

1. **What it should help with.** Eight large cards with one line each, a
   search over all thirty profiles and *Show all 30 profiles*. A profile
   switches on the groups of tools its work needs; *I will choose later*
   starts with the smallest set. The Profiles page changes this at any
   time.
2. **A first task.** A few examples that fit what you chose. Pressing one
   puts it in the conversation's box for you to read, change and send;
   nothing is sent by itself.
3. **A phone, if you like.** See the next part.

A language switch is at the top of all three.

While a model is being downloaded, a card says how far it is, in percent.
A time is shown only when the speed has been measured for a few seconds,
never guessed. *Pause* stops the download and keeps what has arrived;
*Continue* carries on from there. *Details* shows the model's name and how
much has arrived. A model comes in parts that are named one after the
other, so the percent is of what is known so far; it does not go back, and
it reads 99 until the model is whole. A download that sends nothing for ten
minutes is stopped and said to have stopped; *Continue* carries on. The
quiet at the end, while the model is checked, is not counted as that. *Hide*
puts away the card of one that stopped. The card is in Settings too, under the models.

## Connecting a phone

A phone in the same home network can see the assistant and ask it. The
assistant stays on the computer, and so does its memory.

1. In the window, open Settings, find *Phone*, press *Connect* and then
   *Pair a device* (the first run's third step has *Show the pairing
   code* for the same). A QR code and a short code appear, with the time
   the code still works (three minutes from when it was asked for).
2. Point the phone's camera at the QR code and open the link. Or type the
   address written beside it into the phone's browser. When the computer
   has several network addresses, choose the one of the network your phone
   is on: each is listed with the name of its connection, and those of
   containers, virtual machines and tunnels come last.
3. The phone's browser warns that it does not know this address, because
   the assistant made its own certificate and no authority signed it.
   Compare the fingerprint the browser shows with the one in the window,
   then go on. A firewall on the computer may ask whether to let the
   program be reached; without that the phone finds nothing.
4. The phone's page has the code filled in when you came by the QR code,
   or you type it. Give the phone a name and press *Pair it*. Nothing is
   paired until you press.
5. On the computer, allow the home network (one button, in the same
   place). Until then the phone is paired but the assistant answers only
   on the computer, and the phone's page says so. Allowing it lets paired
   devices reach the assistant on every network this computer is
   connected to, not only the one at home.

What to know about the code and the link:

- The code travels in the part of the link after `#`, which a browser
  keeps to itself: it is not sent to the assistant as part of the address
  and does not appear in its log. The page takes it out of the address bar
  as soon as it loads.
- While a code is on the screen, and only then, the assistant listens on
  the network for the pairing page alone. Everything else is refused to a
  device that is not paired. When the code is used, taken back or runs
  out, it stops listening again, unless you allowed the network.
- Anyone who can see the screen, or a photo of it, in those three minutes
  can pair a device from your network. Hide the code when you are done; a
  paired device you do not know can be removed in the same place.
- A phone paired from the first run may read and ask, and cannot change
  settings. Settings pairs with the rights you choose.

Not there yet, and the phone's page says so: notifications and approving
from the lock screen, the phone's own microphone, scanning the code from
inside the page, and working without the computer. To have the page on the
home screen, use your browser's *Add to Home screen*.

## Afterwards

`pn-scripts-assistant setup` opens the same wizard. Or use the System tab in
the window, which has the same settings one at a time, plus:

- **Privacy**: `private` (nothing leaves), `research` (search queries only),
  `open` (hosted models allowed). A new install starts on `private`, and
  setup recommends it; an install that was here before 1.6.0 keeps what it
  had, whatever that was. Widening it is a switch in this window (and the
  same question in setup, while setup is open): a conversation, a paired
  device and a program asking through the assistant cannot. The choice is
  kept in the settings file, which a program running as you could edit, like
  every setting there. With a key for a
  paid service typed in and privacy on `private`, the key is kept and not
  used, and setup says so; set privacy to `open` to use it. Claude Code,
  Codex and Cursor's agent are given work only in `open` as well, because
  each sends what it reads to its own service. In open mode, your messages and the memory
  recalled for that turn are sent to the hosted provider you chose; the memory
  database itself stays on your machine. In `private` and `research` no memory
  leaves. `private` is about your words: with *May look things up about
  itself* on (a separate setting, on by default), the program may still
  download its own parts, such as a voice replaced by an update. Those
  downloads carry nothing about you; switch that setting off
  for a machine that must not reach the internet at all.
- **When to ask you** (Permissions): *About anything new* by default: what
  you have not allowed waits for your yes, and sending, installing programs
  and deleting are asked every time. *About everything* asks about every change;
  *Only about what matters* writes files without asking (their earlier version
  is kept so it can be put back; not its own settings or files that start
  programs) and asks about the rest as *About anything new* does;
  *Never, just record everything* acts without asking. Everything it does is
  written down whichever you choose. A brain from before 1.6.0 that was never
  set otherwise moves to *About anything new* once and says so.

  These are two separate settings and neither moves the other. Allowing the
  assistant to act on this machine does not let anything leave it, and opening
  privacy does not give it a free hand here. They were one switch until
  September 2026, which meant exactly those two surprises.
- **The microphone**, which is off until you turn it on, and the voice, which
  is on.
- **The applications menu**, if you built the program yourself rather than
  installing the package. Installed from the package it is already there and
  the button says so.
- **What is on this machine**: every language, engine, editor, coding agent,
  browser and tool it found, with its version and whether it is ready. This is
  the same list the assistant is given when it answers, so the panel and the
  program cannot disagree about whether Godot is installed.
- **Quiet hours for heavy work**: a window such as 22:00 until 07:00. Outside
  it, a coding agent whose paid allowance is being spent faster than it
  renews (judged from what the agent itself last said about its allowance)
  is not started on its own: the question says until when the work waits,
  and your yes starts it anyway. When nothing else would have asked about
  it (your permissions, a rule, full access), the question also says it
  starts by itself when the window begins, and it does, unless you answered
  first; what it said appears in the conversation it was asked in. Whatever
  you changed while it waited is checked again then: a permission now set to
  ask or never, or a rule that asks about it, leaves it to you. With the
  allowance on pace, inside the
  window, or with no window, nothing waits. Work nobody asked for at that
  moment waits for the window whatever the allowance, and starts in it by
  itself: goals set to start themselves (the goal says "waits for your
  quiet hours" and when it starts; "Work on it" starts it at once) and the
  reading of the places it learns from (the Places card says so; "Read some
  now" reads at once). Work already under way when the window closes is
  finished, not stopped. In the settings file it is
  `BRAIN_QUIET_HOURS=22:00-07:00`.

## Switching something off

Everything found is available; nothing has to be enabled. If you would rather
the assistant left something alone, press **Do not use** beside it in *What is
on this machine*. That takes away the tools that depend on it too (switch off
Godot and it stops offering to build Godot projects), and the permissions panel
says which decision put a capability out of reach, rather than leaving you to
guess between a privacy setting and your own.

It is one line in the settings file, empty until you write in it:

```
BRAIN_TURNED_OFF=godot,service:openai
```

## Switching more tools on

Some groups of tools are off until you ask for them (from 1.5.0): projects,
hiring and games; originality checks; invoices and VAT; lessons and quizzes;
subtitles; pictures and video; controlling the computer; a browser signed in
as you; administrator rights. Switch one on under **System**, in the card
**More tools**. It is one line in the settings file, empty on a new
installation:

```
BRAIN_EXTRAS=computer,pictures
```

The names are `development`, `originality`, `books`, `study`, `subtitles`,
`pictures`, `computer`, `browser` and `admin`. Nothing said in a
conversation changes this line.

## Settings that live in the environment

For the few things that have to be decided before the program starts:

| Variable | What it does |
|---|---|
| `PN_SCRIPTS_ASSISTANT_DATA_ROOT` | use this folder as the brain, instead of the remembered one |
| `PN_SCRIPTS_ASSISTANT_ADDR` | the address to serve on, e.g. `127.0.0.1:9000` (`BRAIN_ADDR`, its name before 1.0.2, still works) |
| `OLLAMA_BASE_URL` | where Ollama is, if not `http://127.0.0.1:11434` |

## The settings file

`brain.conf`, inside the brain's own folder rather than beside the program,
because it describes *this brain* and not this installation: move the drive to
another machine and the settings go with it. It is readable only by you, and so
is the database beside it.
