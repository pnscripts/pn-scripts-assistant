# When something is wrong

Български: [troubleshooting.bg.md](troubleshooting.bg.md)

Start here: **the log**.

```
~/.local/state/pn-scripts-assistant/logs/pn-scripts-assistant.log
```

`pn-scripts-assistant status` prints that path along with where the data lives.
The file holds the same lines the terminal would have shown, which is the point:
started from the applications menu, there is no terminal to show them. It is
rotated at five megabytes and three are kept, it is readable only by you, and
secrets are taken out of it before it is written.

## It does not start

| What you see | What it means |
|---|---|
| `Assistant is already running on this brain (…) and answering on http://127.0.0.1:8790` | A second copy was asked to open the same brain. Use the one that is running, or serve a different brain with `PN_SCRIPTS_ASSISTANT_DATA_ROOT=<folder>`. |
| `something is already answering on 127.0.0.1:8790` | Something else has the port. Open that address to see what it is, or start elsewhere with `PN_SCRIPTS_ASSISTANT_ADDR=127.0.0.1:9000`. |
| Nothing at all, launched from the menu | Read the log. If it is empty, run `pn-scripts-assistant` in a terminal: the reason will be on screen. |
| It waits for a drive | The brain is on a disk that is not plugged in. Plug it in, or `pn-scripts-assistant start-again` to stop waiting for one that is gone for good. |

## It answers slowly

Minutes, on a machine with no graphics card, is normal for the first question
after it starts: the model reads the whole conversation before it writes a
word. Measured for 1.6 on four processor threads with `qwen2.5-coder:7b`:
**316 s** for the first question (79 s of it loading the model from a USB
disk), 134 s and 153 s for the next two, each offered other tools than the
one before, and **35 s** for the fourth, offered the same tools as the
third, because the model keeps what it has already read
([ADR 0012](../decisions/0012-default-models-for-1.6.md)).

Ask it: *"why are you so slow"*. It answers with the real numbers for this
machine and says what would help.

Two Ollama settings matter more than anything else:

```
OLLAMA_MAX_LOADED_MODELS      # unset, or 2 or more: at 1 every reply evicts the chat model
OLLAMA_HOST=127.0.0.1:11434   # not 0.0.0.0
```

Left unset, Ollama 0.34.0 kept the chat model and the memory model loaded
together (measured for 1.6 on this computer made to report the memory of one
sold as 8 GB and as 16 GB),
and the Ollama the assistant starts itself is given room for three.

## It says it has no model

Ollama is not running, or is answering somewhere else. From 1.6.0 the
assistant starts the Ollama that setup installed by itself when it opens
(the log says "the assistant started its own"); one you installed yourself it
leaves to you. The message names the address it tried:

```
Ollama is not answering at http://127.0.0.1:11434: start it (ollama serve),
or point this at another one with OLLAMA_BASE_URL
```

## It calls tools instead of answering, or ignores what it was told

That was a truncated prompt, fixed in 0.1.0: the whole instruction is now sent
to the model rather than the last quarter of it. `pn-scripts-assistant version`
says which copy you have.

## The microphone hears nothing

`pn-scripts-assistant mic-test` listens once and says what it heard. The
microphone is **off** until you turn it on in the interface; a fresh install
does not open it.

## It keeps the processor busy while nobody uses it

It should not. Measured on 8 November 2026 on four cores without a graphics
card, the program, its page and the display server together, in percent of
one core:

| State | Program and page | Display server |
|---|---|---|
| Window open, touched in the last minute | about 47 % | about 37 % |
| Window open, untouched for a minute (it rests) | about 2 % | about 1 % |
| Window minimised or hidden | about 0.5 % | 0 % |
| No window (`serve`) | about 0.1 % | — |

Before 0.11.0 the untouched window cost 45 % and the display server up to
86 %, all the time. Now, a minute after the last key or mouse movement, the
page holds every timer and animation and keeps one quiet connection open;
the assistant starting to answer, speaking, hearing somebody or wanting a
decision wakes it at once. With *reduce motion* switched on in the system it
rests after ten seconds. A graphics card makes every row lower.

Documents read in the background (PDFs) are read at low priority, so they
never compete with what you are doing.

Reading folders in the background and learning from the last conversation
step aside for a question. While the assistant answers, or while you speak,
nothing new is read; a long piece of learning that is already running is
stopped and done again afterwards, so nothing is lost. In 0.13.0 and
earlier a question asked while a new brain was reading its own guides could
wait about fourteen minutes on a four-core computer without a graphics card.

Ten seconds after you last touched the window it goes calm: the moving
decoration stands still and the page asks for news every ten seconds instead
of several times a second, so what it says stays current at a few percent of
one core. After a minute it rests, and minimised it costs next to nothing.
Anything that happens, and any touch, makes it move again at once.

If an untouched window still costs more than a few percent, something on the
page is not resting: `scripts/load-check.sh` measures it the way CI does,
with a budget for the window in use (the pointer moving over it), for the
calm, the resting and the hidden window, and one for the memory the program
and its page hold. A release is not published when any of them is over.

## A web page cannot reach it, and should not

If something tries to use the assistant's API from a browser tab on another
site it is refused:

```
that request came from somewhere else
this assistant answers to localhost, not to example.com
```

That is deliberate. See [security.md](../audit/security.md).

## Approve does nothing in a browser: "Not from this page"

Answers on cards and the switches for what other programs may ask are taken
only from the assistant's own window. A browser tab pointed at the address
shows everything, and says "Not from this page" when a button is pressed
(a program that posts there is told "That is decided in the assistant's own
window").

Answer in the window. When there is no window (`pn-scripts-assistant serve`,
macOS, a build without one), start it in a terminal and open the link it
prints, once; started any other way, ask for the link with `-desk-link`.
If the assistant's own window says this, close PN Scripts Assistant and open
it again. Why, and what it does not stop: [known limits](known-limits.md).
