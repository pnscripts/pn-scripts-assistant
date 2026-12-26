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

Written for version 2.0.0. Names in *italics* are what the page shows. Why it
is built this way: [ADR 0013](../decisions/0013-business-edition.md).

## What Business adds

- **An office**: the assistants of several people, joined through one folder.
- **Office rules** that reach every assistant and that a person does not
  switch off in the program.
- **Approval rules**: for the actions you choose, somebody else in the
  office must say yes before an assistant acts.
- **A shared library** of documents and skills.
- **A log** of what each assistant did.

There is no server, ours or yours. Nothing about your office is sent to PN
Scripts: the key is checked on your own computers, with no internet needed.

All of it is on the *Business* page, the first entry under *More sections*.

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
  request to join, its own log lines, its requests for approval and its
  decisions there. A person with read only access cannot join.
- **Not inside the assistant's own folder.** The office folder belongs to
  the office, not to a person. A folder inside the place where an assistant
  keeps its memory is refused; do not use somebody's personal folder either.
- **Inside the company.** The folder holds the office's rules, the library,
  the log files, the requests for approval and the licence key itself. The
  files are signed, not encrypted: whoever can open the folder can read
  them. Give access to the people of the office and to nobody else.

Back the folder up the way you back up other company files. The program does
not back it up.

An office moves at the speed of its folder. Each assistant reads the folder
every minute while its *Business* page is open and every five minutes
otherwise, never in the middle of an answer. *Look now* on the page reads it
at once. With a sync tool, add the time that tool takes to copy a change.

## Starting an office

One person starts the office, on the computer that will manage it. That
computer becomes **the administrator's computer**: it holds the office's
key, and the office is changed from it only (people, rules, the licence).
Choose a computer that stays in the company and is backed up.

1. Open the *Business* page in the assistant's own window and choose
   *Start an office*.
2. Fill in the four fields: *The office folder (full path)*, typed, for
   example `/home/name/Office`; *Name of the office*; *Your name in the
   office*; *Licence key (paste it whole)*. Line breaks and spaces in the
   key do not matter.
3. Press *Start the office*.

The page then shows *The office*: the company the key is for, the seats, the
licence's last day and number, and the office's **fingerprint**, sixteen
letters and digits in four groups, for example `ABCD-EFGH-IJKL-MNOP`. The
key itself is never shown again. Give the others the folder's path and keep
the fingerprint at hand: every person who joins compares it with what their
own page shows.

A key that is refused says why, and what you typed stays in the fields: it
is not a licence key, it was changed or PN Scripts did not sign it, it is
signed in a way this version does not know (update the assistant), it is for
another edition, its period has not begun, or its period is over.

A folder that already holds an office is refused: join that office, or
choose an empty folder for a new one.

## Joining an office

On each other computer:

1. Open the *Business* page and choose *Join an office*.
2. Type the folder the administrator gave you and press *Look at the
   office*. Nothing is joined yet.
3. Under *Is this your office?* the page shows the office's name, the
   company in the licence, the seats taken, the *Fingerprint of the office*
   and the notice *What joining means on this computer* (see
   [What every person is told](#what-every-person-is-told-when-they-join)).
4. **Compare the fingerprint** with the one on the administrator's
   *Business* page, by voice or side by side. Do not compare it through the
   folder or by a message that came with the folder's path. If the two
   differ, stop: this is not the administrator's office.
5. Press *Join*. The assistant writes a request to join into the folder and
   the page says *Waiting to be accepted*. Until you are accepted nothing of
   the office applies on your computer; *Take the request back* removes the
   request.

On the administrator's computer the request appears under *Asking to join*
with the person's name, when they asked and their computer's own
fingerprint.

**The administrator compares that fingerprint before accepting.** The person
who asked reads out the fingerprint their own *Waiting to be accepted* page
shows (*This computer's fingerprint*), by voice or side by side, and the
administrator accepts only when it is the one shown beside the request. A
name proves nothing: anybody who can write to the folder can put a request
there under any name, and only the fingerprint says whose computer asked.
When the two differ, press *Decline*.

The administrator then chooses a role, presses *Accept*, and can let that
person add to the library. A seat that was removed keeps its number for
good: a request under the number of a removed seat is refused, and the
person asks again from their own computer.

Why the fingerprint matters: a folder many people can write to could be
swapped for another. The fingerprint is how a new seat knows whose office it
is joining. It is checked once; after that the assistant believes only what
is signed by that same key.

## Seats

A seat is one person's assistant on one computer, in the office's list
(*People*). The key says how many seats the office may have, and the page
shows how many are taken.

- **Two computers are two seats.** A person who uses the assistant on a
  desktop and on a laptop joins from each and takes two places.
- When every seat is taken nobody can be accepted, and the page says so.
- *Remove* beside a person frees the place. On their computer the office's
  rules stop and its shared documents and skills are taken off; their lines
  stay in the log.
- For more seats, ask PN Scripts for a key with more (see
  [Renewing the key or adding seats](#renewing-the-key-or-adding-seats)).

## Roles

| Role | What it may do |
|---|---|
| **administrator** | approve what a rule leaves to administrators or to approvers; always add to the library and remove anything from it |
| **approver** | approve what a rule leaves to approvers |
| **member** | everybody else: works under the office's rules, uses the library, asks for approvals |

Every person reads their own lines in the log, whatever their role.

The role and the administrator's computer are two things. People, roles,
rules, approval rules and the licence are changed on the computer that
started the office, because the office's key is there. That computer is also
the only one that sees who is asking to join and that reads every seat's
log. A second person with the role administrator approves, adds to the
library and removes from it on their own computer, and their page tells them
where the rest is done.

An office always keeps at least one administrator.

## Office rules

Set on the administrator's computer under *Office rules*, the same for every
seat. Every person sees them on their own *Business* page and cannot change
them there.

- **Rules in words.** One sentence each, up to 50 of them, for example
  "Every offer names the date it is valid until". Every assistant in the
  office reads them after its person's own rules. They guide the assistant
  as the person's own rules do; for something that must not happen without a
  second person, use an approval rule.
- ***Tool groups off for everybody*.** The program keeps nine groups of
  tools off until a person switches them on under *More tools*: *Projects,
  hiring and games*; *Originality checks*; *Invoices and VAT*; *Lessons and
  quizzes*; *Subtitles*; *Pictures and video*; *Controlling the computer*;
  *A browser signed in as you*; *Administrator rights*. A group the office
  switches off is off for everybody: under *More tools* it reads *off, by
  your office* and its switch does nothing. A group the office allows is
  still switched on by each person.
- ***Private only*.** No assistant in the office uses a model outside its
  own computer, and none reads the web. A key somebody entered for a hosted
  service is kept and not used. The person's privacy setting then says:
  "Kept private by your office: no model outside this computer is used. Only
  its administrator can change that. Your own setting is kept for later."
  One limit: the program keeps to the model address the person set as their
  local one and does not check that this address is on the same computer.
- ***Keep a log***: on or off. It is on unless the administrator switches it
  off.

A change reaches a seat at its next look at the folder.

**What "cannot be switched off" means.** A person has no switch for the
office's rules in the program, and removing the office's file from their
assistant's folder, or writing another file over it, does not shed them: the
program goes on with the last rules it knew until the person leaves the
office or joins again. Leaving is the person's own choice and it is written
to the log, where the administrator sees it: at once when the office folder
can be reached, and otherwise when it next can (the assistant keeps the
line, and the lines that waited for the folder, for up to 30 days). It is
written when the office keeps a log.

How strong that hold is: as strong as the lock on the assistant's own data.
What the assistant remembers about its office is encrypted with the key of
its data, and a plain file put in its place is not believed. That key is
kept on the same computer, in the keyring of the person's user account (or
in a key file only that account reads). Somebody who works in that account
with other tools and takes the key can take the office out of the
assistant's data, and with it the rules, without a line in the log. The
administrator then sees a seat whose log went silent.

Two more things are outside the program's reach. The end of a licence is
judged by each computer's own clock, so a computer with a wrong date can
find the office ended before the others do; it writes that as its last log
line, and the administrator sees a seat that ended early or went silent by
the time of its last line. And nothing here stops a person from using
another program.

## Approval rules

An approval rule says: **for this kind of action, one of these people must
say yes** besides the person's own yes. Under *Approval rules* there is one
row for each of the six kinds:

| On the page | What it covers | Name in the files |
|---|---|---|
| *Sending* | a message, a mail or a reply in the person's name | send |
| *Publishing* | a post, a comment, anything other people see | post |
| *Saving code* | a commit, a push or a merge in a repository of code | commit |
| *Changing files* | writing, changing or overwriting a file on the computer | files |
| *Buying* | paying, buying, ordering or subscribing | purchase |
| *Deleting* | deleting, removing or wiping something | delete |

A rule catches what the assistant recognises as one of these six: its own
tools, and the commands it knows. It does not catch every way a command line
or a script can send, change or delete something. Treat approval rules as a
second pair of eyes on the assistant's ordinary work, not as a lock on the
computer.

*Send* on the *Mail* page is held by the rule for *Sending* too: the message
waits for the approval and is sent once, after the yes. Not held are the
other things a person does with a button of their own: saving a file on the
pages for tables, forms, translation and accounts, accepting or undoing the
code agent's changes on the *Code* page, moving a message to spam, and
removing a model or a part of the program.

For each kind you choose who approves: *nobody extra*, *administrators*,
*approvers* (administrators count as approvers) or *named people*. You can
add a note for whoever asks.

How it goes:

- A person who **may approve the action themselves** is asked as before, on
  their own card.
- Anybody else says yes on their own card first. The card says beforehand
  that the office also asks for an approval and from whom. After their yes
  it reads *Waits for Vera or Ann in your office*, and a request goes to the
  office folder. The same request is under *My requests* on their *Business*
  page. *Take it back*, on the card or on the page, withdraws it and nothing
  is done.
- Each person who may approve sees it under *Waiting for my approval*: who
  asks, which actions, with which tool, when it ends by itself, and what the
  card said, shown as text and never followed as an instruction. They press
  *Approve* or *Refuse* and may add a note. A count beside *Business* in the
  navigation says how many wait.
- **What the card says is written to the office folder for the approvers.**
  An approver has to see what they approve, so the request holds the card's
  line, and that line can include the text to be sent, a recipient or a file
  name. It stays in the folder until the request is decided, carried out or
  taken back. This is the one place where words of an action reach the
  folder; the log holds none of them.
- The first decision counts. After a yes the assistant of the person who
  asked carries the action out by itself at its next look at the folder,
  once. After a no nothing is done and the person sees the note.
- Nobody decides their own request.
- A request nobody decides ends by itself after seven days.
- If the program stopped between the approval and the action, the request
  ends as approved but not carried out, and says to ask again. It is never
  carried out twice.

A decision is made by a person in the assistant's own window at their
computer. It cannot be made by an assistant, by a sentence in a document or
from a paired phone. An office's approval rule also holds when a person has
given their assistant a goal to work on by itself or has allowed it
everything: the rule is the office's, not the person's.

### A worked example

An office of six. The administrator sets two rules:

- *Buying*: administrators.
- *Sending*: approvers. Note: "Mail to a client is read by a second person
  first."

Ivan is an approver. Maria is a member.

1. Maria asks her assistant to mail an offer to a customer. The assistant
   writes it and shows her the card, which says that her office also asks
   for an approval from Ivan. She reads it and says yes.
2. Her card now reads *Waits for Ivan in your office*. Nothing has been
   sent.
3. On Ivan's computer the request appears under *Waiting for my approval*:
   Maria asks, *Sending*, the mail tool, and what her card said. He presses
   *Approve* and adds "Fine, send it today".
4. At its next look at the folder Maria's assistant finds Ivan's yes and
   sends the mail by itself. Under *My requests* it is listed as approved by
   Ivan and carried out. Her log has that she asked, that it was approved
   and that the mail tool ran; Ivan's has that he decided. Neither log has
   the offer or the customer's address.

If Ivan had written the offer himself, he would have been asked on his own
card only, as before. If he had pressed *Refuse*, Maria would have seen his
note and nothing would have been sent. If Maria is on a train with no access
to the folder, her card says the request is sent when the office folder is
back; Ivan sees it then.

## The shared library

Documents and skills published once and copied to every seat, under *Shared
library*.

- *Add a document*: the full path of one ordinary file, up to 50 MB. The
  library does not check what kind of file it is; the assistant reads it if
  it is of a kind it reads as a document.
- *Add a skill*: a name and the skill's text (when to use it and how), up to
  1 MB, kept as one `.md` file.

A larger file is refused with the limits named. A file in a place the
assistant protects (keys, passwords, its own folder) is not published.

**Who may add:** administrators always; any other person the administrator
has allowed under *People* (*May add to the library*). **Who may remove:**
whoever published the item, or an administrator.

Each assistant copies what it believes from the library to its own computer.
It believes an item only when it is signed by a seat the office lets publish
and the file is exactly the one that was signed. Anything else is never
loaded and is listed under *Not believed, and never loaded* with its reason.
Each seat also remembers the newest library entry it accepted for a name and
does not go back to an older one, so putting an old copy of the folder back
does not bring an old document back on a seat that had the newer one. A
seat that joins afterwards remembers nothing yet and gets what the folder
holds then.

- **Documents** are read like the person's own, before the program's own
  guides and as soon as they arrive. They appear among the
  person's documents as the place *Shared by the office*, which stays while
  the computer is in the office, and an answer names such a document as its
  source the way it names any other.
- **Shared skills** are offered to the assistant like skills a person
  imported, and each person can switch one off on their Skills page. A skill
  the person taught the assistant themselves, or imported themselves, comes
  first when two have the same purpose.

When two items of one kind have the same name, the newest one counts. An
item removed from the library leaves every seat at its next look at the
folder.

## The audit log

For each seat, a list of **what its assistant did**. The page calls it *Log*
(*My lines in the log* for everybody but the administrator's computer).

**In it**, for every line:

- a number and a time (the clock of the computer that wrote it);
- the seat;
- the kind: tool, decision (an approver said yes or no to somebody's
  request: the request's number, whose it is, and approved or refused;
  never the text of the card and never the approver's note), setting,
  library, approval, or office (started, joined, left, a seat accepted or
  removed, rules changed and the like);
- the tool's name, or a fixed word;
- the outcome: done, waiting, refused, failed;
- one short line. For a tool it is the program's own fixed sentence about
  that tool ("Writes a file on this computer."), the same for every use of
  it. A skill and a tool of an integration are written under one fixed word
  each, not under the name somebody else gave them. Lines are written in
  English; on a Bulgarian page the tools' sentences are shown in Bulgarian.

**Not in it:**

- what a person said or typed to their assistant;
- what the assistant answered;
- anything a use of a tool carried: no file name or path, no address or
  recipient, no text of a mail or message, nothing of what came back;
- the contents of documents, mails or files;
- anything a person did on the computer without the assistant.

**Verifying.** Every line is signed by its seat and carries the fingerprint
of the line before it. The page says of each log *intact* with the number of
lines, or *broken at line N* with the reason. What the signatures show: a
line that is not as it was written or not where it was, a line not signed
with that seat's key, a line of another seat, and lines missing before a
line that is still there. Each seat also remembers the end of its own log,
and the administrator's computer remembers how long each seat's log was, so
a log that got shorter is shown as cut. What none of this can show is
written under [What Business does not do](#what-business-does-not-do).

**Export.** Choose the seat and the days, press *Show*, then *Export CSV*.
The program saves the file itself, as `office-log-` with the date, into your
documents folder (your home folder when there is none); it never overwrites
a file and the page says where it was saved. Cells that a spreadsheet would
read as a formula are written so that it does not.

**Who can read it.** In the program: the administrator's computer reads
every seat's log, with the log of a removed person kept and marked *former
seat*; everybody else, a second administrator and an approver included,
reads their own lines. The files themselves are in the office folder, and
anybody who can open the folder can open them with another program. If the
log should be read by the administrator only, that is set with the folder's
own access rights, with one limit: each seat must still be able to write its
own file.

## What every person is told when they join

Before a person presses *Join*, the page shows *What joining means on this
computer*. It says, as the office stands at that moment:

- "This office keeps a log of what your assistant does: which tool, when,
  how it ended and one short line. Never what you say, and never its
  answers." When the log is off it says instead that the office keeps no log
  now, that its administrator may switch one on later, and what it would
  hold.
- "The office may set rules your assistant follows and you cannot switch
  off.", with how many rules in words there are now.
- Which tool groups are switched off for everybody, if any.
- Private only, if it is set.
- For which actions a second person's yes is needed, if any.
- "When an action needs an approval in the office, what its card says is
  written to the office folder for the approvers. That can include the text
  to be sent."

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
- Log lines and requests for approval wait on the laptop and are written to
  the folder when it is back, within the limits below.
- New rules, new library items and decisions on its requests arrive when
  the folder is back.

The page says so across the top: the office folder cannot be reached now,
the office's rules keep applying, and how many log lines and requests for an
approval wait on this computer.

How long things wait: a computer keeps up to 5000 of the office's own lines
and up to 5000 of what its assistant did while the folder cannot be reached.
What a person who left still owes the log is kept for 30 days. Lines over
either limit are not dropped without a trace: one line in the log says how
many were not kept, written when the folder answers (after leaving, that
line is kept for 30 days more).

### The folder moved

The office folder is believed only where it really was when the office was
started or joined. If the folder is renamed or reached at another path,
point the path the office was chosen with at the new place, for example the
link or the mapped drive the office was chosen through. The assistant takes
the new place only when it is the very same folder, as the system knows it
(the same folder on the same disk, not a folder with the same files), and
the folder there holds the same office, signed by the office's key and no
older than the rules it already has. It remembers the new place and writes
one line "folder moved" in its log.

A copy of the office is never followed, however current it is: a backup put
back, a snapshot, or the folder copied somewhere else. What would be written
there never reaches the real folder, so a person removed on the
administrator's computer would still be in the office, and the lines of a
member's log would be lost. A share that is mounted or mapped again under
another name can count as another folder too: then mount or map it back
where it was. When the path leads anywhere else, the page says the folder is
not where it was when it was chosen, and nothing is read or written there:
put the share back where it was, or point the path at it. An office from
2.0.0 learns which folder is its own at its first look after the update that
finds the folder at its place; until then a folder at another place is not
followed. A member can also leave and join again; the administrator's computer
has only these two ways, or closing the office.

One thing to know: a seat that was away while somebody was removed from the
office still believes the list it last saw. If a person who can write to the
folder puts an older list back, such a seat believes it until it sees the
newer one. A seat that has already seen the newer list refuses the older one
and goes on hold.

## Renewing the key or adding seats

A key is for a number of seats and a period. Before the period ends, or when
the office needs more seats, PN Scripts issues a new key against the next
invoice: write to office@pnscripts.com. The current price is on the product
page.

On the administrator's computer press *Enter a new key*, paste it and press
*Check the key*. The page says what the key is for (company, seats, last
day, number) before anything changes; *Use this key* puts it in use. A key
with fewer seats than the office has people is not taken until seats are
removed. Nobody joins again, and the rules, the library and the log stay as
they are. Every seat sees the new key at its next look at the folder.

In the last 30 days of a key every seat's page says how many days are left
and on which day it ends. A member's page adds that the administrator sees
it too and asks for a new key.

A **test licence** is marked *Test licence* beside its number and works for
at most 62 days.

## When the licence ends

- **For 14 days after the last day** everything keeps working. Every seat's
  page says the day the licence ended and how many days are left; the
  administrator is told to enter a new key, everybody else that the
  administrator does.
- **After those 14 days** the Business functions stop, on every seat, and
  every seat's page says so: the office's rules and approval rules, the
  shared library and the log.
  - The copies of the shared documents and skills are taken off each seat.
  - Actions that waited for an approval become the person's own to decide
    again. Nothing runs by itself.
  - Nothing more is written to the log. The administrator's computer still
    reads, verifies and exports what is there.
- **What stays:** everything of each person's own, and the whole free
  program, which is not touched at any point. The office folder and its
  files, the library's originals included, stay where they are; the program
  does not delete them.

Entering a new key on the administrator's computer starts the office again.

## When the office is on hold

A seat that finds something wrong with the office's list in the folder puts
the office **on hold** on that computer and says why: the list is not signed
with the administrator's key this computer knows, it is older than one this
computer has already seen, it names a seat or a computer twice, it has more
seats than the licence is for, its licence is not accepted, or this version
of the program cannot read it. The rules the seat already had keep applying,
and nothing new from the folder is taken until it is put right.

The page says what to do for each. The usual causes are a folder restored
from an old backup (the administrator saves any change on their page, which
writes the newest list again) and a file changed by hand.

## Leaving an office

*Leave the office*, at the bottom of the page, asks first and says what
happens. Taken off the computer: the office's rules and approval rules and
the copies of its shared documents and skills. Actions that waited for the
office become the person's own to decide again. Kept: the person's
conversations, memory, documents, rules and settings. Their lines stay in
the office's log, and the administrator removes the seat to free the place.

On the administrator's computer the action is *Close the office*, because
that computer holds the office's key: leaving ends the office for everybody.
Nobody can change it or renew its licence afterwards, and every seat is told
it is on hold. The folder and its log stay where they are.

## Losing the administrator's computer

The office's key is on the administrator's computer only. In 2.0.0 it cannot
be moved or copied to another computer from the program, and PN Scripts
cannot restore it: we never have it.

If that computer is lost or its disk fails, the office as it stands can no
longer be changed. Start it again:

1. On another computer, start a new office with **the same licence key**,
   in a new, empty folder. The old folder is refused for a new office.
2. Have every person leave the old office and join the new one, comparing
   the new fingerprint.
3. Set the rules and approval rules again and publish the library again.

Keep the old folder: its log files are the record of the old office.

Restoring that computer from a backup has not been tried as a way back, so
do not count on it.

## What Business does not do

- **It is not a server and has none.** Nothing is hosted by PN Scripts, and
  nothing about your office reaches us through the program.
- **It does not lock the free program.** No free function needs a key, with
  an office or without.
- **It does not record conversations.** The log is of what an assistant
  did, never of what was said or answered.
- **It does not prove that nothing else happened.** The log shows a line
  that was changed, moved, written by another key or taken out of the
  middle, and a log that got shorter than a computer remembers it. It cannot
  show a line that was never written, a cut that no computer remembers, or
  work done without the assistant.
- **Its approval rules do not catch everything.** They catch what the
  assistant recognises as one of the six actions: its own tools and the
  commands it knows. A command line or a script can send or delete in ways
  it does not recognise.
- **It does not keep a person in the office.** A person can leave; when the
  office keeps a log that is written to it, at once or when the folder can
  next be reached, and the administrator sees it. Somebody who takes the
  key of the assistant's data from that user account and edits the data
  with other tools can take the office out of it with no line in the log.
  Nothing here stops a person from using another program.
- **It does not keep one clock.** Every time in the log and on a request is
  the clock of the computer that wrote it, and each computer judges the end
  of the licence by its own clock.
- **It is not instant.** An approval reaches the person who asked when the
  folder has carried it and their assistant has next looked.
- **It does not approve from a phone.** A paired phone shows where the
  office stands, its rules, and how many requests wait for you and for
  others. It does not list the requests, and decisions are made at the
  computer.
- **"Private only" does not check where the local model is.** It keeps to
  the model address the person set as local.
- **It does not hide the folder's files or back them up.** Files in the
  office folder are signed, not encrypted: whoever can open the folder can
  read them, a waiting request for an approval with the line of its card
  included. Access rights and backups of the office folder are the
  company's.
- **It does not stop somebody who rebuilds the program.** The source can be
  read, in the repository, under the
  [Elastic License 2.0](../../clients/internal/business/LICENSE), which
  forbids taking the key check out. The key check stops mistakes: a changed
  key, more seats than were bought, a clock turned back. A person who builds the program with the check taken out is stopped
  by the licence and the contract, not by the program.
- **It does not tie a key to one office.** One key per office is a term of
  the contract.
- **It gives the assistant no tool for the office.** No assistant can accept
  a seat, change a rule, approve a request or publish to the library by
  itself. A person does these, in the window.

More limits of the program as a whole: [known limits](known-limits.md).
