# The Business edition

Български: [business.bg.md](business.bg.md)

For a company whose people each have PN Scripts Assistant and want them to
work as one office: the same rules for everybody, documents and skills
shared once, a second person's yes where the company wants one, and a log of
what the assistants did.

Everything in the free program stays free and works as before. Business adds
to it; it locks nothing. It needs a licence key from PN Scripts. The current
price is on the
[product page](https://pnscripts.com/marketplace/pn-scripts-assistant); for a
key, an offer or a question write to office@pnscripts.com. Pro for
individuals is a different thing and is not part of Business.

Written from the design of 2.0.0. Why it is built this way:
[ADR 0013](../decisions/0013-business-edition.md).

## What Business adds

- **An office**: the assistants of several people, joined through one folder.
- **Office rules** that reach every assistant and that a person cannot
  switch off.
- **Approval rules**: for the actions you choose, somebody else in the
  office must say yes before an assistant acts.
- **A shared library** of documents and skills.
- **An audit log** of what each assistant did.

There is no server, ours or yours. Nothing about your office is sent to PN
Scripts: the key is checked on your own computers, with no internet needed.

## The office folder

An office is **one folder that every person in it can reach**. The
assistants do not talk to each other; each one reads and writes that folder.
Everything in it is signed, so each assistant can tell who wrote a file and
whether it was changed.

### Choosing the folder

Use something the company already has:

- **a network share** (a folder on a file server or a NAS that every
  computer opens), or
- **a folder the company already keeps in step** with its own tool (the kind
  that copies a folder between computers).

Three things to get right:

- **Everybody needs to read and to write.** Each assistant writes its own
  request to join, its own audit lines, its requests for approval and its
  decisions there. A person with read only access cannot join.
- **Not inside a brain.** Do not put the office folder inside the folder
  where an assistant keeps its own memory, and do not point it at somebody's
  personal folder. It belongs to the office, not to a person.
- **Inside the company.** The folder holds the office's rules, the library,
  the audit files and the licence key itself. The program signs these files;
  it does not hide them. Whoever can open the folder can open them. Give
  access to the people of the office and to nobody else.

Back the folder up the way you back up other company files. The program does
not back it up.

An office moves at the speed of its folder. With a network share a change is
seen almost at once; with a sync tool it is seen when that tool has copied
it.

<!-- CHECK: how often a seat looks at the folder (the interval), and whether the Business page has a "look now" action. The sentence "almost at once" depends on it. -->

## Starting an office

One person starts the office, on the computer that will manage it. That
computer becomes the **admin computer**: it holds the office's admin key,
and only it can change the office (accept people, set rules, replace the
licence). Choose a computer that stays in the company and is backed up.

1. Open the Business page in the assistant's own window.
2. Choose to start an office and paste the licence key. It may be pasted
   with line breaks or spaces; they are taken out. The page then shows the
   company the key is for, the number of seats, the last day and the licence
   number. After that the key itself is never shown again.
3. Choose the office folder, name the office and say what you are called in
   it.

<!-- CHECK: the order of the steps on the page (key first or folder first), and whether the office name and the admin's own name are both asked for. -->

The page now shows the office's **fingerprint**: sixteen letters and digits
in four groups, for example `ABCD-EFGH-IJKL-MNOP`. Keep it at hand; every
person who joins will compare it with what their own page shows.

A key that is refused says why: it is not a key, it was changed, it was not
signed by PN Scripts, it is for another edition, it has not begun yet, or it
has ended.

## Joining an office

On each other computer:

1. Open the Business page and choose to join an office.
2. Choose the same office folder.
3. The page shows the office's name, the company named in its key, the
   office's fingerprint and a notice (see
   [What every person is told](#what-every-person-is-told-when-they-join)).
4. **Compare the fingerprint** with the one on the admin computer: read it
   aloud over the telephone or look at the admin's page. Do not compare it
   through the folder or by a message that came with the folder's address.
   If the two differ, stop: the folder is not the one the admin started.
5. Say yes. The assistant writes a request to join into the folder.

On the admin computer the request appears on the Business page with the
person's name. The admin accepts it, gives it a role and says whether it may
publish to the library. From then on the seat is in the office.

Why the fingerprint matters: a folder many people can write to could be
swapped for another. The fingerprint is how a new seat knows whose office it
is joining. It is checked once; after that the assistant believes only what
is signed by that same key.

## Seats

A seat is one person's assistant on one computer, in the office's list. The
key says how many seats the office may have, and the Business page shows how
many are taken.

- Accepting a joiner is refused when every seat is taken.
- Removing a seat frees its place for somebody else.
- For more seats, ask PN Scripts for a larger key (see
  [Renewing the key or adding seats](#renewing-the-key-or-adding-seats)).

<!-- CHECK: whether one person with two computers needs two seats (the design makes a seat key per brain, so two computers are two seats). -->

## Roles

| Role | What it may do |
|---|---|
| **Admin** | approve what a rule leaves to the admin or to approvers; always publish to the library and remove anything from it; read every seat's audit lines |
| **Approver** | approve what a rule leaves to approvers |
| **Member** | everybody else: works under the office's rules, uses the library, asks for approvals, reads their own audit lines |

The role and the admin computer are two things. Changing the office itself
(accepting and removing seats, roles, rules, approval rules, the licence)
is done on the admin computer, because that is where the office's key is. A
second person with the role admin may approve, publish and read the log
from their own computer; they do not change the office from it.

<!-- CHECK: that a seat with the role admin on another computer sees the whole audit log and the library controls there, and is shown plainly that changes to the office are made on the admin computer. -->

An office always has at least one admin: the last one cannot be removed or
given another role.

## Office rules

Set by the admin, the same for every seat, and shown to every person on
their Business page, where they can read them and not change them.

- **Rules in words.** Sentences you write, for example "Offers to customers
  are written in Bulgarian and English" or "Never name a customer in a
  public post". Every assistant in the office is given them with its
  instructions, after the person's own rules. The person cannot switch them
  off. They guide the assistant as the person's own rules do; for something
  that must not happen without a second person, use an approval rule.
- **Groups of tools switched off for everybody.** The program keeps some
  groups of tools off until a person switches them on. The office can name
  groups that nobody in it may switch on.
- **Private only.** No assistant in the office uses a model outside its own
  computer. A key for a paid service that a person typed in is kept and not
  used while the rule stands.
- **The audit log**: kept or not. It is kept unless the admin switches it
  off.

<!-- CHECK: the names of the tool groups as the Business page lists them, and that a group switched off by the office is shown as such in Settings. -->
<!-- CHECK: that with "private only" set, a seat whose privacy was open or research says on its page why the hosted model is not used. -->

A new rule reaches a seat when its assistant next reads the folder.

## Approval rules

An approval rule says: **for this kind of action, one of these people must
say yes**. There are six kinds of action, the same ones the assistant's own
rules use:

| Action | What it covers |
|---|---|
| **send** | sending a message: mail and the like |
| **post** | publishing something where others see it |
| **commit** | recording a change in a code repository |
| **files** | changing files on the computer |
| **purchase** | buying or paying |
| **delete** | deleting |

<!-- CHECK: the one-line description of each of the six actions as the Business page words it (the table above is my reading of rules.Actions). -->

For each rule you choose who may approve: the admin, the approvers (admins
count as approvers), or people named one by one. You can add a short note
that the person asking will see.

How it goes:

- A person who **may approve the action themselves** is asked as always, on
  their own card.
- Anybody else says yes on their own card first. That yes is no longer the
  end: the card shows that it waits for the people the rule names, and a
  request goes to the office folder.
- Each of those people sees the request on their Business page, in the
  assistant's own window: who asks, the action, the tool and the same short
  line the card showed. They say yes or no and may add a note.
- **What the card says is written to the office folder for the approvers.**
  An approver has to see what they approve, so the request holds the card's
  line, and that line can include the text to be sent, a recipient or a file
  name. It stays in the folder until the request is decided, carried out or
  taken back. This is the one place where words of an action reach the
  folder; the audit log holds none of them.
- The first decision counts. A yes lets the assistant go on; a no ends it
  and the person sees the note.
- Nobody decides their own request.
- A request nobody decides ends by itself after seven days.

A decision is made by a person in their own window at their computer. It
cannot be made by an assistant, by a sentence in a document or from a paired
phone. An office's approval rule also holds when a person has given their
assistant a goal to work on by itself or has allowed it everything: the rule
is the office's, not the person's.

### A worked example

An office of six. The admin sets two rules:

- **purchase**: the admin.
- **send**: the approvers. Note: "Offers above the price list go to Ivan."

Ivan is an approver. Maria is a member.

1. Maria asks her assistant to mail an offer to a customer. The assistant
   writes it and shows her the card. She reads it and says yes.
2. Her card now says that it waits for an approver. Nothing has been sent.
3. On Ivan's computer the request appears on his Business page: Maria,
   send, the mail tool, and the line from her card. He says yes and adds
   "Fine, send it today".
4. When Maria's assistant next reads the folder it finds Ivan's yes and
   sends the mail. Her audit log has that she asked, that it was approved
   and that the mail tool ran; Ivan's has that he decided. Neither log has
   the offer or the customer's address.

If Ivan had written the offer himself, he would have been asked on his own
card only, as today. If he had said no, Maria would have seen his note and
nothing would have been sent. If Maria is on a train with no access to the
folder, her request waits on her laptop and is written when the folder is
back; Ivan sees it then.

<!-- CHECK: that after an approval arrives the call runs by itself on the asker's computer (and what the asker sees if their assistant was closed in between), or whether the asker has to press something. Step 4 depends on it. -->
<!-- CHECK: where a waiting request is shown to the asker (the card, the Business page, both) and whether the asker can withdraw it. -->

## The shared library

Documents and skills published once and available to every seat.

- **A document** is one file, up to 50 MB.
- **A skill** is one `.md` file of instructions, the same form the
  assistant's own skills have.

**Who may publish:** admins always; any other seat the admin has let
publish. **Who may remove:** the person who published the item, or an admin.

Each assistant copies what it believes from the library into its own
memory folder. It believes an item only when it is signed by somebody the
office lets publish and the file is exactly the one that was signed. A file
that fails this is never loaded, and the Business page lists it as refused
with the reason.

<!-- CHECK: that the Business page lists library files it refused, with a reason a person can read. -->

- **Documents** are read like the person's own documents. An answer that
  draws on a shared document names it as its source, as it does for the
  person's own files.
- **Shared skills** are offered to the assistant like skills a person
  imported. A skill the person taught the assistant themselves, or imported
  themselves, comes first when two have the same purpose.

<!-- CHECK: how an answer shows a source that came from the library (by the document's name only, or marked as shared by the office). -->
<!-- CHECK: which document formats the library takes and reads (the same list as the person's own documents), and what the page says for a file over 50 MB. -->

When two items of one kind have the same name, the newest one counts. When
an item is removed from the library, it is removed from every seat's copy
the next time that seat reads the folder.

## The audit log

For each seat, a list of **what its assistant did**.

**In it**, for every line:

- a number and a time (the clock of the computer that wrote it);
- the seat;
- the kind: a tool was used, the person said yes or no on a card, a setting
  was changed, something was published to or removed from the library, an
  approval was asked for or given, or something about the office itself
  (joined, left, a rule changed);
- the tool's name, or a fixed word;
- the outcome: done, refused, failed and the like;
- one short line. For a tool it is the program's own fixed sentence about
  that tool ("Writes a file on this computer."), the same for every use of
  it. A skill and a tool of an integration are written under one fixed word
  each, not under the name somebody else gave them.

**Not in it:**

- what a person said or typed to their assistant;
- what the assistant answered;
- anything a use of a tool carried: no file name or path, no address or
  recipient, no text of a mail or message, nothing of what came back;
- the contents of documents, mails or files;
- anything a person did on the computer without the assistant.

**Verifying.** Every line is signed by its seat and carries the fingerprint
of the line before it. The admin's Business page checks each seat's log and
says "intact", or "broken at line N" with the reason: a line was changed,
a line is missing, a signature does not fit, a line belongs to another
seat. What this cannot show is written under
[What Business does not do](#what-business-does-not-do).

**Export.** The admin can filter by seat and by day and export the lines as
a CSV file for a spreadsheet. Cells that a spreadsheet would read as a
formula are written so that it does not.

**Who can read it.** In the program: an admin reads every seat's lines; a
member reads their own. The files themselves are in the office folder, and
anybody who can open the folder can open them with another program. If the
log should be read by the admin only, that is set with the folder's own
access rights, with one limit: each seat must still be able to write its own
file.

<!-- CHECK: whether an approver who is not an admin sees more of the audit log than their own lines. -->

## What every person is told when they join

Before a person says yes to joining, their assistant shows them a notice:
that this office keeps an audit log of what their assistant does, and that
the office may set rules for their assistant, switch off groups of tools and
require approvals.

<!-- CHECK: the exact wording of the notice at joining, in English and in Bulgarian, and whether it says the log is kept when the admin has switched the audit log off. -->

Why this matters: a log that people do not know about is a different thing
from one they agreed to work with. The program tells each person once, at
the moment they join. The employer should say it too, in its own words and
in its own policies: what is logged, who reads it and for what purpose. The
company is responsible for its own notices to its staff; this guide is not
legal advice.

## Away from the office

A laptop that cannot reach the folder (at home, on a train) goes on working:

- The office rules and approval rules it last received keep applying.
  Leaving the network does not loosen anything.
- Audit lines and requests for approval wait on the laptop and are written
  to the folder when it is back. Nothing is lost.
- New rules, new library items and decisions on its requests arrive when
  the folder is back.

The Business page says when the folder cannot be reached.

<!-- CHECK: that the Business page (and the member's page) says plainly when the folder cannot be reached and how many lines and requests are waiting. -->

## Renewing the key or adding seats

A key is for a number of seats and a period. Before the period ends, or when
the office needs more seats, PN Scripts issues a new key against the next
invoice: write to office@pnscripts.com. The current price is on the product
page.

On the admin computer, enter the new key on the Business page. It replaces
the old one for the whole office; nobody joins again, and the rules, the
library and the log stay as they are. The page shows the company, the seats
and the last day of the new key: read them before you confirm.

In the last 30 days of a key the Business page says how many days are left.

<!-- CHECK: that every seat is shown the "days left" notice in the last 30 days, or only the admin. -->

## When the licence ends

- **For 14 days after the last day** everything keeps working, and every
  seat says that the licence has ended and until when the office goes on.
- **After those 14 days** the Business functions stop, on every seat:
  - the library stops syncing and nothing can be published;
  - office rules and approval rules no longer apply;
  - the audit log stops.
  Every seat says so plainly.
- **What stays:** everything already on each computer, and the whole free
  program, which is not touched at any point. The office folder and its
  files stay where they are; the program does not delete them.

Entering a new key on the admin computer starts the office again.

<!-- CHECK: that during the 14 days every seat (not only the admin) is told the licence has ended and the day the office stops, and that after them every seat says the Business functions have stopped. -->

<!-- CHECK: after the licence has ended, whether the library documents and skills already copied to a seat stay in use by its assistant, and what becomes of requests still waiting for an approval. -->
<!-- CHECK: that the admin can still read and export the existing audit log after the licence has ended. -->

## When the office is held

A seat that finds something wrong with the office's manifest **holds** the
office and says why: it is not signed by the key this seat checked at
joining, it is older than one this seat has already seen, it lists more
seats than the key allows, two seats share an id, or its licence is refused.
While held, nothing new is accepted from the folder: no new seat counts and
no new approver decides. Tell the admin; the usual causes are a folder
restored from an old backup or a file changed by hand.

## Leaving an office

A person can leave from their Business page. Their assistant forgets the
office: its rules and approval rules no longer apply to it. The admin then
removes the seat from the list, which frees the place. The audit lines the
seat wrote stay in the office folder.

<!-- CHECK: what happens on leaving to the library documents and skills copied to that computer (removed or kept). -->
<!-- CHECK: whether the audit log of a removed seat can still be verified on the admin page (the code note says it needs the key the seat had). -->

## Losing the admin computer

The office's admin key is on the admin computer only. In 2.0.0 it cannot be
moved or copied to another computer from the program, and PN Scripts cannot
restore it: we never have it.

If that computer is lost or its disk fails, the office as it stands can no
longer be changed. Start it again:

1. On another computer, start a new office with **the same licence key**,
   in a new, empty folder.
2. Have every person leave the old office and join the new one, comparing
   the new fingerprint.
3. Set the rules and approval rules again and publish the library again.

Keep the old folder: its audit files are the record of the old office.

<!-- CHECK: whether a restored backup of the admin computer's brain folder brings the admin key back (it is sealed with that brain's key), so that a backup is a way out; and whether the program refuses a second office started in a folder that already holds one. -->

## What Business does not do

- **It is not a server and has none.** Nothing is hosted by PN Scripts, and
  nothing about your office reaches us through the program.
- **It does not lock the free program.** No free function needs a key, with
  an office or without.
- **It does not record conversations.** The audit log is of what an
  assistant did, never of what was said or answered.
- **It does not prove that nothing else happened.** The log shows a line
  that was changed or taken out. Lines cut off the end of a seat's own log
  are not detected, and neither is work done without the assistant.
- **It does not keep one clock.** Every time in the log and on a request is
  the clock of the computer that wrote it.
- **It is not instant.** An approval reaches the person who asked when the
  folder has carried it.
- **It does not approve from a phone.** A paired phone shows the office's
  status, its rules and the requests waiting for you, to read only.
- **It does not hide the folder's files or back them up.** Files in the
  office folder are signed, not encrypted: whoever can open the folder can
  read them, a waiting request for an approval with the line of its card
  included. Access rights and backups of the office folder are the
  company's.
- **It does not stop somebody who rebuilds the program.** The source can be
  read, in the repository, under
  [its own licence](../../clients/internal/business/LICENSE). The key check
  stops mistakes: a changed key, more seats than were bought, a clock turned
  back. A person who builds the program with the check taken out is stopped
  by the licence and the contract, not by the program.
- **It does not tie a key to one office.** One key per office is a term of
  the contract.
- **It gives the assistant no tool for the office.** No assistant can accept
  a seat, change a rule, approve a request or publish to the library by
  itself. A person does these, in the window.

More limits of the program as a whole: [known limits](known-limits.md).
