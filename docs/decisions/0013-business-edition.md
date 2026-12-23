# ADR 0013: The Business edition: an office in a folder, under a key we sign

**Status:** accepted · **Date:** 2026-12-19

## The request

The owner's decision of 06.12.2026 (plan item 13): the MIT core stays free and
nothing that is free is locked. Beside it there is a **Business edition for
companies**: several people's assistants working as one office, with rules
the company sets, a shared library, approvals by somebody else and an audit
log. It is sold by PN Scripts (ПН СКРИПТС ЕООД) against an invoice, by the
seat and by the year, with a setup service; there is no payment platform in
between. Pro for individuals (ADR 0010, through Freemius) is a separate thing
and is not part of Business.

Two things follow from how the program is built and are not up for trade:
it runs on the customer's computers and sends us nothing, and no price is
written in the program. The current price is on the
[product page](https://pnscripts.com/marketplace/pn-scripts-assistant) and in
the offer a company gets from office@pnscripts.com.

Done means: a company with a key can start an office, its people can join
it, and each of the functions below works with no server of ours anywhere.

Three questions had to be answered: how the seats of one office reach each
other, how the program knows a company has paid, and where the code lives.

## 1. How the seats of an office reach each other

| | A. One folder with signed files (chosen) | B. A company server of ours | C. Peer to peer sync inside the program |
|---|---|---|---|
| How | every seat reads and writes one folder the company already has: a network share, or a folder its own tool keeps in step | each office runs (or we run) a server the seats talk to | the seats find each other on the network and exchange changes |
| What the company must run | nothing new | a server: installed, updated, backed up, reachable | nothing, but every seat must be found: firewalls, VPNs, laptops that sleep |
| What leaves the company | nothing | nothing if they host it; everything if we do | nothing |
| Who is believed | nobody by position: every file is signed and each seat decides by itself | the server | each peer, by its key |
| Away from the office | the last believed state keeps applying; what the seat wrote waits | no server, no office | the same as A, with more ways to disagree |
| Speed | as fast as the folder syncs | at once | at once when both are awake |
| Work, and what can go wrong | a file format and the rules of belief; tested as pure functions | a second product with its own security, releases and support | discovery, NAT, conflict handling: a large and fragile part |
| Fits "runs on your computer" | yes | no | yes |

**A** is the one a small company can use on the day it gets the key, with
what it already has, and the only one in which nothing new listens on a
network. Its cost is honest and small: an office is as fast as its folder.
**B** would make us the keeper of a company's rules and logs, or make the
customer an operator of our server; neither is this product. **C** gives
speed nobody asked for and takes on the hardest part of distributed
software. Both stay possible later behind the same files: the office is
defined by what is signed, not by how the bytes travel.

## 2. How the program knows a company has paid

| | A. A key signed by us, checked offline (chosen) | B. Freemius, as Pro does | C. An online licence server of ours |
|---|---|---|---|
| How | a short text signed with Ed25519; the program carries the public half and checks it by itself | Freemius sells, the program asks its licence API | the program asks pnscripts.com |
| Who sells | PN Scripts, by invoice, company to company | Freemius as seller of record | PN Scripts |
| Works with no internet | always | 14 days after the last good check | for a grace period |
| What we learn about the customer's use | nothing | activations per key | every check |
| Seats | a number in the key, held by every seat against the roster | activations counted by Freemius | counted by the server |
| Ending it early (non-payment, a refund) | not possible: a key works until its last day | at the next check | at the next check |
| What must be up | nothing | Freemius | our server |
| Secrets | one signing key, kept away from the repository and the release pipeline | none | a server and its keys |

**A** is what an invoice sale needs: the company pays for a year, gets a key
for that year, and nothing of ours has to answer for the office to work,
tomorrow or in a cellar with no network. The price of that is the row
"ending it early": a key cannot be called back, so a key is issued for the
period that is paid for and a renewal is a new key. **B** is the wrong shop:
Freemius sells to individuals by card, counts devices, and an office would
depend on a daily call out of every seat. **C** is a server to run and a
question every seat would ask us about itself, which is what the product
says it does not do.

## 3. Where the Business code lives

| | A. In the public repository, under its own licence (chosen for 2.0.0) | B. A private module compiled in at release |
|---|---|---|
| How | `clients/internal/business`, with its own `LICENSE`; the rest stays MIT | a second, private repository the release build pulls in; the public tree builds without it |
| Builds | one build, one release pipeline, the same file for everybody | two builds to keep working: with and without; every package, installer and check twice, or a stub |
| Can the customer read what runs in their office | yes, every line, and build it | no |
| Can somebody use it without paying | by taking the check out and building it, against the licence | the same for anybody who has the binary and the patience; harder |
| What it needs | a licence file, and package metadata that names two licences | a private repository, a secret in the release pipeline that can read it, a stub for the public build, and CI that proves both builds |
| Risk | the licence is what protects it, not the build | a secret in the pipeline; a public build that drifts from the released one |

**A** for 2.0.0. What a company buys here is rules, approvals and a log it
has to trust, and "read it yourself" is the strongest thing that can be said
about such code. One build also means the free program and the Business
program are the same file: nobody installs a different thing to try it, and
nothing free can be left out by a build mistake. **B** is left open as a
later step, should the Business part ever hold something that must not be
readable. It would need exactly what the table says, and it would change
where the code is fetched from, not what it does: the core reaches Business
only through a few named hooks.

Business is therefore **not closed source**. Its source is readable in the
repository; what it is not is MIT. `clients/internal/business/LICENSE` is the
Elastic License 2.0 (see "Amendment of 20.12.2026" below): reading, building
and auditing are allowed, and the licence key check may not be taken out.

## Decision

1. **An office is one folder** every seat can read and write. In it:
   `office.json` (the manifest), `joins/`, `library/entries/` and
   `library/files/`, `audit/`, `approvals/requests/` and
   `approvals/decisions/`. Files are written whole (a temporary file, then a
   rename) and no link below the folder is followed.
2. **Nothing in the folder is believed for being there.** The manifest is
   signed by the office's admin key. Everything else is signed by the seat
   that wrote it and counts only when the believed manifest names that seat.
   Keys are Ed25519 from the standard library; no dependency was added.
3. **Trust starts at joining.** A seat pins the admin key it finds in the
   folder, shown as a fingerprint of sixteen characters in four groups that
   the two people compare. After that a manifest is believed only when it is
   signed by the pinned key, its version is not lower than the last one this
   seat saw, the licence inside it verifies and is in force, the roster is
   not larger than the licence allows, and no two seats share an id or a key.
   Otherwise the office is **held** with a fixed reason, and the last
   believed manifest gives no new permission.
4. **The licence key** is `PNSB1.<payload>.<signature>`: a small JSON payload
   (licence number, company, seats, first and last day, edition) and an
   Ed25519 signature over the text as written. The program carries the
   trusted public keys; the private half is not in this repository and not
   in the release pipeline. The key is typed in the assistant's own window,
   goes on the redaction list, and pages show the company, the seats, the
   last day and the licence number, never the key.
5. **What a key means on a day** (`licence.Decide`): not yet, active, ending
   (the last 30 days), grace (14 days past the last day), ended. The office
   keeps the latest time it has seen; a clock more than two hours behind it
   is read as that time.
6. **Seats.** The admin accepts joiners one by one and accepting is refused
   when the roster is full. Removing a seat frees its place. A renewal or a
   larger key replaces the licence in the manifest.
7. **Roles**: admin, approver, member. The role says what a seat may approve
   and publish. Changing the manifest takes the admin key itself, which
   lives, sealed, on the computer that started the office.
8. **Office rules** travel in the manifest: sentences every seat's assistant
   is given after the person's own rules; groups of tools nobody in the
   office may switch on; private only (no model outside the computer, and
   the web is not read); and whether the audit log is kept. A person has no
   switch for them in the program, and removing the seat's local file, or
   writing a well-formed one over it, does not shed them: the seat goes on
   under the last rules it knew until its person leaves the office or joins
   again, and leaving is written to the log (when the folder is away, at a
   later round, kept for up to 30 days). What holds this is a row in the
   brain's store, so it is as strong as the brain's seal (ADR 0008): the
   key is in the keyring of the same user account, and somebody who takes
   it there and edits the brain's files with other tools can remove it.
9. **Approval rules** name one of the six actions the core already knows
   (send, post, commit, files, purchase, delete) and who may approve it.
   When a call matches a rule and the person asking is not one of those
   named, their own yes is not the end: a signed request goes to the folder
   and the call runs only on a signed yes from a seat the current manifest
   names. Nobody decides their own request, the first valid decision ends
   it, and a request ends by itself after seven days. A decision is made by
   a person in their own window, never through a tool, a sentence or a
   paired phone. Goal mode and "everything allowed" do not lift an office's
   rule. A rule catches what the assistant recognises as one of the six
   actions (its own tools and the commands it knows), not every way a
   command line can send or delete. When the yes arrives the call is carried
   out by itself, once; a program that stopped in between ends the request
   as not done.
10. **The shared library** holds documents (one file, up to 50 MB) and skills
    (one `.md` file). An entry is signed by its publisher and counts when the
    roster lets that seat publish and the file's hash fits. Each seat mirrors
    the believed entries into its own brain, where documents are learned like
    the person's own and skills form a source of their own. Each seat
    remembers the newest library entry it accepted for a name and does not
    go back to an older one.
11. **The audit log** is one file per seat, each line numbered, chained to the
    hash of the line before and signed by the seat. A line says what the
    assistant did (kind, tool or fixed word, outcome, one short line). For a
    tool the line is the program's own fixed sentence about that tool, and a
    skill or a tool of an integration is written under one fixed word: no
    argument, path, recipient or text of a call is written, and no name
    somebody else chose. It never holds what was said or answered. (As
    first built the line was the card's summary, which carries the call's
    own words; corrected before release, 19.12.2026.) Each seat remembers
    the end of its own log and the administrator's computer remembers how
    long each seat's log was, so a log that got shorter is shown as cut.
12. **Away from the folder**, a seat goes on under the last manifest it
    believed; its audit lines and requests wait and are written when the
    folder is back. Pulling a cable loosens nothing.
13. **When the licence has ended**, after the days of grace: the library
    stops syncing and publishing, office rules and approval rules no longer
    apply, the audit log stops, and every seat says so. The copies of the
    library leave each seat and calls that waited for an approval become
    the person's own to decide again; everything of the person's own stays,
    and the administrator's computer still reads, verifies and exports the
    log. Nothing of the free core changes at any time.
14. **No tool changes an office.** Nothing in `clients/internal/business` is
    offered to the model. Everything that changes an office is done by a
    person in the assistant's own window, at the computer.
15. **No price in the program** and none in the guides. They name the
    product page and office@pnscripts.com.

## What the gate is not

The program can be read and built by anybody. A build with the licence check
taken out has the Business functions without a key, and no check inside such
a program can stop that; the licence forbids it and the contract is what a
company answers to. The checks stop **honest mistakes and easy shortcuts**: a
key edited by hand, a key made by somebody else, a key for five seats used
for fifty, a clock turned back. Inside an office the signatures show
something more useful, and exactly this: a manifest not signed by the
office's key or older than one a seat has seen; a library entry or a
decision not signed by a seat the manifest names for it; in a log, a line
that was changed or moved, a line written by another key, and lines missing
before a line that is still there. Beyond the signatures, what each computer
remembers shows a log that got shorter and keeps a seat from going back to
an older library entry. They do not show a line that was never written.

## Known limits

- **One key, two offices.** Nothing in a key ties it to one folder, and the
  program asks nobody. The same key typed into two offices works in both;
  only the contract forbids it.
- **The key can be read by every seat.** Its text is inside the manifest, in
  a folder the whole office reads. Keeping the folder inside the company is
  the customer's part.
- **The folder is not encrypted by the program.** Signatures say who wrote a
  file and that it was not changed; they do not hide it. Whoever can open the
  folder can open the audit files, the library and the requests for an
  approval with any program. A request holds what its card says, for the
  approvers, and that can include the text to be sent; the audit log holds
  nothing a call carried (a tool's line there is the program's own fixed
  sentence about the tool). Access to the folder is the company's to set.
- **The admin key lives on one computer.** There is no second copy and no
  recovery. Losing that computer means starting the office again with the
  same licence key and having everybody join again.
- **The end of a seat's own log.** The chain alone shows a line changed,
  taken out of the middle or moved; lines cut off the end leave a chain that
  is intact as far as it goes. A cut is shown only because each seat
  remembers the end of its own log and the administrator's computer
  remembers how long each seat's log was. A line never written, and a cut on
  a log no computer remembers, are not shown.
- **Times are each computer's own clock.** A line's time, a request's time
  and "the first decision" are what the writing computer believed. The end
  of the licence is judged by each computer's own clock too: a seat with a
  wrong date can find the office ended before the others. It writes that as
  its last log line, so the administrator sees a seat that ended early or
  went silent by the time of its last line.
- **Approval rules catch what the assistant recognises.** Its own tools and
  the commands it knows are held against the six actions. A command line or
  a script can send, change or delete in ways it does not recognise.
- **A seat that was away can be shown an old manifest.** A seat that was
  away while somebody was removed still holds the version it last saw. If
  somebody who can write to the folder puts an older manifest back, that
  seat believes it until it sees the newer one; a seat that has seen the
  newer one refuses it and goes on hold.
- **"Private only" trusts the local address.** It keeps to the model address
  the person set as local and does not check that the address is this
  computer.
- **A person can leave.** Nothing keeps a seat in an office against its
  person; where a log is kept, leaving is written to it (at once or when
  the folder next answers) and the administrator sees it.
- **A test licence** works for at most 62 days.
- **Approvals travel as fast as the folder syncs.** A network share is the
  quickest; with a sync tool it is whatever that tool does, and a laptop
  that is away decides nothing until it is back.
- **The log is of deeds.** It records what the assistant did: the tool, the
  outcome and a short line. It never records what was said or answered, and
  it is not a record of what a person did without the assistant.
- **A key cannot be called back.** It works until its last day and the days
  of grace.
- **The company named in a key cannot be checked offline** against who is
  using it. The page shows the name; a person reads it.

## Not done in 2.0.0

- A private Business module (option 3B above).
- A server, a relay or a sync of our own (options 1B and 1C).
- More than one office on one seat, moving the admin key to another
  computer, a second admin key.
- Deciding an approval from a paired phone. A phone sees where the office
  stands, its rules and two counts (requests that wait for this person, and
  this person's requests that wait for others), read only. It does not list
  the requests.

## Consequences

- The repository holds two licences, MIT and (in `clients/internal/business`)
  the Elastic License 2.0. `README.md`, the Debian copyright file and the
  winget manifest say so; `LICENSE` at the top stays the MIT text
  for everything outside `clients/internal/business`.
- Each sale is an invoice and a key issued by hand with a tool that is not
  in this repository. That fits offices counted in tens; it is the thing to
  automate first if they are counted in hundreds.
- The contract carries what the program cannot: one office per key, the key
  kept inside the company, and the company's own duty to tell its people
  about the audit log.

## Amendment of 20.12.2026: the licence text

**Status:** accepted · **Date:** 2026-12-20 (the owner left the choice to
the company's main session)

The first `LICENSE` of the folder was a text of our own, six sentences long.
It allowed reading, building and auditing and said a key was needed, but it
did not say what may not be done with the code (take the key check out,
offer it as a service, remove our notices), gave no patent licence and no
way back for somebody who stopped a violation, and a court would have read
it with no other text to compare it to. It was replaced by a well-known
licence, adopted unchanged, with a short notice on top that names the
licensor (PN SCRIPTS EOOD), the folder it covers and office@pnscripts.com.

| | Elastic License 2.0 (chosen) | FSL 1.1 (Sentry) | BUSL 1.1 (MariaDB) | GitLab EE licence | Our own text |
|---|---|---|---|---|---|
| The key check may not be taken out | yes, in so many words | no such clause | no such clause | only through the subscription terms | only as we wrote it |
| Use without a paid key | not possible without circumventing the check, which is forbidden | allowed: internal use is a permitted purpose | allowed outside production, and in production as far as an "additional use grant" says | development and testing allowed | as we wrote it |
| A competing hosted service | forbidden | forbidden, any competing product | as the grant says | forbidden | as we wrote it |
| Turns into an open licence later | never | Apache 2.0 or MIT two years after each release | the change licence four years after each release at the latest | never | never |
| Known to companies and their lawyers, SPDX id | yes, `Elastic-2.0`, used by Elastic and others since 2021 | yes, `FSL-1.1-ALv2` | yes, `BUSL-1.1` | no, GitLab's own | no |
| Fits a part beside MIT code in one repository | yes | yes | yes | yes, it was written for that | yes |

FSL and BUSL are made for code that becomes open after a few years and that
anybody may use inside a company in the meantime; both would let a company
run the Business functions without a key, and each release would be free
under Apache, MIT or the change licence a few years later. The GitLab EE
licence works only together with GitLab's own subscription terms and is not
a text another company can take. A text of our own protects only as well as
it is written and is the hardest for a customer's lawyer to accept. The
Elastic License 2.0 says the three things this folder needs in plain words:
the key check may not be moved, changed, disabled or circumvented, the
functions it protects may not be removed or obscured, and the software may
not be provided as a hosted or managed service. Elastic wrote it so that
others could adopt it. Reading, building, auditing, testing and changing
the code for oneself stay allowed, and a lawful user keeps the rights
Bulgarian law gives over a computer program whatever a licence says
(article 71 of the Copyright and Related Rights Act, from Directive
2009/24/EC).

The paid right to use the Business functions comes from the contract and
the key, not from this licence. Pull requests that change the folder are
not accepted (`CONTRIBUTING.md`), so all of its code stays the licensor's
and no contributor's rights have to be asked for.

For the person using it: [the Business guide](../guide/business.md)
([на български](../guide/business.bg.md)). For the code:
[`clients/internal/business/README.md`](../../clients/internal/business/README.md).
