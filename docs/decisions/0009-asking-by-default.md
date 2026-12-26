# ADR 0009: Asking by default

**Status:** accepted · **Date:** 2026-12-07 · **Supersedes:** the freedom
default of ADR 0007 (decision 1, `freedom everything`, and the freedom line of
decision 4). Privacy `open`, `BRAIN_CONFINE=0` and everything else in ADR 0007
are unchanged. (The privacy default changed afterwards, in
[ADR 0011](0011-private-by-default.md).)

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
   without the window's key (`Server.mayWiden`: the key at this computer
   and nothing else since decision 10; when this was decided a device
   paired with every right passed too), a post is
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
   `desk.notHere`); to a device it carries `from: "elsewhere"` beside it
   since decision 11. `GET /api/permissions` says `narrow_only` to a device
   and the Permissions page then disables the choices that would be
   refused (a yes, lifting a never, a setting that asks less, looking
   online switched on, a tool switched back on).
   Not weighed here: decision 11 takes the switches among them, and lists
   what is still left as it was.
11. **Switching back on is the window's too** (08.12.2026, same branch;
   the fourth review of decision 10). The owner's rule is one sentence:
   what lets the assistant do more is given in its own window; a paired
   device, and any other program on this computer, only narrow (stop,
   take back, lower, switch off). Decision 10 kept the settings that say
   how much is asked. Beside them stood switches a person sets to "less",
   which a program here without the key, and a device paired with every
   right, could put back with one post. Each is judged in its handler by
   `Server.mayWiden` (the window's key at this computer, nothing else),
   answer by answer, and the narrowing half stays open to whoever reached
   the route before:
   - `/api/environment/off`: off is taken; back on, for a tool or a part
     of the machine that is off, is refused. Looked at under the settings
     lock, by the name as the list is read (either case, spaces around
     it). On for what is on changes nothing and is not refused.
   - `/api/upkeep/notice`: off is taken; on, while it is off, is refused
     (the program then asks a public server once a day, nobody asked, as
     `look-online` does).
   - `/api/organisation/agents/{name}/state`: suspended and retired are
     taken; `active` for one that is not working, or for a hire for one
     task (it would outlive the task), is refused.
   - `/api/settings/skills/{name}`: off is taken; on, for a skill that is
     off, is refused.
   - `/api/rules/{id}`, `/switch` and `DELETE`: a rule that is kept,
     switched on and a „никога“ or an „питай ме първо“ stops an action or
     asks about it however much else is allowed (`rules.Check`), so
     switching it off, changing it (no cheap reading of stricter and
     softer in a person's words) and removing it are refused. A new rule,
     a proposal kept or declined, a rule switched on, and every change to
     an „винаги“ rule, a proposal or a rule that is off, as before.
   - `POST /api/organisation/agents` for somebody already here (it is
     written straight away): refused whole when it lets them do more
     (`Server.widensAgent`), judged as what they may use is worked out
     when they are given work (`team.Settle`: their own lists and their
     seat's), not by the fields the post names. Back to work from
     suspended or retired; a hire for one task made permanent; a tool
     more (no limit where there was one, or a tool the settled list did
     not hold); something gone from what is never theirs to do, their own
     or their seat's, so a seat or a job changed is read by what comes of
     it. Names are compared letter for letter, as `tools.Listed` matches
     them, so a never rewritten in other letters is a never taken out.
     The same lists sent back, a tool fewer, no tools at all
     (`["none"]`), a never more, suspending, and the title, brief and
     model, as before. Somebody new is a proposal as before; anybody may
     make and decline one.
   - `POST /api/team/{name}/reset` and `DELETE
     /api/organisation/agents/{name}` for a specialist that shipped: its
     file is removed and what shipped takes its place, so they are
     refused when what shipped may do more than what is there now
     (`resetWidens`): a suspended one, or one whose tools the window
     narrowed. Removing a hire stays open.
   - `POST /api/organisation/hire/{id}/confirm`: the yes that takes
     somebody new on, with tools of their own, is refused; the proposal is
     not spent by the refusal and the window confirms it. The same yes on
     a card (`confirm_hire` under `/api/approvals/`) had the window's key
     from this computer already; a device elsewhere rejects it and no
     longer approves it (`handleDecision`), and it is not approved in
     words either ("approve what is waiting" in a conversation, which any
     program here and any paired device can start: `Brain.PendingActions`
     leaves it out and `DecideAction` refuses it by number; rejecting it
     in words stays). Among the assistant's own cards this is the one a
     device does not approve "this once": what it gives is not once.
   - `POST /api/organisation/units` and `/units/{name}/reset`: refused
     whole. A seat's tools and nevers hold for whoever sits in it, and a
     unit is one document with no cheap reading of less and more; with the
     resources policy this is the second place where narrowing from a
     device is not possible.
   - `POST /api/copies/use`: refused whole. Which brain is opened next
     decides every setting, rule and standing answer at once.
   The switches kept outside the settings file (a skill, a specialist, a
   rule) are looked at and written under one lock (`Server.switching`,
   taken after the body is read), for the reason the protection has one,
   below.
   One thing under all of this, found by the review of this decision.
   The settings file and a specialist's file are read back a line at a
   time, and both were written with whatever a value held. A line break
   in a text field therefore wrote lines of its own: the name of a thing
   switched off, sent as `x\nBRAIN_FREEDOM=everything`, set the assistant
   to act freely at its next start through a post that only switched
   something off; a persona that ended in `\nstate: active` put a
   suspended specialist back to work; a title with a line of dashes cut
   the header short, tools and nevers lost with it. Both writers now put
   every value on one line (`Config.oneLine`, by the kind of each field,
   so a setting added later is covered; `team.Save` with `flat`), a name
   in a specialist's list is one word, and `/api/environment/off` takes
   the name of one thing (no comma, no control character, 128 bytes
   at most: they share one line, and a line too long to read back would
   keep the program from starting; the number of names is not capped,
   so very many of them still can, which widens nothing). What is read back is what was judged.
   The first-run setup writes the same file with a writer of its own
   (`setup/server.go`); it was not changed here.
   Three things of decision 10, put right by the same review:
   - **The lock on the protection.** `/api/protection` read what was in
     force, judged the post and saved it in three steps. A device that
     sent the exceptions as they stood passed the look; when the window
     took one back between the look and the save, the device's save told
     that file to be fine again. Looked at and written under one lock now
     (`protect.Change`; `Learn` and `Forget` go through it too).
     Loosening (a rule off, a path of the person's out, a file told to be
     fine) stays the window's; tightening stays open to a device.
   - **How much it asks is compared as the brain reads it.**
     `permits.AsksLess` compared the level in the settings file as
     written, and `Brain.Freedom` reads it in either case with spaces
     trimmed: with `Everything` written by hand the brain acted freely,
     the comparison read it as `ask`, and every level a device chose,
     asking more among them, was refused as asking less. It never let a
     device widen; it kept it from narrowing. Both sides are read the
     same way now.
   - **Who was refused.** A device was told „Не може от тази страница…
     затворете PN Scripts Assistant и го отворете отново“, the sentence
     for a browser at this computer. The refusal now says
     `from: "elsewhere"` to a device (`Server.windowWidens`) and the pages
     say the device's own sentence (`desk.fromAway`: not from this
     device, given in the window at the computer, and what is still done
     from here) through `pnDesk.refusedSaying`, in English and Bulgarian:
     Permissions, protection, the habit suggestions, the settings, rules,
     skills, updates, the organisation and the team pages. The
     Permissions page also disables a tool's switch that is off on a
     device, and says a refusal beside the capability that was pressed,
     kept by its name because any click on that screen draws the list
     again.
   Looked at by the same review and left as they were, with why. Each
   does something or sets something up, and what the assistant then does
   is still asked as its tools ask; none was found to switch back on or
   lower a limit a person set, with one weak spot said plainly: a skill
   that is off can be written again under another name (`/api/skills`).
   They are listed so the next decision has the list:
   - open to a program here without the key and to a device with every
     right: a new skill and the skill folders (`/api/skills`,
     `/api/settings/skill-folders`), proposing a hire and bringing in a
     classification (`/api/organisation/hire`, `/import`), a specialist's
     model (`/api/team/{name}`), goals and work on one,
     tasks and resuming a parked one, the places it learns from, where
     copies go, model keys and which model answers, the mailbox and calendar
     servers, the
     voice fields of decision 7, moving the memory, the smart-home
     devices;
   - open to a device with every right only (a program here needs the
     key): since 2.0.6 downloading a model, installing a part or software
     and starting a project (`/api/projects/{id}/start`, and its card: a
     project that needs a specialist nobody here is takes that one on as
     part of starting, the one way left to a hire without the window);
     and pairing another device, the reach and the tunnel
     (`/api/pair/offer`, `/api/reach`, `/api/tunnel`). They decide who
     reaches the assistant, not what it may do, and a device paired that
     way narrows only.

12. **The Settings screen changes nothing about who may widen**
   (08.12.2026, interface 2.0 step 9, branch feat/ui-2-0-settings). The
   screen is read from `GET /api/preferences` (the window, a program here
   and any paired device, which is told which device it is and not given
   the others; the pairing code is never there). A device that only asks
   and reads now reads there how much is asked, the privacy mode and the
   chosen profiles, which the pages of their own refuse it: they are what
   its screen shows as set on the computer, and reading them changes
   nothing. Every control posts to a
   route that was already decided, and a table in
   `server/settingsscreen_test.go` holds them one by one:
   - private mode off (`privacy` to research) and a company's model
     allowed (`privacy` to open): the window only (decision 7). Private
     mode on, and the company's model taken away: open, as narrowing is.
   - *When to ask you*: asking less is the window's; asking more is taken
     from a device elsewhere (decision 10). A program here without the key
     is refused the whole of `/api/permissions/` as before.
   - how fast it speaks (`voice_pace`, new) and what it answers to: they
     let nobody do more and stay open like the other voice fields.
   - `DELETE /api/paired/me` (new): a paired device takes itself away,
     whatever its rights (`awayMayDo`). It ends that device's own way in
     and nothing else; another device's stays a decision, and at this
     computer there is no device to take away. A test holds the list of
     what a device away may post to at these two routes.
   Left as decision 11 left them, and reached from this screen: which
   model answers and downloading one (`/api/models/`), a voice chosen,
   pairing a device and how far it is reached (the screen leads to the
   pairing screen and switches neither). On a page that is not the window
   the screen shows what is set and no switch for it, so nothing there is
   pressed only to be refused.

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
