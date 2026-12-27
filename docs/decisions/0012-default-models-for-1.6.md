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
  tokens. The most the model's own process held (`VmHWM`) was read too:
  2,865, 5,060, 6,170 and 4,054 MB for the four models in the order of the
  table, and 7,631 MB in the second run of llama3.2:3b, a number that
  includes the file pages of the model the system counted to the process
  that time; it is not used for anything here.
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
  and has no number that is in neither the passage nor the question. The
  rule knows few ways of saying "the passage does not say": a right refusal
  in other words, or in English, is counted wrong. Read by a person, the
  answers of the main table were right 30 times of 30 for qwen3:8b, 28 for
  qwen2.5-coder:7b, and 24 and 22 for the two runs of llama3.2:3b. The order
  of the models is the same either way; the table has the rule's numbers.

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
about 6. The two rows show the size of the error of everything here: two
tool turns of 18, one Bulgarian answer of 30, and nearly a factor of two in
how fast a prompt is read (205 and 113 tokens a second). A difference
between two models smaller than that is not a difference this measurement
can show.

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
  (`agent.recoverToolCall`). The twelve answers as they were recorded are
  kept in a test, `TestTheCallsAModelWroteAsTextAreReadBackIntoTheRightCall`:
  each is read into a call that passes the same rule the table's calls were
  judged by. So in the program all eighteen work.
- **llama3.2:3b** called a tool on a thank-you (once in the first run, in
  all three runs of the second). Of its Bulgarian misses, 6 of 8 in the
  first run and 5 of 9 in the second were on the two questions whose answer
  is not in the passage; the others were on passages 3 and 4.
- **gemma3:4b was not downloaded.** Its page in the Ollama library lists no
  tool support (read 14.12.2026), and an assistant that cannot call a tool
  is not a candidate.

Licences, read from the models themselves (`ollama show`): qwen3 Apache 2.0,
llama3.2 the Llama 3.2 Community License, bge-m3 MIT; qwen2.5-coder:7b
Apache 2.0 by its library page.

## Decisions

Note of 26.12.2026 (2.0.6): which model is chosen stays as decided here, but
nothing is downloaded by a start of the program any more. The terms are
accepted and the person presses the button on setup's first screen (or the
same button in the assistant); only such a download, cut short, goes on at the
next start. Read "fetched" below with that.

1. **One table.** `clients/internal/modeldefaults` holds one row for each
   class of computer: the model that answers, its download, and the model
   for memory. The settings' default, setup's recommendation and its list,
   what setup downloads for memory, what the first start fetches when
   nothing is installed, the order a new brain prefers its models in, and
   with it the Settings page's cards, all read that table.
   `TestEveryPlaceNamesTheTablesModel` holds them to it.

   | Class | Memory the system reports | A computer sold as | Answers | Remembers |
   |---|---|---|---|---|
   | tiny | under 8 GB | 8 GB or less | llama3.2:1b (not measured) | bge-m3 (not measured with it) |
   | small | 8 GB to under 16 GB | 12 or 16 GB | llama3.2:3b | bge-m3 |
   | capable | 16 GB or more, no graphics card | 24 GB or more | qwen2.5-coder:7b | bge-m3 |
   | generous | 16 GB or more with a graphics card | 24 GB or more | qwen2.5:7b (not measured) | bge-m3 |

   Memory is counted in whole gigabytes rounded down, as setup always did,
   and a computer reports less than it is sold with: "8 GB" reports about
   7.6 and is tiny, "16 GB" reports about 15.5 and is small. So the 7B model
   is the default only from 24 GB sold. **Proposed, not done:** count a
   computer by the size it was sold with (round to the nearest of 8, 16,
   32), which would give "8 GB" llama3.2:3b and "16 GB" the 7B model. Both
   were measured to hold in memory there (below); it was not done because it
   changes what every new install of those sizes downloads and how fast it
   answers, on computers nothing was really measured on.

2. **No class changes the model that answers.** The rule of this item: a
   newer model takes a class only where it is clearly better on that class
   of computer. None was.
   - *Small* keeps llama3.2:3b. The only newer model small enough,
     qwen3:4b, is unusable (above).
   - *Capable* keeps qwen2.5-coder:7b. qwen3:8b asks for its tools in the
     proper form every time and qwen2.5-coder:7b never does, but the
     program reads the other form, so both end in the right call. In
     Bulgarian the two are within the error (29 and 27 of 30 by the rule,
     30 and 28 read by a person). qwen3:8b holds 0.8 GB more (5.7 against
     4.8 GB with a window of 4,096; 1.2 GB more with 8,192) and is the
     larger download. In the one comparison made it read a short prompt at
     60 tokens a second against 92 and wrote at 5.0 against 5.7; that is
     inside the error shown above, so it is not shown to be slower, and
     nothing shows it to be faster. Better in form, not shown better in
     anything a person would notice: not clearly better. It is added to
     setup's list as a choice, and giving it the class later is one line of
     the table.
   - llama3.2:3b was not given the capable class either. It loads in
     seconds where the 7B model takes a minute and a half from this disk,
     and reads a short prompt faster, but it answered Bulgarian passages
     right 22 and 21 times of 30 against 27, and it asked for a tool it did
     not need in every turn of the whole-turn runs below, so each of its
     turns asked the model twice. Whole turns of the two were measured at
     different loads of the computer and do not say which is quicker. Until
     now the running program preferred llama3.2:3b to the 7B model on any
     computer without a card when both were installed, while setup
     installed the 7B one from 16 GB: a new install now follows the table
     in both places.
   - *Tiny* and *generous* were not measured.

3. **A computer nothing is known of is named the small class's model.**
   The model the settings name was fetched at a start that did not find it
   (until 2.0.5; see the note of 26.12.2026 above), so the name written
   blind (`config.Default`) has to run on every
   computer that can run a model: llama3.2:3b, 2.0 GB, where it was
   qwen2.5-coder:7b, 4.7 GB. Setup, which reads the memory, writes the
   class's own model into the settings. The last resort of a start (nothing
   usable installed, and the model the settings name could not be had) is
   the same model on every computer, as it was before 1.6.

4. **One model for memory and documents on a new install: bge-m3.**
   Documents were already embedded with it (measured on Bulgarian on
   06.12.2026, where nomic-embed-text put the right passage first for 8 of
   30 questions). Memory used nomic-embed-text. One model for both is one
   model loaded instead of two, and a download of 1.2 GB where it was
   0.3 GB. It is the same on every class, because the settings name one
   model for memory and a start fetches the one they name. With
   llama3.2:1b, the model of the tiny class, it was not measured.

5. **A memory is asked with the model that made it.** Memory vectors were
   keyed by their length only. A settings file naming another model, or a
   new default, made the next question be compared with vectors of another
   model: silently skipped when the lengths differed, silently compared
   when they did not. The store now writes down the model that made its
   memory (table `memory_embedder`, migration 47), and once there are
   vectors that model is asked, whatever the settings name.
   - *Nothing remembered yet:* the name protects vectors, so where there
     are none the settings are followed and the name is written again.
   - *Vectors and no name* (a brain from before 1.6 at its first start, or
     one made by a build of 1.6 from before the name was kept): the vectors
     say only how long they are. Where the settings name a model whose
     length is known (nomic-embed-text 768, bge-m3 1,024) and it is not
     theirs, the model of those two that writes that length is taken. A
     model the program knows nothing of is believed.
   - *Changing it* is `Brain.ReEmbed` (the route
     `POST /api/models/embedding`; no page offers it). It works every
     vector out first and replaces them and the name in one transaction,
     for every fact that has a vector (the retired ones too: a restored
     fact used to come back with its old vector), and is refused if
     something was learned meanwhile and left out, in which case the list
     is read again. Whatever asks for a vector in order to store it
     (learning, a correction, a repaired path) holds the memory still from
     the question to the stored vector, and the change waits for it, so no
     vector of the old model lands after the new ones. Learning and
     corrections ask the model of the moment: they used to keep the one of
     the day the program started.
   Nothing is re-embedded by itself: an older install keeps
   nomic-embed-text for its memory. A button that moves a memory to the new
   model is not built.

6. **An install from before 1.6 keeps its models, and downloads nothing by
   itself.** Where neither its settings file nor the environment names a
   model, a brain from before (`config.Born`) reads the names every earlier
   release read, `qwen2.5-coder:7b` and `nomic-embed-text`. The order it
   picks among its installed models in is the one it had: only a brain made
   under 1.6 is led by the table. Setup's check for "a model for memory"
   asks for the model this brain remembers with, by name
   (`preflight.RememberWith`): nomic-embed-text for a brain from before,
   bge-m3 for a new one; the `doctor` command says which brain it is the
   same way, and once the brain is open the pages that list the computer's
   parts ask for the model the store names. So an older install is not
   sent back to setup for bge-m3, and a new brain on a computer that
   already has nomic-embed-text is not told it is ready and then left to
   fetch 1.2 GB at its first start.
   `TestAnUpgradeKeepsItsModelsAndFetchesNothing`,
   `TestAnUpgradeKeepsTheOrderItsModelsWerePickedIn` and
   `TestTheMemoryModelAskedForIsTheOneThisBrainRemembersWith` hold it.
   The `doctor` learns the name through `config.MemoryModelNamed`, which
   only reads: `config.Load` writes this release's one-time marks into a
   settings file from before, and a command that looks at a computer must
   leave it as found (`TestTheMemoryModelIsReadWithoutChangingTheSettings`).
   With the brain's drive away nothing says which model its memory was
   made by, so the `doctor` says the data is not there and counts any
   installed model for memory (`preflight.RememberWithAny`,
   `TestWithTheBrainAwayTheDoctorCountsAnyMemoryModel`); only with none
   installed does it offer the table's.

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
   model the settings name; it now loads the model that does the work of a
   turn on this computer (`TestTheModelLoadedAheadOfATurnIsTheOneThatAnswers`).
   A turn answered by the quick model for conversation, or by a hosted
   service, is not helped by it. Of everything here this fix is the one
   that matters most on llama3.2:3b: 20,438 tokens read in turns 2 to 4
   before it, 15,806 with it alone (below).

9. **For qwen2.5-coder and qwen3, a note for one question is sent with
   that question.** What is recalled for a question and the present state are
   system messages put before the question. The templates of all three
   families measured move every system message to the top, so those notes
   landed between the persona and the conversation, and on the qwen
   templates, which write the tools above the conversation too, the whole
   conversation was read again every turn. For those two families (any
   size: one template each), `llm.Ollama` now sends a system message that
   stands straight before a question of the person's at the head of that
   question, between two lines that say the person did not write it.
   - *Only those two.* On qwen2.5-coder:7b the turn that was offered the
     same tools as the one before read 418 tokens this way and 2,565 the
     old way (below), and the four whole turns measured on each of
     qwen2.5-coder:7b and qwen3:8b came back as well formed answers. On
     llama3.2:3b the same form read a third less (9,467 tokens against
     14,670 in turns 2 to 4), but two of its eight whole turns in that form
     came back malformed (a call written as broken JSON; an answer that
     named an internal tool), against none of sixteen in the old form. Eight
     turns do not prove a fault and a third less reading is a real saving
     given up; a wrong answer costs a person more than a slower one, so
     llama3.2, and any model nothing was measured on (qwen2.5:7b, the
     default with a graphics card, among them), is sent its notes as
     before. Changing that is one line (`notesGoWithTheQuestion`) after a
     larger measurement.
   - *Quality.* The ten Bulgarian passages are handed over exactly this
     way. Answered right as a note and as a system message, by the rule:
     28 and 30 times of 30 by qwen3:8b, 25 and 28 by qwen2.5-coder:7b (and
     26 and 25 by llama3.2:3b). Both qwen models scored lower with the
     note, by two and three answers of thirty. That is the size of the
     difference between two runs of one model, so no loss is shown and none
     is ruled out. Every miss of the qwen models, in both forms, was on the
     two questions whose answer is not in the passage, and read by a person
     none of them invents an answer: they are refusals in other words than
     the rule accepts. With the note, qwen2.5-coder:7b gave two of its five
     in English ("It does not say.") and one as a sentence that says
     nothing; without it, both of its two were plain Bulgarian refusals.
   - *Nobody else can write the two lines.* They carry a mark made when
     the program starts, twelve letters and digits written nowhere else,
     and say that only a note with that mark is the program's. Anything in
     a message that reads like one of the lines, with any apostrophe or
     spacing, and the mark itself wherever else it appears, is taken out
     before the message is sent, so a document quoted inside a note cannot
     end it early. The pattern cannot know every wording somebody may
     invent for a closing line; the mark, which no document has seen, is
     what the model is told to go by
     (`TestACopyOfTheNotesLinesIsNotSentHoweverItIsSpelled`,
     `TestOnlyTheProgramsNoteCarriesItsMark`).
   - *A system message with no question behind it is sent as before:*
     guidance for small talk, which is put after the question, and the
     reminder to keep a promise, which follows the model's own answer.
     A closing line "what follows is the person's own message" would be
     false there. Those turns are read from the top, as they always were.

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

| Tree | Turn 2 | Turn 3, after a fact | Turn 4 | All calls of turns 2 to 4 | Model loaded again |
|---|---|---|---|---|---|
| dev (14e8191) | 4,892 → 4,892 | 5,035 → 5,035 | 5,834 → 5,834 | 20,438 | every turn |
| dev with the window fix only | 4,935 → 3,250 | 5,063 → 3,835 | 5,862 → 4,177 | 15,806 | once, when the window grew |
| this branch | 4,975 → 3,212 | 5,138 → 3,442 | 5,915 → 4,152 | 14,670 | once, when the window grew |
| notes sent with the question (measured, not what llama3.2 is sent) | 4,379 → 2,752 | 4,511 → 2,745 | 4,579 → 2,696 | 9,467 | no |

So on llama3.2:3b the gain is the window fix: 20,438 tokens to 15,806. The
new order of the prompt adds little on this model (14,670), because its
template writes the tools into the last message: about 2,600 tokens of
schemas are read with every question, and the question before it is read
once more because it no longer carries the list. In the second and the
third row the window grew from 8,192 to 12,288 tokens in turn 3, which is a
load and a full reading (3,680 of the 14,670); the last row's conversation
was shorter and never got there. In seconds, for the first call of turns 2,
3 and 4: 119, 122 and 160 on dev (load of the computer about 2.5) and 85,
91 and 123 on this branch (load 1.7 at the start, about 4 with the model
itself running). The prompt sizes differ between rows because the model's
own answers do.

qwen2.5-coder:7b, the same four questions, the one call of each turn:

| Tree | Turn 1 | Turn 2 | Turn 3, after a fact | Turn 4, the same tools as turn 3 |
|---|---|---|---|---|
| the new order, notes as system messages | 4,140 → 4,140 | 4,253 → 2,486 | 4,349 → 2,649 | 4,332 → 2,565 |
| this branch (notes with the question) | 4,221 → 4,221 | 4,344 → 2,346 | 4,421 → 2,557 | 4,415 → 418 |

Turns 2 and 3 were each offered a different list of tools than the turn
before (15, 18, 15 and 15 tools), and on the qwen templates a changed list
is read again together with the conversation behind it; that is the next
section. Turn 4 shows what the note placed with the question saves when
the list stays: 2,565 tokens read against 418. dev was not measured
with the qwen models.

Whole turns on this branch, in seconds from the question to the end of the
answer:

| Model | Load of the computer | Turn 1 | Turn 2 | Turn 3 | Turn 4 | Model asked, times a turn |
|---|---|---|---|---|---|---|
| llama3.2:3b | about 4 | 177 | 116 | 194 | 150 | 2 |
| qwen2.5-coder:7b | about 4 | 316 (79 of it loading from the disk) | 134 | 153 | 35 | 1 |
| qwen3:8b (at 548ce6d, notes with the question) | 5 to 11 | 501 (201 of it loading from the disk) | 175 | 201 | 65 | 1 |

The loads differ, so the rows are not to be set against each other: these
runs do not say which model is quicker through a whole turn. What they do
show: the first answer of a conversation takes three minutes or more on
this computer (five and eight with the two larger models, one to three
minutes of that loading them from a USB disk); llama3.2:3b asked for a tool it did not need in
every turn, so each of its turns is two rounds of the model; and a qwen
model whose tools did not change answers in half a minute to a minute. Dev's
first turn at a load of 2.5 took 142 seconds with llama3.2:3b.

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
between turn 3 and turn 4 above, about 2,200 tokens a turn, which this
computer reads in one to three minutes. Not built here because it changes what a small model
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

| Computer shown | Its class by the program's rule | Chat model, window 8,192 | Loaded after the embedding | Chat model loaded again? | Memory shown free at the end |
|---|---|---|---|---|---|
| 7.6 GiB, 3.0 GB in use | tiny (default llama3.2:1b) | llama3.2:3b, 3.0 GB | both, 4.1 GB | no (0.00 s) | 0.85 GB |
| 7.6 GiB, 3.0 GB in use | tiny | qwen2.5-coder:7b, 5.2 GB | both, 6.4 GB | no (0.00 s) | none |
| 15.5 GiB, 4.0 GB in use | small (default llama3.2:3b) | llama3.2:3b, 3.0 GB | both, 4.1 GB | no (0.00 s) | 7.4 GB |
| 15.5 GiB, 4.0 GB in use | small | qwen2.5-coder:7b, 5.2 GB | both, 6.4 GB | no (0.00 s) | 5.3 GB |
| 15.5 GiB, 4.0 GB in use | small | qwen3:8b, 6.4 GB | both, 7.5 GB | no (0.09 s) | 4.7 GB |

7.6 GiB is what a computer sold as 8 GB reports, and 15.5 GiB one sold as
16 GB. By the program's rule the first is the tiny class and is given
llama3.2:1b, which was not downloaded; the rows for it show the next model
up, which somebody may choose in setup's list.

**The answer:** embedding with bge-m3 does not put the chat model out, on
either size. Ollama 0.34.0 kept both models loaded in every case, including
the one where they do not fit (the second row): it does not choose between
them by the memory that is left, so on a real computer sold as 8 GB a 7B
model with bge-m3 would be pushed into swap. Setup's list marks that model
as not fitting there. The default of a computer sold as 16 GB, llama3.2:3b
with bge-m3, holds 4.1 GB and leaves 7.4 GB; the same pair on one sold as
8 GB leaves 0.85 GB with 3 GB in use by everything else, so it fits with
little to spare, and that class's own default is smaller. The sizes are with
a window of 8,192 tokens; a longer conversation asks for a larger window
and more memory, which was not measured. Nothing had to be fixed, so no fix
was built. bge-m3 by itself is 1.2 GB loaded and takes 7 to 20 seconds to
load from the disk the first time; the second embedding took 0.4 s.

The program's own Ollama is started with `OLLAMA_MAX_LOADED_MODELS=3`.
README and the troubleshooting guide used to say Ollama's default keeps one
model and that `OLLAMA_MAX_LOADED_MODELS=2` has to be set; on 0.34.0 the
default kept both models, so that advice is removed.

## Not measured, and not built

- No computer with a graphics card, none with less than 16 GB, no Windows
  and no macOS. The figures for computers sold as 8 GB and 16 GB come from
  this computer made to report less memory to Ollama, which is not the same
  as a small computer: its processor and disk are this one's, and nothing
  was really short of memory.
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
- A loading ahead of a turn that was started before the window grew and
  arrives after it names the smaller window, and undoes that step once: one
  more load. Seen as a possibility in the code, not in a run; not built.
- Small talk guidance and the reminder to keep a promise are still system
  messages after the question, so those turns are read from the top on
  every model. Not measured, not changed.
- A brain made by a build of 1.6 from before this record (not a release)
  whose memory was made by nomic-embed-text and whose settings name no
  model: the brain keeps nomic-embed-text (decision 5), but setup, which
  runs before the store is opened, asks once for bge-m3. Such a brain with
  no line for the model that answers also moves from qwen2.5-coder:7b to
  llama3.2:3b (setup normally writes that line). No release made such a
  brain.
- The command that repairs paths from a terminal runs in a process of its
  own and cannot hold the memory still against a change of its model made
  in the running program at the same moment.
- The note under each model in setup's list ("slower to load, and better
  in Bulgarian") is in English on the Bulgarian page too, as it was.
- Setup does not read the memory on Windows (`detectRAMGB` knows Linux and
  macOS), so a Windows computer is taken for the tiny class. Found, not
  changed here: it needs a Windows machine to check. (Since 2.0.2 both setup
  and the running program read it.)
- Reading the steady part of the prompt once at start, so that even the
  first question of the day finds it read, is the next step this order
  makes possible. Not built.
