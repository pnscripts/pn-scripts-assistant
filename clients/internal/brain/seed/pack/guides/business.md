# Business: one office for a company's assistants

Business is for a company in which several people each have the assistant
on their own computer. It adds one shared office: the same rules for
everybody, documents and skills shared once, a second person's yes before
the actions the company chooses, and a log of what the assistants did.
Everything that is free stays free and works as before. The page is
**Business**, under More sections in the menu. The long guide is
docs/guide/business.md.

The office is managed by people on that page, in the assistant's own
window. The assistant has no tool for it: it cannot start, join, change or
leave an office, and it cannot approve anything for anybody.

## Starting an office
You need a licence key from PN Scripts (the Business page says where to
write for one) and a folder every computer of the office can open and
write to: a network share, or a folder the company already syncs. On the Business page choose **Start an
office**, type the folder's full path, a name for the office, your name,
and paste the key. The page then shows the company, the seats, the last
day and the licence number; the key itself is never shown again. The
folder must be empty and the office's own: not a folder with other files in
it, and not a place where keys or passwords are kept. A test key works for
at most 62 days.

That computer is the administrator's computer: it holds the office's key,
and people, rules and the licence are changed only from it. Choose one that
stays in the company.

## Joining
Choose **Join an office**, type the folder and your name, and press **Look
at the office**. Nothing is joined yet. You see the office's name, the
company in its licence and a fingerprint in four groups: compare it with
the one on the administrator's Business page. You also read what joining
means: whether the office keeps a log of what your assistant does (never
what you say, never its answers), that the office may set rules, and that
when an action needs an approval, what its card says is written to the
office folder for the approvers (it can include the text to be sent). Then
**Join**. While you wait, your page shows your computer's fingerprint; the
administrator sees the same groups beside your name. Read them out, and
the administrator accepts that request and no other. The administrator
accepts you on their computer and gives you a role. Each computer is one
seat.

## Roles
- **administrator**: approves, publishes and removes from the library. The
  administrator's computer also changes the office.
- **approver**: may give the second yes.
- **member**: works under the office's rules.

"May add to the library" is a separate switch for each person.

## Office rules
Set on the administrator's computer, read by every assistant after its
person's own rules, and not switched off on a seat:
- rules in words (up to 50);
- groups of tools switched off for everybody (the names are those of More
  tools);
- **Private only**: no model outside the computer, and the web is not read;
- **Keep a log**, on or off.

## Approval rules
For each of six actions (sending, publishing, saving code, changing files,
buying, deleting) the office says whose yes is needed besides your own:
nobody extra, the administrators, or the approvers. When one applies, the
card says so before your yes. After your yes it stays a waiting card that
says who it waits for, and you can take it back. What the card says is
written to the office folder for the approvers, who must see what they
approve: that can include the text to be sent. After their yes it is
carried out by itself at the next look at the folder. A refusal comes with
their note, shown as text. A request nobody decides ends after seven days.
A request says where it goes and what is attached first; a long one is cut
at its end and says how many characters are not shown. If the office adds
a rule while a card waits, the card waits for that rule too.
If the program stopped between the approval and the deed, the call ends as
not done and says so: ask again.

## Shared library
Documents (one file up to 50 MB) and skills (text up to 1 MB) published
once reach every seat. Documents are read like your own, under the place
"Shared by the office", and are named as sources in answers. Skills are
offered to every assistant. Whoever published something, or an
administrator, removes it. A file that was changed or not signed by a seat
of the office is never loaded, and the page names it with the reason. A
skill cannot have the name of a built-in procedure or of a tool. Two names
that differ only by capital letters or accents are one name. If the folder
offers an older copy than a computer already had, that computer keeps the
newer one and says so.

## The log
For each thing an assistant does: the tool, the time, how it ended and one
short line, which is the program's own sentence about that tool. Nothing a
use of a tool carried is in it: no path, no recipient, no text. A skill and
a tool of an integration are written under one fixed word each. Each line
is signed. Files in the office folder are signed, not encrypted: whoever
can open the folder can read them. The administrator's computer reads every
seat's log and each seat reads its own. The page says of each log
"intact", "broken at line N" with the reason, or "cut after line N" when a
log is shorter than it was, and when each seat last wrote a line. **Export
CSV** saves the shown days as a file in your Documents folder.

## The folder
A seat reads the folder every minute while the Business page is open and
every five minutes otherwise; **Look now** reads it at once. If the folder
cannot be reached, the office's rules keep applying and log lines and
requests wait on the computer until it is back (log lines up to a limit of
5000; more are counted in one line of the log). If the folder is renamed or reached at
another path, point the path the office was chosen with (a link or a mapped
drive) at it: when it is the very same folder on its disk and the same
office is in it, the assistant takes the new place and the log says "folder
moved". A copy of the office (a backup put back, a snapshot, a copy made
elsewhere) is never followed, however current, nor is a path that leads
anywhere else: put the share back where it was. If what is in the folder
cannot be believed (changed by hand, an old copy put back), the office is
on hold on that computer: the page says why and what to do, and the rules
it already had keep applying. If the office's own file on a computer is
deleted or damaged, the office's rules keep applying there and nothing can
be sent for approval; the page offers **Leave the office** (the
administrator sees it in the log) and **Leave and join again**.

## The licence
In the last 30 days the page says how many days are left. For 14 days
after the last day everything keeps working and every seat is told. After
that the Business functions stop on every seat (office rules, approval
rules, the library, the log); everything of your own stays and the free
functions work as before. The administrator enters a new key to go on. The
end is judged by each computer's own clock: a computer whose clock is
ahead stops earlier, writes that in its log, and can leave and join again
once its clock is right.

## Leaving
**Leave the office** asks first. The office's rules and the copies of its
shared documents and skills leave the computer; your conversations,
memory, documents, rules and settings stay. On the administrator's
computer leaving closes the office for everybody.
