# Models, and which one answers

## On this machine, by default

The assistant talks to [Ollama](https://ollama.com) on `127.0.0.1:11434`. Two
models are used for different things: one that answers and does the work, and a
small one (`bge-m3` on a new install) that turns text into vectors so that
memory and documents can be searched by meaning rather than by keyword.

Which model answers depends on the computer, and the choice is written in one
table (`clients/internal/modeldefaults`) that setup, the first start and the
Settings page all read: `llama3.2:1b` under 8 GB of memory, `llama3.2:3b` up
to 16 GB, `qwen2.5-coder:7b` from 16 GB without a graphics card, `qwen2.5:7b`
with one. The two in the middle were measured on four processor threads; how, and
what came out, is in
[the decision record](../decisions/0012-default-models-for-1.6.md). Without a
card the program says an answer will be slow rather than leaving you to
discover it.

An install from before 1.6 keeps the model it answered with, and its memory
is searched with the model that made it (`nomic-embed-text` then), whatever
the settings name: vectors of two models are never compared.

## How much it is given to read

A conversation turn is bigger than it looks: who the assistant is, the tools it
may call, what it remembers that is relevant, and the conversation so far.
Measured here: **6,338 tokens** for "say hello" with 39 tools offered.

Ollama's own window is 4,096 tokens and it discards what does not fit, silently
and from the beginning, which is where the instructions are. Until 0.1.0 that
was happening on every turn: the model was handed the tail of a tool list and
a question, and behaved exactly as something would that had never been told
what it was.

Each request now asks for a window sized to itself, rounded up to a step,
capped by how much memory the machine has, and never shrunk back within a run,
because Ollama reloads the model whenever the window changes, and the reload
throws away everything it had already read.

That last part is why the second question in a conversation is ten times
faster than the first.

## What it knows about your machine

Every turn carries a short inventory: what is installed, what is here but not
ready, and what is missing:

```
On this machine, now:
Thinks with: Ollama 0.34.0
Writes code with: Claude Code 2.1.215, Codex 0.155, Cursor's agent
Languages: .NET 9.0.121, Go 1.26.6, Java 21.0.6, Node.js 22.23.2, PHP 8.4.25, Python 3.12.3
Game engines: Godot 4.7.1, Unity
…
```

That is why "can you make a Godot game" gets an answer about *your* Godot
rather than about game engines in general, and why it can say that Claude Code
is installed and signed out rather than behaving as though it did not exist.
It is read at start-up, kept for ten minutes, and read again the moment you
press **Look again** or switch something off.

The tools it is offered for a given turn are chosen from the same reading: what
every turn needs, what this conversation has already used, what your message
plausibly needs, and a budget, because every tool description is read again on
every turn, and on a machine with no graphics card that is minutes.

## Hosted models

Keys for Anthropic, OpenAI, OpenRouter and the rest can be set in the System
tab, and none is required. Which one answers a given turn depends on the
privacy mode and on what is signed in; the local model is always the fallback,
so a service being out of allowance degrades rather than fails. A new install
is `private` (from 1.6.0): a key is kept and not used, and Claude Code, Codex
and Cursor's agent are given nothing, until privacy is set to `open` in the
assistant's own window.

**In open mode, your messages and the memory recalled for that turn are sent
to the hosted provider you chose; the memory database itself stays on your
machine.** In `private` and `research` mode memory goes to no hosted model.
Recalled memory is assembled from your disk rather than typed by you, which is
why it only leaves when privacy is set to `open`.

## Who writes code

For real work (building a project, writing a game) the choice is made per
piece of work: Claude Code or Codex on your own subscription first, then a
model on this machine. It switches before a limit is hit and falls back when a
service is signed out, and every decision and switch is recorded as evidence
you can read afterwards.

Checking, running and building are never a model's word: the program runs the
engine itself and reports what happened. See
[ADR 0005](../decisions/0005-choose-how-work-is-done.md).
