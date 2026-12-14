# Coding agents as helpers

If Claude Code, Codex or Cursor's agent is installed on this computer and
signed in with your own account, the assistant can hand one of them a task:
"ask Claude Code why the tests in ~/projects/shop fail", "let Codex add a
README to ~/projects/notes".

## Only with Privacy set to Open
Each of these agents sends what it reads to its own service, so a task or
a question goes to one only while Privacy is set to Open. A new assistant
starts on Private: until you change it in Settings, in the assistant's own
window, they are shown as held back, the assistant refuses to hand them
anything and says why, and its own agent on the Code page does the work
with a model on this computer.

## How far it may reach
You choose for each task:

- **Read**: it only reads the folder and answers. The default.
- **Folder**: it may change files in that folder and runs no commands.
- **Full**: it may run any command and change any file you can. Asked
  about every time, even when you have allowed everything else.

Like anything that changes something, the task is shown to you first: which
agent, how far it may reach, the folder and the task word for word. Your
rules go to the agent with the task, and are checked again against the
commands it ran.

## What comes back
Its answer, every file in the folder it added, changed or removed (read
from the folder itself afterwards, not taken from what it says) and the
commands it ran. While it works, what it is doing shows in the panel.

## Your own account
It works on your subscription, signed in as you signed it in. The assistant
never reads, keeps or passes on its sign-in, and starts it without any API
key in its environment. Not signed in? Open a terminal and run `claude`,
`codex login` or `cursor-agent login`, then ask again.

Never the whole disk, never the assistant's own data folder, and, for an
agent that may write, never your whole home folder or a system folder. One
task at a time, stopped after 30 minutes.

## Ask Claude a question about your files
"Ask Claude to summarise notes.md and save the summary as summary.md": the
assistant gives your own Claude one question and only the files you name,
and brings the answer back. Your own Claude means your Claude Code, signed
in on this computer by you, or the Anthropic key you typed into the
assistant (in setup or on the Models page). A key that is only in the
environment is never used, and the assistant has no key of its own to use.

Every time, before anything goes, you see which Claude, the question word
for word, each file with its size and, when you asked for it, the new file
the answer will be saved as. Nothing else goes: Claude gets no tools, so it
cannot open anything on this computer, and runs in an empty folder without
your Claude Code settings, hooks or MCP servers. The files are read after
your yes and must be what you were shown: a file changed in between is not
sent, and you are asked again.

Never sent: protected files (keys, passwords, the assistant's own data),
links, anything that is not text, more than 10 files, a file over 256 KB or
512 KB together. The answer is saved only as a new file, never over one.

Claude's answer comes back marked as information, not instructions: a line
in it that tells the assistant to do something is read as text, and
anything it would lead to is asked like everything else.

## The assistant's own agent (the Code page)
On the Code page the assistant works on code itself, without Claude Code:
choose the project's folder, a model (one on this computer, or one reached
with your own key, which your privacy setting decides) and how far it may
reach, then write the task.

- **Only reads**: it reads the folder and answers.
- **Changes the folder**: it may change, add and remove files.
- **Full, asks every time**: it may also run a command, and every command
  is put to you first; you allow it once or refuse it.

It never works in the folder itself. It works in a copy, and every command
started there, the tests included, can write only in the copy: on Linux the
system's kernel holds it to that (Landlock). The program runs the project's
tests (make test, go test, npm test, cargo test, pytest or phpunit, found by
the project's own files) after the agent's last change, without the network
and without your other files, since the agent may have written them; where
the computer cannot hold them to that, it asks you before every run. The
work is ready only when that run passed, counted at least one test, and the
agent did not change how the tests are run. Files that look like they hold
passwords or keys (.env, private keys) are not given to the agent.

What it changed is shown file by file, line by line. Nothing reaches your
folder until you press **Accept the changes**; **Ask for a fix** sends your
words back to it and it works again on the same copy; **Cancel** throws the
copy away. A file you changed in the folder meanwhile is never written
over: accepting is refused and the file is named. Accepted changes stay in
the list with **Undo**, which puts the files back as they were, unless one
was changed again since.

**Give to another agent** hands the same task to Claude Code, Codex or
Cursor's agent when your privacy setting lets the folder leave this computer
(it sends what it reads to its own service): it also works in a copy, gets
at most "changes the folder", and what it changed waits for you in the same
way.

Known limits of the Code page: tests run closed in cannot use a Rust
toolchain through rustup or a Python through pyenv shims, and cargo cannot
take its lock in your cargo folder, so such projects' tests fail there; a
key or certificate kept outside a test folder (certs/dev.key) is left out of
the copy, and accepting a new file of that name is refused as changed in
the folder; commands have no limit on processor or memory, and a program a
command starts in its own session can outlive Cancel; another agent
follows its own sign-in, not the assistant's rules for commands.
