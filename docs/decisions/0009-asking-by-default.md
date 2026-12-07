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
   (`atTheDeskOnly`). Goal mode and the other settings that widen it:
   decision 7.
7. **What widens it is the window's own, field by field** (decided 07.12,
   branch feat/goal-mode-key). `/api/settings` stays open by its path to
   programs on this computer, and the guard tests keep it open on purpose:
   a program may still set the name, the wake word, the voice, the sound
   and the rest, as before (their stub handler reads no body, so they test
   the route only; the comment in `desk_test.go` says so). In its handler,
   without the window's key (`Server.mayWiden`: the key, or a device
   elsewhere, which reaches the settings only with every right), a post is
   refused whole, before anything changes, when it would widen
   (`brain.Widens`), and read again under the lock the change is made under
   (if the settings changed between the two looks, privacy kept or closed
   and the sound may already be applied; nothing that widens is):
   - `goal_mode` switched on: the one consent to work on goals alone.
   - `privacy` opened further (private, research, open): more leaves the
     machine unasked (`Brain.UsePrivacyNoWider`, checked under the lock).
   - `quiet_hours` changed at all: the window decides when held questions
     answer themselves and held work starts by itself; with none, nothing
     is held. Moved to now, or cleared, it lets run what waited.
   - `mail_morning` switched on (`/api/settings/mail-morning`): the mailbox
     read and its server reached daily, nobody asked.
   Narrowing (goal mode off, privacy closed, the summary off) and the same
   values sent back, as the page sends the whole form, stay open.
   `/api/resources/policy` (what may be installed without asking, what may
   be spent) joins `fromTheWindowOnly` by its path. Left as they were, with
   why: the voice fields (`only_me`, `always_name`, `voice_match`,
   `always_listen`) and the wake word let more people speak to it, which a
   program here gains nothing from, since it can post to `/api/chat` itself
   and is asked like anybody; `auto_model` picks a local model; the calendar
   and mail servers are credentials, as `/api/mail` was before; rules,
   specialists' tools and skills keep asking as their tools ask. The
   window's refusal is said in the page's language (`desk.notHere`) on the
   settings, the mail and the resources pages.
8. **Goal mode asks once, at its start, for what it installs** (07.12).
   Under any setting but `everything` the project limits of ADR 0004 hold a
   goal's folder, and an install cannot say where it writes, so a goal
   stopped at its first install. Now, when goal mode is on, the brain asks,
   and the task has a project, the conductor reads the plan's steps for the
   recipes this program can install that are named there (id or title as a
   word of its own), are not here yet and need no administrator's password
   (a change to the whole system is one of goal mode's four questions,
   never allowed ahead) (`Brain.plannedInstalls`). If any,
   one card (`allow_goal_installs`, „Винаги се пита (инсталиране на
   софтуер)“, nothing lasting offered) lists each with its size and source,
   as a first step that waits on it, before any work. A yes is kept on the
   card and read into every turn of the goal and of the specialists it hands
   steps to (`Brief.Installs`, `Conductor.InstallsAllowed`): an
   `install_requirement` of exactly those recipes passes the project limit,
   in goal mode only. Every refusal rule stays: another recipe is refused as
   before, goal mode's four questions, the person's rules, protected files
   and a hire's own tools still apply, and a no skips the step with the
   person's words carried forward while the goal goes on without them.
   Nothing is installed by the yes itself; each install still goes through
   goal mode's checks when its step comes. The card is answered on the
   card only: not by `decide_waiting` (a conversation can be started by any
   program here, and a page read in it can ask for anything), and a card of
   that name that no goal's step waits on, or that another program put up,
   allows nothing. The goal's time starts at the answer, not when the card
   went up (`startsAfterTheAnswer`), so a goal answered the next morning
   still has its hours. Found on the way: a goal's folder
   sits in the brain's folder (`goals/`), which the brain rule of
   `protect` asks about, so every file a goal wrote was asked about on a
   brain that asks, and reported as high risk work under `everything`. The
   `goals/` folder is now the work, not the brain's secrets, like
   `knowledge/`: key files, ways back out, a project's own settings in
   either (`.pn-assistant/`: its folders, integrations and skills) and a
   link that leads back into the brain's folder (followed as far as it
   exists, also when the brain's folder is itself reached by a link) are
   still asked about; what a project's checks write as evidence
   (`.pn-assistant/evidence/`) is not. A folder dropped into `knowledge/`
   that carries its own `.pn-assistant/` is asked about there, the safe
   way round. A relative path is judged as written, as before.
9. **What another program may be made to do is the window's own**
   (decided 07.12, branch feat/programs-window-key; found by the review of
   the System screen). The posts under `/api/programs/` were kept from a
   device with fewer rights only (`changedAtTheDeskOnly`): a program on
   this computer could post `/api/programs/permit` with `allow` and hand
   the assistant a standing yes to start, type into or change any program
   here, itself among them, and post `/api/programs/resume` straight after
   its person pressed „Спри използването на други програми“; a device
   paired with every right could do both from elsewhere. Now, route by
   route:
   - `permit`: the window's key from this computer, and never from a
     device elsewhere, whatever the answer. `allow` widens; `ask` lifts a
     `never`, which widens too; `never` narrows, but it overwrites a yes
     given on the card, and whoever wants less done has Stop. One route,
     one rule, no reading of the body.
   - `resume`: the same. It undoes the person's own Stop.
   - `stop`: open as before, to a program here without the key and to any
     paired device (`awayMayDo`, `takesAwayOnly`): it only takes away.
   - `GET /api/programs`: read as before by programs here (the door
     serves it) and by paired devices.
   - `/api/approvals/{id}/always-program` („Винаги за <програма>“ on a
     waiting card, the other way to the same standing yes): from this
     computer it had the window's key already, as every answer on a card;
     a device paired with every right could still press it on the
     assistant's own card (start a turn that opens a program, then give
     the program a standing yes from elsewhere; found by the review of
     this change). Refused there now with nothing decided
     (`alwaysAtTheComputer`, said by the page as `desk.alwaysHere`), and
     the card a device reads offers no standing answer, neither this one
     nor the wider „Винаги, за всяка програма“ in its place
     (`ApprovalCard.ForADeviceElsewhere`, `this_once`, set on every card
     since decision 10). Approve and reject, this once, stay the device's.
   The prefix `/api/programs/` is in `fromTheWindowOnly`, so a post added
   under it later is the window's until decided; the two routes are named
   in `onThisComputerOnly`; `TestEveryPostAboutProgramsIsDecided` reads
   the routes from `server.go` and fails on one nobody decided. The page
   says the window's refusal with `desk.notHere` and a device's with the
   words it had.
10. **Only the window widens** (the owner's decision of 07.12.2026, „Само
   от прозореца“; same branch). Until now "the window's own" meant: from
   this computer, with the key. A device paired with every right was let
   through to the same routes by its token, so from elsewhere it could
   give a tool a standing yes, set the assistant to act without asking,
   switch a protection rule off, switch goal mode on or open privacy.
   Now a device elsewhere, whatever its rights, narrows only. A program on
   this computer without the key is refused as before (whole routes under
   `fromTheWindowOnly`, the settings field by field). Route by route and
   answer by answer, for a device elsewhere:
   - `/api/permissions/decide`: `refuse` (a never) is taken, over a yes
     too; `ask` is taken when it takes a yes back or changes nothing;
     `allow`, and `ask` on what is refused (it lifts the never), are
     refused. Read and written under one lock (`permits.Book.Narrow`).
   - `/api/permissions/freedom`: only toward asking more, in the order
     `ask`, `granted`, `important`, `everything` (`permits.AsksLess`,
     `Brain.UseFreedomNoWider`, checked under the settings lock). The same
     level sent back is not refused.
   - `/api/permissions/look-online`: off is taken; on, while it is off,
     is refused (it asks public servers unasked).
   - `/api/permissions/asking-notice`: taken; it ends a notice and changes
     nothing else.
   - `/api/settings` and `/api/settings/mail-morning`: the fields of
     decision 7 (`brain.Widens`) are refused when they would widen
     (`Server.mayWiden` is the window's key at this computer and nothing
     else now); every other field, and narrowing, as before.
   - `/api/protection`: a rule switched back on, a path added, an
     exception taken back are taken; a rule switched off, a path taken out
     or a file told to be fine refuse the whole post (`loosens`).
   - `/api/resources/policy`: refused whole. The policy is one document
     (an order, lists, thresholds, a budget) with no cheap reading of less
     and more, so a device changes none of it, narrowing included, and
     reads it as before. This is the one place where narrowing from a
     device is not possible.
   - `/api/approvals/{id}/approve|deny`: the assistant's own card, this
     once, as before. `always-program`: decision 9. Every card a device
     reads is marked `this_once`, so its page offers no „Винаги“ of either
     kind.
   - `/api/programs/permit` stays as decision 9 made it: the window's
     for every answer, `never` included. Whoever is away and wants less
     done with other programs has `/api/programs/stop`.
   - Already at this computer only: `/api/extras`, `/api/profiles`,
     `/api/integrations/`, `/api/signin/`, `/api/routines/`,
     `/api/outside/allow`, the actions and connecting a program.
   The refusal is the one the pages already say (`desk: "not the window"`,
   `desk.notHere`). `GET /api/permissions` says `narrow_only` to a device
   and the Permissions page then disables the choices that would be
   refused (a yes, lifting a never, a setting that asks less, looking
   online switched on).
   Not weighed here, and still a device's with every right, as before:
   pairing another device and the reach (`/api/pair/offer`, `/api/reach`,
   `/api/tunnel`), rules, skills, what a specialist may use, goals, the
   mailbox and its servers, model keys and which model answers, the
   places it learns from. Each can let more happen in some way; none sets
   what is asked. They are listed so the next decision has the list.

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
- Goal mode on any setting but `everything` meets the project limits that
  come back with it, and asks once at its start for its installs
  (decision 8). The end to end test of a goal runs under `everything` (no
  card), under `granted`, `important` and `ask` (one card, yes) and told
  no; its report no longer lists the goal's own files as high risk work
  done unasked, on purpose.
- An install a plan does not name is refused on a goal's project as
  before; a planner that names its tools is what gets them asked for.
- An online calendar entry, a command or a coding agent asked once can be
  allowed for good on the card or under Permissions, and then is not asked;
  sending, installing, removing and deleting are asked every time
  (`tools.Consenting`), whatever was allowed.
