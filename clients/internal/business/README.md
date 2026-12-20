# PN Scripts Assistant, Business edition

This folder is the part of the program a company needs a Business licence to
use. It is NOT under the repository's MIT licence: it is under the
[Elastic License 2.0](LICENSE) (SPDX `Elastic-2.0`), with PN SCRIPTS EOOD as
the licensor. The code may be read, built, audited and tested; the licence
key check may not be moved, changed, disabled or circumvented, and the
software may not be offered to others as a hosted or managed service. The
free core does not change and nothing free is locked.

Pull requests that change anything in this folder are not accepted. Report a
problem found here to office@pnscripts.com (a security problem as
[SECURITY.md](../../../SECURITY.md) says).

An office is several people's assistants sharing rules, a library, approvals
and an audit log through ONE FOLDER every seat can reach (a network share, or
a folder the company's own tool keeps in step). There is no server. The
folder can be written by anybody who reaches it, so everything in it is
signed and every seat decides by itself what to believe.

The packages `licence`, `office`, `library`, `audit` and `approve` are pure:
they read no setting and start nothing. Package `seat` keeps one computer's
place in an office on top of them, and `internal/brain/brain/office.go` is
the one place the core meets it (see "seat" and "Where the core meets it"
below). No package here imports the core, a network or another program
(`seat.TestNoBusinessPackageCanReachANetwork`). No function here is, or
should be, offered to the model as a tool. Every refusal carries a fixed reason key (`Why(err)`,
`ReasonKeys()` / `FindingKeys()`) for the pages to say in every language.

## The office folder

    office.json                           the manifest, signed by the admin key
    joins/<seat>.json                     requests to join, signed by the seat key
    library/entries/<id>.json             library entries, signed by the publisher
    library/files/<sha256>/<name>         the files themselves
    audit/<seat>.jsonl                    each seat's audit log (and <seat>.torn)
    approvals/requests/<id>.json          requests for an approval
    approvals/decisions/<id>.<seat>.json  the decisions

Files 0644, folders 0755, written whole (temporary file, then rename). No
link below the folder is followed, for reading or writing: the path is
looked at first, and on Linux and macOS the open itself refuses a link put
there after the look (`O_NOFOLLOW`; Windows keeps the look alone).

Where an office folder may be: an existing folder by its full path, links
followed, that is not the assistant's own folder nor around or inside it,
not a folder of any assistant's brain, not a place the program protects
(keys, passwords, a browser's profile), not the top of a disk and not the
home folder itself. An office is STARTED only in a folder that is empty
(what a file manager leaves by itself does not count): `folder.not_empty`.

## Away, held, ended (for the wiring)

- The folder is away (a laptop on a train): the seat keeps the last manifest
  it believed; its rules and approval rules keep applying; audit lines and
  approval requests wait and are written when the folder is back. Readers
  here give the folder's own error (`fs.ErrNotExist`), never an empty office.
- The office is held (`Believe` says no): the manifest found is not used,
  and the last believed one gives no NEW permission (no new seat's
  signature counts, no new approver decides). Every seat says why.
- The licence has ended (`HeldEnded`, after the days of grace): the library
  stops syncing and publishing, office rules and approval rules no longer
  apply, the audit log stops. What is already on each computer stays.

## licence

The key text `PNSB1.<payload>.<signature>`, Ed25519 over the encoded text.

- `Read(text) (Licence, error)`: verifies and reads a key (whitespace and
  line wraps are taken out). `Why(err)` is one of `BadShape`, `BadSignature`,
  `UnknownKey`, `WrongEdition`, `TestTooLong`: a key marked `test` is
  believed only when its period is at most 62 days (`MaxTestDays`), so a
  test key cannot stand in for a year's licence.
- `Decide(l, now) Status`: `NotYet`, `Active`, `Ending` (last 30 days),
  `Grace` (14 days past the last day), `Ended`; `Works`, `DaysLeft`, `Why`.
- `Clock(now, seen) (use, keep)`: the time to decide by when the clock may
  have been turned back; keep `keep` sealed with the local state.
- `Clean(text)`, `End(text)` (the four characters safe to show), `Kids()`.
  The caller puts the key text on the redaction list; pages show the
  company, the seats, the last day and the licence's number, never the key.
- `Issue(l, key)`: for tests. `TrustInATest(kid, pub) (undo)`: trusts a key a
  test made; panics outside a test binary.
- The trusted public keys are the table `trusted` in `licence.go`, held to
  the letter by `trusted_test.go`. The private half is not in this
  repository.

## office

- Keys: `NewKey()`, `KeyOf(priv)`, `Fingerprint(key)` (`ABCD-EFGH-IJKL-MNOP`),
  `Sign(priv, purpose, msg)`, `Fits(key, purpose, msg, sig)`,
  `PrivateText` / `PrivateFromText` (for the sealed local state only).
- Manifest: `Start(name, licenceText, adminName, adminKey, seatKey, now)`,
  then the changes, each giving back a new unsigned manifest one version on:
  `Accept(join, role, publishes, now)` (`SeatsFull` when the licence has no
  free seat), `Remove`, `SetRole`, `SetPublishes`, `Rename`, `SetLicence`,
  `SetRules`, `SetApprovals`. `Seal(m, adminPriv)` signs; `Signed(m, key)`.
- `Believe(m, pinnedAdminKey, lastVersion, now) Belief`: `OK`, or the office
  is held with `Why` one of `HeldSignature`, `HeldRolledBack`, `HeldShape`,
  `HeldDuplicate`, `HeldLicence`, `HeldNotYet`, `HeldEnded`, `HeldSeats`;
  also the licence inside and its status. Hand it a time from
  `licence.Clock`, and keep `m.Version` as the next `lastVersion`.
- Joining: `NewJoin(name, seatPriv, now)`, `Join.Verify()`, `WriteJoin`,
  `ReadJoins(folder) (joins, refused, err)`, `RemoveJoin`.
- The folder: `ReadManifest`, `WriteManifest`, `Encode` / `Decode` (also for
  the last believed manifest a seat keeps), `Reachable(folder)`, and the low
  level `WriteFile`, `AppendFile`, `ReadFile(folder, rel, max)`, `ReadTail`,
  `RemoveFile`, `TruncateFile`, `List`, with the path makers `JoinFile`,
  `EntryFile`, `LibraryFile`, `AuditFile`, `RequestFile`, `DecisionFile`.
- `Actions()` are the six words of the core's `rules.Actions()`; a test
  where the two are wired together should hold them equal.

## library

- `Publish(folder, kind, name, data, seat, seatPriv, now) (Entry, error)`:
  the file by its hash, then the signed entry. `Document` up to 50 MB, a
  `Skill` is the text of one `.md` file up to 1 MB. `CleanName(name)`.
- `Remove(folder, entry, seat, seatPriv, now)`: a signed removal; counts
  only from the publisher or an admin.
- `Verify(entry, roster)`, `Fetch(folder, entry)` (the bytes, only when they
  are what the entry says), `Read(folder, roster, have) (Shelf, error)`: the
  believed current items and the refused files with their reasons. For one
  place the newest believed entry wins (time, then id).
- A PLACE is a kind and a folded name (`Place`, `Fold`): lower case, with
  the combining accents of U+0300..U+036F taken out and nothing else. Two
  names that differ only by capital letters, or by an accent written as one
  of those marks ("e" + U+0301 and "e"), are one place, because a disk may
  keep them as one file. The first spelling holds the place; a later entry
  under another spelling is refused (`entry.name_clash`), at publish and on
  read. The same name again replaces, as before. Marks that are letters of
  their script (Devanagari and Thai vowel signs, Arabic and Hebrew points)
  are kept: names that differ by them are different places. There is no
  Unicode normalisation (none in the standard library): a precomposed "é"
  (one character) is a different place from "e" + U+0301 and from "e".
- What a seat remembers (`Memory`, `ReadWith`, `Reading.Known`): per place
  the newest entry it believed, removals included, sealed with its state.
  The folder cannot take a seat back: an entry file deleted there leaves
  the seat with what it had, an older one offered in its place is refused
  (`entry.older`, listed), and a removal that was seen stays a removal. An
  admin's or the publisher's newer removal wins as before.
- `Mirror(folder, roster, into) (Plan, error)` / `MirrorWith` write nothing;
  `Plan.Clear(mkdir)` removes what left and `Plan.Bring(copy, tick)` brings
  one file: read once, a piece at a time, hashed as it is written beside
  its place and put there only when it is what its entry says
  (`Plan.Apply()` does both). Inside `into` only: `into/documents/<name>`,
  `into/skills/<name>`, `into/mirror.json`. Do not call `Mirror` while the
  office is held or its licence has ended: with nobody believed the plan is
  to empty the mirror.

## audit

- `Append(folder, seat, seatPriv, Event{Kind, What, Outcome, Summary}, now)`:
  the next line, numbered, chained to the hash of the line before and signed.
  `Summary` is the caller's: for a deed the core hands in the program's own
  fixed sentence about the tool and never a word of the call (see "Where the
  core meets it"); the office's own events say fixed words with the office's
  own names (a seat, the office, a library entry, a request's number).
  A torn last line (a crash while writing) is set aside into
  `audit/<seat>.torn` and the log goes on.
- `Read(folder, seat) ([]Line, Result, error)` and `Verify(raw, seat)`:
  `Intact`, or `BrokenAt` line N with `Why` one of `Changed`, `Missing`,
  `BadSignature`, `WrongSeat`, `TooBig`; `Torn` for a torn end.
- `Select(lines, Filter{Seat, Kind, From, Until})`, `Days(first, last, loc)`.
- `WriteCSV(w, lines, lang, names)`: header in `en` or `bg`, every cell
  through `Cell` (a leading `=`, `+`, `-`, `@`, tab or carriage return gets
  an apostrophe).
- Lines cut off the END of a log are not seen by the chain alone, so two
  memories see them. The seat keeps the number and hash of the last line it
  wrote (`Mark`) and writes its next line chained to THAT
  (`AppendAfter(..., known)`), never to the folder alone: after a cut the
  log shows `Missing` at the cut. And whoever reads a log remembers the
  highest line and hash seen (`Against(lines, result, seen)`): a log that
  is shorter than it was is `Cut`, with `CutAfter` the last line still
  there. Not seen: a cut made before anybody read the log and before its
  seat wrote again on a computer that lost its own memory too.
- A removed seat is in no roster; to verify its old log the caller needs
  the key it had (the last manifest that named it).

## approve

- `Needs(rules, actions, seat, roster) []Rule`: EVERY rule the call waits
  for somebody else under (empty: the person's own yes is the end);
  `ActionsOf(rules)` are the actions a request for it names. `RuleFor`,
  `MayApprove(rule, seat, roster)`, `Approvers(rule, roster)`. "approvers"
  are the seats with the role approver and the admins.
- `Ask(seat, actions, tool, summary, seatPriv, now) (Request, error)` and
  `AskFor(..., args, ...)`: `args` is the hash of the exact call (tool and
  pinned arguments), which whoever carries it out holds the call to again.
  The summary is one line of at most 500 characters; a longer one is cut
  at its END with the mark ` … (N more characters not shown)` and
  `Request.Cut` is N (`Shorten`, `CutMark`), so the caller puts who and
  what first. `Decide(request, seat, yes, note, seatPriv, now)`,
  `VerifyRequest`, `Counts(request, decision, manifest) (actions, error)`:
  the actions of the request a decision answers. A decision is not refused
  for being dated before the request (an approver's clock may be behind;
  the decision signs the request's digest, which binds it); it is refused
  when dated after the request ran out, by the asker's clock.
- `Settle(request, decisions, manifest, now) Outcome`: `Waiting`, `Approved`,
  `Refused`, `Expired` (seven days), with the deciding seat and its note,
  the `Parts` answered and the actions it still `Waits` for. Only decisions
  by seats the given manifest names for an action's rule count for it; for
  each action the first valid one (time, seat id, no before yes) is its
  answer. Approved only when every action has its yes (one decision by a
  seat named for several rules answers each); a no for any action refuses
  the whole request.
- Files: `WriteRequest`, `WriteDecision`, `ReadRequests(folder, roster)`,
  `ReadDecisions(folder, id)`, `Forget(folder, id)`.

## seat

`seat.Keeper` is this computer's place in an office: the state between two
looks at the folder, kept in `<brain>/office.json` through a `Sealer` the
core hands in.

When the state is sealed, exactly: when the brain is (`vault.Active()`).
The running program always opens its brain sealed (ADR 0008: the key
comes from this machine's keyring, or a key file only the account reads,
and a brain with none is given one), so there the file is encrypted with
the brain's key and a plain file found in its place is not read at all
(`state.plain`). Without a key (the tests, or code that opens a store with
none) the state is a plain file with mode 0600.

The marker (`Marker`, marker.go): that this brain is a seat of an office
is written a second time in the brain's own store (its database): the
seat and its key, the pinned office key, the folder, the last believed
manifest. When the state's file is missing, damaged or plain where sealed
is expected and the marker is there, the keeper FAILS CLOSED: the rules of
that manifest keep applying (text, groups off, private only), a call
under an approval rule waits and cannot be sent for approval, nothing is
taken from or written to the folder, `Status` says `damaged` with
`Applies`, and the ways on are `Leave` (one last line "left" in the seat's
log, signed with the key from the marker) or leaving and joining again.
The licence in the marker is judged by a clock that never goes back
before the latest time the seat had seen. A seat that only asked to join
has no marker.

A WELL-FORMED state does not shed the marker either (`fallen.agrees`, in
`load`): with the marker there, a state that names another seat, seat key,
pinned key or folder, or holds no manifest signed by the pinned key, at
least as new as the marker's, naming this seat under its key, is treated
as damaged (`state.damaged`) and the keeper fails closed as above. A newer
believed manifest that no longer names the seat id lets go of the marker
(the seat was removed). HOW STRONG THIS IS: as strong as the brain's seal.
The marker is a row of the brain's store, sealed with the brain's key.
That key is on the same computer, in the keyring of the same user
account: somebody who takes it there can rewrite the state and the row
with other tools (and without a key, in an unsealed store, by editing the
files), and then nothing of the office is left on that computer and no
line says so.

OWED lines (owed.go, kept in the same row): a seat that leaves while the
folder is away, with the log on and the office not on hold, keeps its seat
key, the folder with its real path, the lines that waited (the office's
events and the deeds after the cursor, `LeaveWith(closing, deeds)`) and
the line "left". `SayOwed` writes them in order at later rounds when that
folder answers and then clears them; no rule of the office applies
meanwhile. After `OwedFor` (30 days) they become one line "N lines were
not kept" followed by the last line ("left", "ended"), kept `OwedFor` more
and then dropped (`Expired`); deeds over `MostWaiting` at leaving are
counted into such a line too. Joining another
office meanwhile keeps both apart (each owed record has its own key and
folder). A fallen seat whose licence ended by the clock says "ended" the
same way, once (`EndSaid`). Not owed: join requests and approval requests
left in a folder that was away at the leave stay there until an admin
tidies them.

A seat is in the office only under ITS OWN key: when the roster gives its
seat id to another key (somebody wrote their own request to join over
its, and was accepted), it is not a member of that list: the manifest is
not believed (`held.seat_key`), nothing new is taken from the folder and
nothing it signs is offered as valid. A seat that only waits has no rules
and gets none. A seat that WAS a member keeps the rules of the last
manifest it believed (fail closed, as with every hold) until its person
leaves. `Accept` also refuses a seat id that is among the removed seats
(`join.former`): a removed seat's number is not given out again. Every
manifest the admin keeps adds to `Former` each seat of the one before it
that it no longer names (`formerFrom`), so a removal whose step came back
late is remembered too. `Accept(seat, shownKey, ...)` names the key the admin's
page showed: the request is read again at that moment, and one that
carries another key by then is refused (`join.swapped`).

- State: the seat's id and key, the office's key on the computer that
  started it, the pinned office key, the folder, the last believed manifest
  and its version, the latest time seen, the audit cursor, the lines and
  requests that wait, the keys of seats that were removed.
- Steps: `Start`, `Look` and `Join(folder, name, fingerprint)` (two steps:
  what is shown, then a yes to exactly that), `Joiners`, `Accept`,
  `Decline`, `RemoveSeat`, `SetRole`, `SetPublishes`, `Rename`,
  `SetLicence`, `SetRules`, `SetApprovals`, `Leave(closing)`, `Status`,
  `Refresh`, `Applied` (what applies now, with no look at the folder).
- Library: `Library`, `MayPublish`, `Publish`, `RemoveEntry`,
  `Mirror(into)` (the mirror's folder is made by the caller's `Mkdir`).
- Approvals: `Needs(actions) []Wait`, `WaitsFor`, `Hold(invocation, ...)`,
  `HeldFor`, `HeldAll`, `Settle() []Settled`, `Done`, `WaitingForMe`,
  `DecideRequest`. A request is kept here first and written to the folder
  when the folder answers.
- Log: `Note`, `SkipDeeds`, `FlushAudit(deeds)` (deeds by cursor and the
  office's own events, merged in the order they happened), `Logs(filter)`,
  `LogsCSV`.
- Every step in the folder runs beside the caller with a time limit, one at
  a time: a share that hangs is `folder.away`, with one goroutine waiting
  on it and never one more per look. What a step found is handed over
  only when it came back in time (`stepIn`): after "away" nothing of it is
  read. What it WROTE late is made safe: an office started late is taken
  up as this computer's or taken back out of the folder (its key is never
  thrown away with an office.json left behind), a request to join the
  same, a change of the manifest is believed here.
- The folder's REAL PATH is remembered when the office is started or
  joined (`state.Real`, symlinks resolved then). Every step begins with
  `reach`: reachable, and still resolving to that path. A folder that
  became a link to another place is `folder.moved`: away, with that reason,
  never followed, with one exception (`moved`): the place it leads to now
  passes `cleanFolder` and holds a manifest signed by the pinned key, with
  the same office id and a version not lower than the one believed. That
  place is then kept as the real one (`settleMove`: the state and the
  marker, and one log line "folder moved"); what is owed to such a folder
  follows it the same way (`owed.Pinned/OfficeID/Version`). The check is at
  the start of a step, not per file.
- A publication that lands after its step was given up as away is taken up
  (`carry`'s `late`): remembered as the newest entry of its place and
  logged, so the next round does not refuse or repeat it.
- An approver's yes or no is a line of kind `decision` (what `approved` or
  `refused`, summary "Request <id> of <name>"): never the card's text and
  never the note.
- Large files go in their own lane (`carry`): a piece at a time, given as
  long as they keep moving (the long limit is for a stall, not the whole
  file), and holding up no other step. `Status.Carrying` says what is on
  its way. One mirror at a time.
- The log: the seat's own last line (number and hash) and, on a computer
  that reads other seats' logs, the highest line seen per seat are kept
  with the state (see audit). A seat that sees its licence over by its own
  clock writes one last line "ended" with that day when the folder
  answers: the end of a licence is judged by each computer's own clock,
  and a clock turned forward ends the office on that one seat, which the
  administrator then reads in its log and in "last line written".
- With no office: no file, no step (`Steps()` stays 0), every question
  answered from one flag.

Known limits, stated: a program stopped between writing a log line and
keeping its cursor writes that line twice (two lines, both valid); more
than `MostWaiting` (5000) events gathered while the folder is away are not
kept, and the log says so in one line; a brain copied to a second computer
carries the same seat, and two writers of one seat's log break its chain.

## Where the core meets it

`internal/brain/brain/office.go` (and nothing else in the core):

- rules text: `Brain.rulesBlock` appends them under `OfficeRulesHeading`;
- `groups_off`: `Brain.extrasNow` subtracts them where groups are decided;
- `private_only`: `Brain.applyOffice` sets the mode in force, `UsePrivacy`
  refuses a wider one (`office.private_only`);
- library: mirrored into `<brain>/office/{documents,skills}`, read by
  `places` (a place while it is there) and `skills` (source "office");
- approvals: `agent.Loop.OfficeWaits` / `OfficeHold`, the gate at the top
  of `Brain.decide`, `tasks.Conductor.NotByItself`, `RunActionForOutside`.
  The request's line is built by `Brain.officeAskLine`: the tool's fixed
  sentence, then who and what (`tools.ForApprover`: recipient, subject,
  names of attachments), then the text. When the yes arrives
  (`settleOffice`) the call is held to the hash the request carries (a
  card whose arguments changed ends, `OfficeChangedResult`) and judged
  again by the rules as they are now (a rule added since is waited for
  too, with a new request). The approved tool runs outside the round's
  lock, as does the copying of the library;
- skills: a shared skill named like a built-in playbook, a skill of the
  pack or a tool is never loaded (`skills.Reserved`), is listed as refused
  (`library.reserved`) and is refused at publish;
- the marker: `store.OfficeMarker` / `SetOfficeMarker` (one sealed row);
- the licence key is redacted by its shape too (`redact`), wherever text
  is redacted: whole, or wrapped over lines (a newline with optional
  spaces and quote marks around it). A plain space ends a key, so the
  words after a cut key are not eaten; a key broken by plain spaces is
  then caught only by its exact text on the computer that holds it;
- log: `Brain.flushOfficeLog` from the deeds table, which gives a line
  three things only: the name the tool runs by, how it ended and the
  sentence of `tools.Plain` (`brain.OfficeLogLine`). A skill and a tool of
  an integration go under `store.CountedSkill` / `CountedIntegration`. The
  card's summary, the arguments and the result are not read for it
  (`store.DeedsAfter`); only a request for an approval carries the card's
  line into the folder, for the approvers;
- routes: `internal/brain/server/business.go`.

## What the gate is and is not

The program can be read and built by anybody, so a build with the licence
check taken out has these functions without a key; no check in such a
program stops that. What the checks do stop is a key edited by hand, a key
for five seats used for fifty, a clock turned back, and, inside an office,
anybody without the right key changing the rules, a library entry or an
approval so that a seat believes it. In a log they show a changed line, a
line by another key and a line missing before one still there; a log that
got shorter is shown as cut by a computer that had read it longer. A line
never written, and a cut before anybody read it, are not shown.
