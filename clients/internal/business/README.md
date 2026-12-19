# PN Scripts Assistant, Business edition

This folder is the part of the program a company needs a Business licence to
use. It is NOT under the repository's MIT licence: see `LICENSE` here. The
free core does not change and nothing free is locked.

An office is several people's assistants sharing rules, a library, approvals
and an audit log through ONE FOLDER every seat can reach (a network share, or
a folder the company's own tool keeps in step). There is no server. The
folder can be written by anybody who reaches it, so everything in it is
signed and every seat decides by itself what to believe.

The packages below are pure: they read no setting, start nothing, and are
not wired into the core. No function here is, or should be, offered to the
model as a tool. Every refusal carries a fixed reason key (`Why(err)`,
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
link below the folder is followed, for reading or writing.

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
  `UnknownKey`, `WrongEdition`.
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
  kind and name the newest believed entry wins (time, then id).
- `Mirror(folder, roster, into) (Plan, error)` writes nothing; `Plan.Apply()`
  removes and copies inside `into` only: `into/documents/<name>`,
  `into/skills/<name>`, `into/mirror.json`. Do not call `Mirror` while the
  office is held or its licence has ended: with nobody believed the plan is
  to empty the mirror.

## audit

- `Append(folder, seat, seatPriv, Event{Kind, What, Outcome, Summary}, now)`:
  the next line, numbered, chained to the hash of the line before and signed.
  A torn last line (a crash while writing) is set aside into
  `audit/<seat>.torn` and the log goes on.
- `Read(folder, seat) ([]Line, Result, error)` and `Verify(raw, seat)`:
  `Intact`, or `BrokenAt` line N with `Why` one of `Changed`, `Missing`,
  `BadSignature`, `WrongSeat`, `TooBig`; `Torn` for a torn end.
- `Select(lines, Filter{Seat, Kind, From, Until})`, `Days(first, last, loc)`.
- `WriteCSV(w, lines, lang, names)`: header in `en` or `bg`, every cell
  through `Cell` (a leading `=`, `+`, `-`, `@`, tab or carriage return gets
  an apostrophe).
- Not claimed: lines cut off the END of a seat's own log are not seen by the
  chain. A removed seat is in no roster; to verify its old log the caller
  needs the key it had (the last manifest that named it).

## approve

- `Needs(rules, actions, seat, roster) []Rule`: EVERY rule the call waits
  for somebody else under (empty: the person's own yes is the end);
  `ActionsOf(rules)` are the actions a request for it names. `RuleFor`,
  `MayApprove(rule, seat, roster)`, `Approvers(rule, roster)`. "approvers"
  are the seats with the role approver and the admins.
- `Ask(seat, actions, tool, summary, seatPriv, now) (Request, error)`,
  `Decide(request, seat, yes, note, seatPriv, now) (Decision, error)`,
  `VerifyRequest`, `Counts(request, decision, manifest) (actions, error)`:
  the actions of the request a decision answers.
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

## What the gate is and is not

The program can be read and built by anybody, so a build with the licence
check taken out has these functions without a key; no check in such a
program stops that. What the checks do stop is a key edited by hand, a key
for five seats used for fifty, a clock turned back, and, inside an office,
anybody without the right key changing the rules, the library, an approval
or somebody else's audit lines unseen.
