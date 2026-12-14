# ADR 0012: Default models for 1.6, and a prompt whose start does not change

**Status:** accepted · **Date:** 2026-12-14 · **Supersedes:** nothing. The
models named in older guides and in the comments of `llm/choose.go` were
choices of their day; this is the first time they are written in one place.

## The request

Plan item 6 of 1.6: newer default models, decided by measurement on the
computer this project is built on, one source of truth for them, and a prompt
whose start stays the same from turn to turn so that Ollama does not read it
again. An install that already exists keeps its models.

## The computer and the method

Intel Core i5-7500, four cores and four threads, no graphics card that runs
models, 31 GB of memory, Linux 7.0, models on a USB hard disk. Ollama 0.34.0,
the version installed on this computer, started as a second copy on its own
port with its own folder of models; the owner's Ollama and models were not
touched. **Setup installs Ollama 0.40.17 on a new computer, and nothing here
was measured on that version.**

Every model was measured through the program's own client
(`llm.Ollama`, thinking switched off the way the program switches it off) by
the test `TestMeasureCandidates` in `clients/internal/brain/modelcheck`,
which runs only when asked (`PN_MODEL_CHECK_OLLAMA`). Three runs of
everything; the table has the median. A run began only with the load of the
computer under 3.

- **Load**: Ollama's own count of the time to load the model, after it was
  unloaded. The files are on a USB disk and what the system still held of
  them in memory was not controlled, so this number says more about the disk
  than about the model.
- **First word**: from asking to the first word of the answer, the model
  already loaded, a one-line persona, a plain question in Bulgarian and one
  in English.
- **Words a second**: Ollama's count of tokens written over the time it took.
- **Memory**: what `ollama ps` says the model holds with a window of 4,096
  tokens, and beside it the most the model's own process held (`VmHWM`).
- **Tools**: six turns, three times each, with six of the program's real
  tools and their real schemas (`read_file`, `list_directory`, `write_file`,
  `remind_me`, `list_reminders`, `web_search`). Four turns need one tool
  with the right arguments, in English and in Bulgarian; two are a greeting
  and a thank-you and need none. A turn is right when the call arrives as a
  call (not as text), names the right tool, and its arguments are valid JSON
  that satisfies the schema and carry the path or the words asked for.
- **Bulgarian**: ten short passages with a question each, three times each.
  Eight questions have their answer in the passage; two ask for something
  the passage does not say. Scored by rule, not by reading: the answer is in
  Cyrillic, names the facts asked for (or says "не е посочен" for the two),
  and has no number that is in neither the passage nor the question.

The rules are in `modelcheck.go` and have tests of their own.

## What was measured

Three runs each, the median. "Reads" and "writes" are Ollama's own counts of
tokens over the time they took, on a short prompt.

| Model | Download | Load | First word BG / EN | Reads / writes, tokens a second | Memory (`ollama ps`) | Tools right | Bulgarian right |
|---|---|---|---|---|---|---|---|
| llama3.2:3b | 2.0 GB | 3.4 s | 0.93 s / 0.42 s | 205 / 5.1 | 2.4 GB | 17 of 18 | 22 of 30 |
| llama3.2:3b, again | | 3.9 s | 1.43 s / 0.75 s | 113 / 6.7 | 2.4 GB | 15 of 18 | 21 of 30 |
| qwen2.5-coder:7b | 4.7 GB | 88.8 s | 1.49 s / 0.79 s | 92 / 5.7 | 4.8 GB | 6 of 18 as calls (18 with the program's own reading, below) | 27 of 30 |
| qwen3:8b | 5.2 GB | 100.6 s | 1.91 s / 1.34 s | 60 / 5.0 | 5.7 GB | 18 of 18 | 29 of 30 |
| qwen3:4b | 2.5 GB | 37.5 s | 1.06 s / 0.69 s | 107 / 8.4 | 3.0 GB | 11 of 18 | 0 of 30 |

llama3.2:3b was measured twice because neither run was clean: during the
first, this work's own compiles and a checksum of a download ran beside it;
the second began at a load of 2.9 and other work on the computer took it to
about 6. The two rows are the size of the error of everything here: three
tool turns and one or two Bulgarian answers either way are noise.

What the numbers do not show by themselves:

- **qwen3:4b answers with its reasoning.** With thinking switched off the
  way the program does it, its answer still began "Okay, the user wants me
  to…" in English, every time, in every Bulgarian passage, and seven tool
  turns ended in that text instead of a call. The 8b model of the same
  family does not do this. qwen3:4b is not usable here on Ollama 0.34.0.
- **qwen2.5-coder:7b wrote every call out as text.** In all twelve turns
  that need a tool it named the right tool with the right arguments, as
  JSON in the answer instead of a call; not once did a call arrive as a
  call. The six it is counted right on are the six turns that need no tool.
  The program reads such an answer back into the call
  (`agent.recoverToolCall`), so in the program all eighteen work.
- **llama3.2:3b** called a tool on a thank-you (once in the first run, in
  all three runs of the second), and lost its Bulgarian points mostly on the
  two questions whose answer is not in the passage: it answered them anyway.
- **gemma3:4b was not downloaded.** Its page in the Ollama library lists no
  tool support (read 14.12.2026), and an assistant that cannot call a tool
  is not a candidate.

Licences, read from the models themselves (`ollama show`): qwen3 Apache 2.0,
llama3.2 the Llama 3.2 Community License, bge-m3 MIT; qwen2.5-coder:7b
Apache 2.0 by its library page.

## Decisions

1. **One table.** `clients/internal/modeldefaults` holds one row for each
   class of computer: the model that answers, its download, and the model
   for memory. The settings' default, setup's recommendation and its list,
   what setup downloads for memory, what the first start fetches when
   nothing is installed, the order a new brain prefers its models in, and
   with it the Settings page's cards, all read that table.
   `TestEveryPlaceNamesTheTablesModel` holds them to it.

   | Class | Memory the system reports | Answers | Remembers |
   |---|---|---|---|
   | tiny | under 8 GB | llama3.2:1b (not measured) | bge-m3 (not measured there) |
   | small | 8 GB to under 16 GB | llama3.2:3b | bge-m3 |
   | capable | 16 GB or more, no graphics card | qwen2.5-coder:7b | bge-m3 |
   | generous | 16 GB or more with a graphics card | qwen2.5:7b (not measured) | bge-m3 |

   Memory is counted in whole gigabytes rounded down, as setup always did,
   so a computer sold as "16 GB" reports about 15.5 and is in the small
   class. That boundary was not moved here.

2. **No class changes the model that answers.** The rule of this item: a
   newer model takes a class only where it is clearly better on that class
   of computer. None was.
   - *Small* keeps llama3.2:3b. The only newer model small enough,
     qwen3:4b, is unusable (above).
   - *Capable* keeps qwen2.5-coder:7b. qwen3:8b asks for its tools in the
     proper form every time and qwen2.5-coder:7b never does, but the
     program reads the other form, so both end in the right call. In
     Bulgarian the two are within the error (29 and 27 of 30). And qwen3:8b
     reads a prompt a third slower (60 against 92 tokens a second), writes
     an eighth slower and holds 0.9 GB more, on a computer where reading
     the prompt is most of the wait; through whole turns it was the slower
     of the two (below). Better in form, worse in
     speed: not clearly better. It is added to setup's list as a choice,
     and giving it the class later is one line of the table.
   - llama3.2:3b was not given the capable class either. It reads a short
     prompt twice as fast, but through whole turns it was no quicker than
     the 7B model (below: it asks for a tool it does not need and is asked
     twice), and it answered Bulgarian passages right 22 and 21 times of 30
     against 27. Until now the running program preferred it to the 7B model
     on any computer without a card when both were installed, while setup
     installed the 7B one from 16 GB: a new install now follows the table
     in both places.
   - *Tiny* and *generous* were not measured.

3. **A computer nothing is known of is named the small class's model.**
   The model the settings name is fetched at a start that does not find it,
   so the name written blind (`config.Default`) has to run on every
   computer that can run a model: llama3.2:3b, 2.0 GB, where it was
   qwen2.5-coder:7b, 4.7 GB. Setup, which reads the memory, writes the
   class's own model into the settings.

4. **One model for memory and documents on a new install: bge-m3.**
   Documents were already embedded with it (measured on Bulgarian on
   06.12.2026, where nomic-embed-text put the right passage first for 8 of
   30 questions). Memory used nomic-embed-text. One model for both is one
   model loaded instead of two, and a download of 1.2 GB where it was
   0.3 GB. It is the same on every class, because the settings name one
   model for memory and a start fetches the one they name; under 8 GB it
   was not measured.

5. **A memory is asked with the model that made it.** Memory vectors were
   keyed by their length only. A settings file naming another model, or a
   new default, made the next question be compared with vectors of another
   model: silently skipped when the lengths differed, silently compared
   when they did not. The store now writes down the model that made its
   memory (table `memory_embedder`, migration 47) and that model is asked,
   whatever the settings name. Changing it is `Brain.ReEmbed` (the route
   `POST /api/models/embedding`; no page offers it), which now works every
   vector out first and replaces them and the name in one transaction, for
   every fact that has a vector (the retired ones too: a restored fact used
   to come back with its old vector), and is refused if something was
   learned meanwhile and left out. Nothing is re-embedded by itself: an
   older install keeps nomic-embed-text for its memory. A button that moves
   a memory to the new model is not built.

6. **An install from before 1.6 keeps its models, and downloads nothing by
   itself.** Where neither its settings file nor the environment names a
   model, a brain from before (`config.Born`) reads the names every earlier
   release read, `qwen2.5-coder:7b` and `nomic-embed-text`. The order it
   picks among its installed models in is the one it had: only a brain made
   under 1.6 is led by the table. Setup's check for "a model for memory" is
   satisfied by any embedding model, so an older install is not sent back
   to setup for bge-m3. `TestAnUpgradeKeepsItsModelsAndFetchesNothing` and
   `TestAnUpgradeKeepsTheOrderItsModelsWerePickedIn` hold it.

7. **The start of the prompt does not change between turns.** The persona
   carried, in its middle, where things are on the computer, what is
   installed and how much is remembered; each fact learned changed the
   prompt from that point on. Those three now travel with the question,
   after everything that stays (`ThingsNow`, `Brain.nowFor`); the record of
   a conversation still shows all of it. No sentence of the persona was
   removed, and the owner's rules stay where they were, in the part that
   does not change. One paragraph was added that tells the model it is
   given the present state with each question.

8. **Loading a model ahead of a turn keeps its window.** Found while
   measuring: the call that loads the chat model at the start of every
   turn, and every eight minutes, named no window, which Ollama reads as
   4,096 tokens. A model answering with 8,192 was loaded again at 4,096
   and again at 8,192 by the turn itself, and each load threw away
   everything the model had read. The call now names the window the model
   has (`TestWarmingAModelKeepsTheWindowItHas`). The same call loaded the
   model the settings name, not the one that answers; it now loads the one
   that answers (`TestTheModelLoadedAheadOfATurnIsTheOneThatAnswers`).

9. **For Ollama, a note for one question is sent with that question.**
   What is recalled for a question and the present state were sent as
   system messages after the conversation. The templates of all three
   families measured move every system message to the top, so those notes
   landed between the persona and the conversation and the whole
   conversation was read again every turn. `llm.Ollama` now puts such a
   note at the head of the message it belongs to, between two fixed lines
   that say the person did not write it; a message of the person's that
   contains those lines has them taken out. Measured below: fewer tokens
   read. The ten Bulgarian passages, which are handed over exactly this
   way, were answered right, as a note and as a system message: 26 and 25
   times of 30 by llama3.2:3b, 28 and 30 by qwen3:8b, 25 and 28 by
   qwen2.5-coder:7b. Every miss, in both forms, was on the two questions
   whose answer is not in the passage, and most of them were a right
   refusal in other words than the rule accepts, or in English. Two models
   of three scored lower with the note, by less than the same model differs
   from one run to the next (three of 30); no loss was shown, and none was
   ruled out.

## What a turn costs to read

`TestWhatATurnCostsToRead` (run only when asked): a whole brain on a scratch
folder with a profile, three rules and six things remembered, asked four
typed questions in one conversation with its tools offered (15 to 18 of
them, about 2,600 tokens of schemas); one more thing is learned between the
second and the third. The program reads `prompt_eval_count`,
`prompt_eval_duration` and `load_duration` from the same client that asks
(`llm.Response.Reading`). `prompt_eval_count` is the whole prompt whether or
not it was read again, so the tokens really read are taken from the scratch
server's own log ("prompt eval time = … / N tokens").

llama3.2:3b, the first time the model is asked in each turn, tokens in the
prompt → tokens read:

| Tree | Turn 2 | Turn 3, after a fact | Turn 4 | Model loaded again |
|---|---|---|---|---|
| dev (14e8191) | 4,892 → 4,892 | 5,035 → 5,035 | 5,834 → 5,834 | every turn |
| dev with the window fix only | 4,935 → 3,250 | 5,063 → 3,835 | 5,862 → 4,177 | no |
| the new order, notes still system messages | 5,009 → 3,246 | 5,151 → 3,455 | 5,950 → 4,187 | no |
| this branch | 4,379 → 2,752 | 4,511 → 2,745 | 4,579 → 2,696 | no |

Every model call of turns 2 to 4 together: 20,438 tokens read on dev, 9,467
on this branch. In seconds, for the first call of turns 2, 3 and 4: 119, 122
and 160 on dev (load of the computer about 2.5) and 109, 118 and 80 on this
branch (measured with other work on the computer, load 5 to 11, so the
seconds understate the difference and the tokens are the result). The prompt
sizes differ between rows because the model's own answers do.

What is still read every turn on llama3.2:3b is its tools: its template
writes the tool list into the last message, so about 2,600 tokens of
schemas are read with every question whatever the program does.

The same four questions on this branch with each model, whole turns in
seconds (from the question to the end of the answer), and under them the
tokens read by the first call:

| Model | Load of the computer | Turn 1 | Turn 2 | Turn 3 | Turn 4 | Model asked, times a turn |
|---|---|---|---|---|---|---|
| llama3.2:3b | 5 to 11 | 414 | 165 | 235 | 112 | 2 |
| | | 4,183 | 2,752 | 2,745 | 2,696 | |
| qwen2.5-coder:7b | 3 to 4 | 237 | 130 | 139 | 31 | 1 |
| | | 4,182 | 2,273 | 2,488 | 349 | |
| qwen3:8b | 5 to 11 | 501 (201 of it loading from the disk) | 175 | 201 | 65 | 1 |
| | | 4,179 | 2,301 | 2,559 | 368 | |

The loads differ, so the seconds of one row are not to be set against
another's to the second. What the table does show: the two qwen models read
almost nothing in turn 4, which was offered the same 15 tools as turn 3
(turns 2 and 3 were each offered a different list than the turn before);
llama3.2:3b reads about 2,700 tokens every turn whatever is offered; and
llama3.2:3b asked for a tool it did not need in every turn, so each of its
turns is two rounds of the model. On this computer the 7B model is no slower
through a whole turn than the 3B one. Dev's first turn at a load of 2.5 took
142 seconds with llama3.2:3b. Not measured on dev with the qwen models: the
reload on dev does not depend on the model.

## Where the tools are in the prompt

Read from the templates in the Ollama registry and confirmed by timing
(`toolscost.py` in the notes of this work: a long first question, six tools,
then a seventh):

| | llama3.2:3b | qwen3:8b |
|---|---|---|
| Where the template writes the tools | in the last message | at the top, after the system text |
| Second turn, the same six tools | 1,894 tokens, 39.2 s | 2,253 tokens, 4.6 s |
| Third turn, a seventh tool added at the end | 1,999 tokens, 15.7 s | 2,356 tokens, 91.6 s |
| The same again, nothing changed | 0.1 s | 0.3 s |

So with the qwen templates (qwen3, qwen2.5-coder) a list of tools that
changes costs the whole conversation: everything after the system text is
read again. The program offers tools by the words of the request, so the
list changes often: in the four questions above it was 15, 18, 15 and 15
tools, three different lists. With llama3.2 the list rides in the last
message and costs its own length every turn, and the turn before it is read
once more because it no longer carries the list.

**Proposed, not built:** keep the tools offered in a conversation stable.
Once a tool has been offered in a conversation it stays offered, and new
ones are added at the end of the list. On qwen3:8b that is the difference
between turn 3 and turn 4 above, about 2,200 tokens and over two minutes a
turn on this computer. Not built here because it changes what a small model
is shown (more tools, more wrong calls: llama3.2:3b called a tool on a
thank-you with six on offer) and every list of tools in the program is held
by tests of what may be offered; it needs its own measurement of wrong
calls.

## Memory on a small computer

The open question of 06.12: with the chat model loaded, does embedding a
question with bge-m3 put the chat model out, or need more memory than an
8 GB or 16 GB computer has? Measured with a second scratch Ollama 0.34.0
that was shown a smaller computer's `/proc/meminfo` (bubblewrap), with
`OLLAMA_MAX_LOADED_MODELS` at its default: the chat model asked with a
window of 8,192, `ollama ps`, one question embedded with bge-m3,
`ollama ps`, the chat model asked again.

| Computer shown | Chat model, window 8,192 | Loaded after the embedding | Chat model loaded again? | Memory shown free at the end |
|---|---|---|---|---|
| 7.6 GiB, 3.0 GB in use | llama3.2:3b, 3.0 GB | both, 4.1 GB | no (0.00 s) | 0.85 GB |
| 7.6 GiB, 3.0 GB in use | qwen2.5-coder:7b, 5.2 GB | both, 6.4 GB | no (0.00 s) | none |
| 15.5 GiB, 4.0 GB in use | llama3.2:3b, 3.0 GB | both, 4.1 GB | no (0.00 s) | 7.4 GB |
| 15.5 GiB, 4.0 GB in use | qwen2.5-coder:7b, 5.2 GB | both, 6.4 GB | no (0.00 s) | 5.3 GB |
| 15.5 GiB, 4.0 GB in use | qwen3:8b, 6.4 GB | both, 7.5 GB | no (0.09 s) | 4.7 GB |

**The answer:** embedding with bge-m3 does not put the chat model out, on
either size. Ollama 0.34.0 kept both models loaded in every case, including
the one where they do not fit (the second row): it does not choose between
them by the memory that is left, so on a real computer of 8 GB a 7B model
with bge-m3 would be pushed into swap. That is the reason the small class
has llama3.2:3b, which with bge-m3 holds 4.1 GB and leaves 0.85 GB on a
computer of 8 GB with 3 GB in use. Nothing had to be fixed, so no fix was
built. bge-m3 by itself is 1.2 GB loaded and takes 7 to 20 seconds to load
from the disk the first time; the second embedding took 0.4 s.

The program's own Ollama is started with `OLLAMA_MAX_LOADED_MODELS=3`.
README and the troubleshooting guide used to say Ollama's default keeps one
model and that `OLLAMA_MAX_LOADED_MODELS=2` has to be set; on 0.34.0 the
default kept both models, so that advice is removed.

## Not measured, and not built

- No computer with a graphics card, none with less than 16 GB, no Windows
  and no macOS. The 8 GB and 16 GB figures above come from this computer
  made to report less memory to Ollama, which is not the same as a small
  computer: its processor and disk are this one's, and nothing was really
  short of memory.
- The computer was never idle: its load was about 2.5 before the model runs
  and 5 to 11 during the later ones (other work on it). Counts of tokens and
  of right answers do not depend on that; seconds do.
- Not on Ollama 0.40.17, the version setup installs.
- llama3.2:1b and qwen2.5:7b, the models of the two classes that were not
  measured, were not downloaded: the allowance for this item was four chat
  models and 16 GB.
- Quality was scored by rule on ten Bulgarian passages and six tool turns.
  That is enough to tell a model that answers from one that does not, and
  not enough to rank two good ones.
- The window still grows in steps of 4,096 as a conversation grows, and
  each step is a load and a full reading. Asking for the largest window
  from the start would avoid it and costs memory; not measured, not built.
- `ReloadProviders` (a key connected or removed) forgets which window each
  model has, so the next warming loads the model once more. The *Test*
  button on the Models page and the screen-reading tool also name no
  window. Left as found.
- The first loading of a start names the least window, because nothing has
  been asked yet; the first question then loads the model once more with
  the window it needs. Seen in every run above as one load in turn 1.
- The lists the running program prefers on a computer with a graphics card
  (`llm.CapableTalk`) name qwen3:4b as a small model for conversation. Here,
  on a processor with Ollama 0.34.0, it answered with its reasoning. Not
  changed: no computer with a card was measured.
- Downloaded for this: llama3.2:3b, qwen3:4b, qwen3:8b, qwen2.5-coder:7b
  and bge-m3, 15 GB in all, into a folder of their own that was deleted
  afterwards.
- Setup does not read the memory on Windows (`detectRAMGB` knows Linux and
  macOS), so a Windows computer is taken for the tiny class. Found, not
  changed here: it needs a Windows machine to check.
- Reading the steady part of the prompt once at start, so that even the
  first question of the day finds it read, is the next step this order
  makes possible. Not built.
