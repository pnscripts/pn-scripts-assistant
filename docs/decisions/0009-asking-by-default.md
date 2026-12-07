# ADR 0009: Asking by default

**Status:** accepted · **Date:** 2026-12-07 · **Supersedes:** the freedom
default of ADR 0007 (decision 1, `freedom everything`, and the freedom line of
decision 4). Privacy `open`, `BRAIN_CONFINE=0` and everything else in ADR 0007
are unchanged.

## The request

The product rule of interface 2.0 and the usability notes of 06.12.2026: every
action with consequences waits for its person's approval, and what cannot be
taken back (sending mail, writing to an online calendar, installing or
removing software, deleting, anything that leaves the machine) is asked by
default. The Settings board „Кога да ви питам“ offers three choices, „За
всичко“, „За новото“ and „Само за важното“, with „За новото“ selected.

Found while building the Day screen (interface 2.0 step 4): a new brain was on
`everything`, so a calendar entry for somebody's online calendar was written
with nobody asked, and the screen had to say so instead of the board's „Всяко
записване чака вашето да“.

## Decision

1. **A new brain starts on `granted`** („За новото“): what its person has not
   allowed waits for their yes. Sending (mail, a draft), installing or
   removing software or a model, a command that deletes, runs as root or stops
   programs, a remote integration and the other `tools.Consenting` calls are
   asked every time, whatever was allowed. `config.Default`, setup's
   `RECOMMENDED` and setup's fallback say so.
2. **The board's three choices, and the fourth kept.**

   | page (EN / BG) | `BRAIN_FREEDOM` | what asks |
   |---|---|---|
   | About everything / За всичко | `ask` | every change |
   | About anything new / За новото (default) | `granted` | every change not allowed by a standing or this-run yes; consent calls always |
   | Only about what matters / Само за важното (new) | `important` | as `granted`, except a file the program writes or edits, its earlier version kept for undo first, runs without asking (`tools.PutBackFreely`) |
   | Never, just record everything / Никога, само записвай всичко | `everything` | nothing (ADR 0007), for whoever chooses it |

   `important` is decided in `permits.Book` exactly like `granted`, because
   the book sees a tool's name and not its call; the agent loop, which sees the
   call, lets through only what can be put back (`agent.Loop.PutBackUnasked`),
   in work no more than medium. Never there (the review of this change): a
   path that is not absolute, the brain's own folder (its settings, its
   standing yes answers in `permissions.json`, its protections), the
   program's settings folder, shell profiles, programs started at login,
   services, git hooks, programs on PATH (`~/.local/bin`, `~/bin`), the
   program itself and its machine folders, `.gitconfig`, editor start files,
   desktop launchers, Python start files (`.pth`, `sitecustomize.py`), `.ssh`
   and `.gnupg`, the system's folders, a link to any of them (also through
   folders the write would make), and a file whose earlier version cannot be
   read or is over 20 MB. If keeping the earlier version still fails at the
   moment of writing (a full disk), the write goes ahead, as undo always did. A write there is a command run later or permission given to
   itself. Undo keeps the last 60 versions for up to 14 days; an older one
   is gone, which the page says. Every other path that asks the book (a task's steps
   share the loop; held questions, the Day screen's sentence) reads it as the
   stricter `granted`, which can only ask more. Critical work, a protected
   file, consent, rules, goal mode and another program's request still ask.
3. **What is not asked, on purpose.** Reading never asks (a page, a search, a
   mailbox): what may leave the machine is privacy's question, not this one.
   The assistant's own records (notes, its diary, reminders, to-dos) are
   `Safe` and are not asked, as before.
4. **An upgrade keeps a choice.** A new key, `BRAIN_FREEDOM_CHOSEN`, is
   written `1` by a choice under Permissions (`Brain.UseFreedom`) or in setup
   (`saveFreedom`), and `0` otherwise. A settings file without it is weighed
   once by `config.LoadFrom`, after the ADR 0007 step, on the file's own value
   (never the environment's):
   - `ask` or `granted`: somebody chose it, because nothing wrote either by
     default since ADR 0007. Kept, marked chosen.
   - A word the program does not know already reads as `ask`; moving it to
     `granted` would ask less, so it is kept and marked like a choice.
   - `everything`, or nothing: every brain got `everything` whether or not
     anybody chose it, and no record tells the two apart. Moved to `granted`, line by line like ADR 0007 (every other
     line, secret and the file mode kept), with `BRAIN_ASKING_CHANGED=1`.
   A read-only file reads as moved for the run and is written at the next
   save. While `BRAIN_FREEDOM` is set in the environment the notice is not
   shown, because for that run nothing changed; it stays owed in the file. After that whatever its
   person sets is left alone.
5. **The notice, once, in plain words.** While `BRAIN_ASKING_CHANGED=1` the
   window shows one line above every screen: „От тази версия асистентът пита,
   преди да действа: всичко, което не сте позволили, чака вашето „да“. Досега
   действаше, без да пита.“ with „Изберете кога да пита“ (opens Permissions)
   and „Разбрах“. Either ends it (`POST /api/permissions/asking-notice`), and
   so does choosing a setting. Going back to acting freely is a choice in the
   select, never a button on the notice.
6. **How much it asks is the window's own.** `/api/permissions/` (the
   setting, a standing yes or never, the notice) and `/api/protection` (which
   files are asked about) join `fromTheWindowOnly`: until now a program on
   this computer could post `{"level":"everything"}` and then ask through the
   door with nothing asked. Both were already refused to devices elsewhere
   (`atTheDeskOnly`). **Open:** goal mode is switched in `/api/settings`,
   which the guard tests keep open to programs on this computer on purpose;
   whether goal mode should be the window's own is a separate decision.

## Consequences

- With freedom other than `everything`, `Brain.Unbounded` is false, so the
  limits ADR 0007 lifted are back for a new brain exactly as they are for
  anybody who chose `ask` or `granted` before: project work held to its
  folders, a hire's tool list, integration grants, protected files asked,
  Claude Code and Codex in their own sandboxes. `BRAIN_CONFINE` still decides
  them under `everything`.
- The owner's own brain, on `everything` since ADR 0007 by upgrade, is moved
  to `granted` with the notice; choosing „Никога, само записвай всичко“ under
  Permissions puts it back, marked as his choice.
- The Day screen's „Всяко записване чака вашето да“ is now true on a new
  brain, computed as before (`Brain.calendarAsks`).
- **Open:** goal mode on any setting but `everything` meets the project
  limits that come back with it: an install that cannot say where it writes
  is refused on a project, so such a goal stops at its first install. The
  end to end test of a goal sets `everything`, as it was written for.
- An online calendar entry, a command or a coding agent asked once can be
  allowed for good on the card or under Permissions, and then is not asked;
  sending, installing, removing and deleting are asked every time
  (`tools.Consenting`), whatever was allowed.
