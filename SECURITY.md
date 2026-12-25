# Security

This program reads its owner's files, holds what it learns about them in a
database on their machine, and, with their permission, runs commands as
them. A fault in it is a fault in somebody's private life, not only in a
program. Reports are welcome and they are read.

## Reporting a vulnerability

**Do not open a public issue.**

Use GitHub's private reporting: **Security → Report a vulnerability** on
[this repository](https://github.com/pnscripts/pn-scripts-assistant/security/advisories/new).
It is private between you and the maintainer, and it is the preferred route
because the conversation, the fix and the advisory stay in one place.

If that is not available to you, write to **office@pnscripts.com** with
`pn-scripts-assistant` in the subject.

What helps, in rough order of usefulness:

- what an attacker gets, stated plainly: read a file, run a command, read the
  database, reach it over the network;
- how to reproduce it, ideally as a failing test or a `curl` command;
- the version (`pn-scripts-assistant version`) and the system.

You will get a first reply within **seven days**. This is one person's project,
not a company with a rota, and that is said here rather than promising an hour
and missing it.

## What is in scope

Anything that breaks one of these, which are what the program claims about
itself:

| Claim | Where it is enforced |
|---|---|
| It listens on loopback unless its owner deliberately opens it | `internal/brain/server`: `TestListenRefusesNonLoopback` |
| A web page the owner has open cannot reach it | `internal/brain/server/guard.go`: `Origin` and `Host` are both checked before routing |
| A model cannot act by itself: an approved action runs the arguments that were *stored and shown*, never anything supplied with the approval | `internal/brain/brain/approvals.go`, `internal/brain/store/proposals.go` |
| Work on a project is confined to that project's folder, by the kernel | `internal/brain/sandbox/landlock_linux.go`: `Restrict` |
| What may leave the machine follows the privacy mode, and a provider outside it is not even probed | `internal/brain/llm/privacy_test.go`: `TestRouterRefusesForbiddenProviderEvenWhenAskedDirectly`, `TestForbiddenProvidersAreNotProbed` |
| Credentials are not written into logs, conversations, evidence or the database in the clear | `internal/brain/redact` |

## Everywhere it can connect to

A program that reads your files and calls itself local-first is making a claim
you cannot check by reading this page. So the list is in the source, with a
reason beside each entry:
[`clients/internal/outside/outside.go`](clients/internal/outside/outside.go).

A test beside it reads every line of the program and fails if an address
appears that is not on the list. A telemetry endpoint added quietly is not
something that can happen here without somebody also writing down what it is
for.

There is no telemetry, no analytics and no call to anything belonging to this
project. Everything on that list is one of: something you asked it to install,
a documentation site it reads while working, a web search (never in `private`
mode), or a model provider you configured with your own key (only in `open`
mode).

Downloads are checked again at the moment they happen, not only in that list:
`internal/preflight/fetch.go` permits a fixed set of hosts and re-checks
**every redirect hop**, because a release download hands off to a content host
and the first hop being allowed says nothing about the last.

What that list does not cover, stated because it matters as much: addresses
*you* type (your Ollama, your mail server, a paired device, an MCP server, a
smart home) and web pages you ask it to read. Those are the program doing as
it is told.

The trust model these come from is written out in
[docs/audit/security.md](docs/audit/security.md), including who is trusted with
what and how each line is enforced. If you think a row of that table is wrong,
that is a report worth making too.

## What is not in scope

- Somebody with an account on the machine, or physical access to it. This is a
  single-user desktop program; it does not defend its owner against themselves
  or against a person at their keyboard.
- The model being wrong, rude, or confidently mistaken. That is a bug, not a
  vulnerability; open an issue.
- Ollama, the models, and the hosted providers. Report those to them.
- A setting that is dangerous and says so, used deliberately. "Act freely" runs
  commands without asking because somebody chose that; it is documented and it
  is not a vulnerability.

## Which versions are supported

The latest release. This is a young project with one maintainer, and a claim to
support older versions would not be true.

## Notes from the advisory sweep of 2.0.2

Two advisories about other local assistants (29.10.2026 and 26.11.2026) named
eleven classes of fault. Each class was tried against this program with a test
that either passed on the code as it was or failed and was then fixed. The
tests stay in the tree and run on every push. What they found:

- **A link was judged by its own name, not by where it leads (fixed).** A
  write or an edit through a symbolic link was not asked about when the link
  led to a protected place: an SSH key, the brain's own files, a file not made
  yet (a dangling link), or a link to a link. Protection now walks a path one
  name at a time, as the system does, missing targets included, so two dots
  after a link are counted from where the link leads (`project/d/../x` with
  `d` a link into another folder is not `project/x`; the independent review of
  the candidate found the first fix read that path as text). A protected
  folder is asked about as itself, by its own name or through a link to it,
  and not only by what is inside it. On Windows a junction is followed like a
  link (proved on a Windows runner with the system's own `mklink /J`). Six
  tools that write a file had no last check of their own and have it now: the
  document editor, the page photograph of the browser tool, the two game
  builds, subtitles (which also refuse a link under the name they would write)
  and putting a file back. A test calls every tool that asks before it acts,
  with every argument it can recognise as a path, through four kinds of link,
  and checks that nothing protected was written or made. It proves that and no
  more: 134 of its 624 calls are answered by the last check itself, in 8
  tools, and the others stop earlier, most at a program the test keeps away.
  Tools that start other programs with words of the model's choosing
  (commands, coding agents, other programs) write wherever those programs
  write, and are asked about as commands, not as paths. Known and left: a link
  swapped in between the check and the write, hard links, and, until 2.0.3, on
  Windows a path with no drive letter (`\x\y`, `C:x`),
  which is followed now (proved on a Windows runner). Since 2.0.4 a relative
  path is also counted from the folder the same call names, as its tool counts
  it, and asked about by the whole path; before, a build into a link of the
  project was refused at the end instead of asked about, and `../brain/x` was
  met only by the tool's last check. Before a game's trial run the folder for
  its pictures has that last check too, and so has every link in it under a
  name the engine writes (`frame00000000.png`, `frame.wav`, `threejs.png`);
  one put there during the run is not seen. Subtitles are finished in a folder
  of their own and then put in place, so a link put under their name meanwhile
  is replaced and not followed.
- **An answer of the local server could name a folder of the brain (fixed in
  two places).** Undoing a code change with an id that does not exist answered
  with the system's own message, path included; it now says only that the
  change is not kept any more. Accepting the terms when the acceptance cannot
  be written did the same, from an address that answers before the terms are
  accepted; the message is in the log now, not in the answer. A test sends
  hostile ids through every address that takes one in its path (62 addresses)
  and checks that nothing outside the brain is read, written, removed or
  named. Since 2.0.3 a second test does the same for
  names and ids in the JSON body of every address that changes something (60
  addresses, about 3 000 requests; not the one that asks Freemius about a Pro
  key). Neither covers ids in a query, and answers about a place a person
  named still carry an error's own words: those were read by hand, not swept.
- **A Host value with a port that is not a number was read as this computer
  (fixed, hardening).** `127.0.0.1:8896@evil.test` and a value with a comma
  passed the name check. No browser sends such a value, so this was not a way
  in for DNS rebinding, but the check now refuses any port that is not digits.
- **On Linux the window followed any address (fixed).** The Windows window
  has refused to leave the program's own address since 1.0. The Linux window
  had no such rule: a script, a link, a form or a refresh in the page could
  take it to another site, where a page with no address bar above it looks
  like the program. No way to put such a thing into the page was found (see
  the last but one note), so this was the second lock missing, not an open
  door. The window now stays on the addresses the program itself opened. A
  web address that a person pressed goes to the system's browser; one that
  nobody pressed goes nowhere. Tested with a real window on a private
  virtual display, eight ways of leaving (a script, a link, a form, a
  refresh, a new window among them). Since 2.0.4 also tried: a redirect by
  the program's own address, frames inside the page and pages made up on the
  spot (`blob:`), none of which reach the other site, and a link pressed with
  the mouse of that display, which reaches the browser once. A
  script that runs inside a real press counts as the press.
- **Batch files on Windows (new guard).** Windows runs `.bat` and `.cmd`
  through `cmd.exe`, which reads quotes, `%`, `!`, `&`, `|`, `<`, `>`, `^` and
  new lines in arguments as commands, and no quoting is safe for every batch
  file. The program now refuses to start a batch file with such an argument,
  or from a path that holds one, and refuses a program name that ends in a dot
  or a space. The rule sits where the commands of a model, of a coding agent,
  of an MCP server from an imported configuration and of a person's own
  actions are started, and in the start as the administrator. A name with a
  folder in it is looked for in the folder the program is started in as well,
  as Windows does (the independent review found the first rule looked only
  from the program's own folder). Not under the rule: programs the assistant
  starts by names of its own (its recogniser, ffmpeg, the installers of its
  parts) and commands a person typed into Settings. The refusal names the file
  and the number of the word, never the word. The rule is tested as a function
  on every system, and on a Windows runner with a real batch file and its
  `cmd.exe` (plain words arrive as written; a word with one of those
  characters starts nothing). It has not been tried with the coding agents
  themselves. Since 2.0.3 Claude Code and Codex are given the task on standard
  input, as Ask Claude always was, so a task with such a character reaches
  one installed as an npm `.cmd` file; Cursor's agent still takes it as a
  word and is refused it. Also since 2.0.3 the file is started through the
  system's own `cmd.exe` with `/d /v:off /s /c` and its path in quotes, and
  in that path an exclamation mark or one percent sign alone is allowed;
  `&`, `^` and two percent signs are still refused.
- **Proved without a change.** Listening on the network keeps both the name
  check and the origin check, and the program writes no `Access-Control`
  header anywhere. Every address that changes something refuses a request
  from another site, with or without a preflight. An agent or Claude Code is
  started with words, never with a shell line, so metacharacters in the task,
  the model name, the folder name or the environment arrive as text. An
  imported MCP entry cannot bring an approval with it, and a copy of a brain
  carries no standing answers. Nothing in the folder the program is started in
  (a `.env`, a settings file, a whole brain) is read. The page itself moves
  the window only to its own first page, and a link from content is handed to
  the system's browser; a test reads every script and page for this.
- **Test dependencies.** Two npm packages that only the tests install, and
  that are never shipped, were moved to fixed versions: cross-spawn 7.1.2
  (GHSA-ghv9-86vm-4v8m and GHSA-w3gc-668g-rf8f) and hono 4.13.26
  (GHSA-fchq-xxfc-3c5m). `npm audit` is clean for both lock files.

What the sweep left open is listed under "What is honestly not there yet".

## What is honestly not there yet

Written here rather than discovered by somebody who assumed otherwise:

- **Nothing is signed with a certificate.** No Apple Developer certificate, no
  Windows code-signing certificate, no Debian archive key. macOS and Windows
  both refuse the first open and say why; the way past each is in
  [installing.md](docs/guide/installing.md).
- **Provenance is offered instead**, which costs nothing and is in some ways
  better: every released file carries a signed statement binding it to this
  repository, the workflow that built it and the commit it was built from.
  Check any download with no account and nothing installed but the GitHub CLI:

  ```bash
  gh attestation verify <file> --repo pnscripts/pn-scripts-assistant
  ```

  Alongside it, `SHA256SUMS` is published with every release.
- **Builds are reproducible, and that has been checked across two machines.**
  The same commit built on a GitHub Ubuntu runner and on the maintainer's
  desktop produces a byte-identical `.deb`: same SHA-256, not merely the same
  contents. CI also builds it twice on every push and fails if those two ever
  differ, which is what catches a regression before anybody notices.

  So you do not have to take a published checksum on trust: check out the
  commit a release was built from, run `make package`, and compare with the
  `SHA256SUMS` beside the download. Two things it does depend on, the
  toolchain (read from `go.mod`, so it is the same everywhere) and the Debian
  libraries installed on the build machine, which decide the `Depends` line. A
  different Ubuntu release will legitimately produce a different package.
- **A copy of a brain is believed whole.** A copy carries no approvals and
  can be made the brain only from the window, but its files are not sealed. A
  copy that somebody else prepared or changed (its settings, its memory, or a
  file of answers placed beside them) is taken as it is once you choose it.
  Use only copies you made yourself.
- **Putting a file back trusts the path it wrote before.** The undo of a
  write restores the earlier contents to the same path with no last check of
  its own. The question before the tool runs is still asked.
- **Ids inside request bodies were not swept one by one.** The sweep of
  addresses covers every id in a path. Ids sent in a JSON body or a query
  string are checked by each handler and by its own tests, not by one test
  that lists them all.
- **No third party has audited this.** The audits in `docs/audit/` are the
  maintainer's own, written to a fixed vocabulary that distinguishes what was
  measured from what was merely implemented. They are honest, and they are not
  independent.
