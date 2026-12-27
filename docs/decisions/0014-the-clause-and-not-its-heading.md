# ADR 0014: The clause and not its heading, and what small models make of it

**Status:** accepted · **Date:** 2026-12-27 · **Supersedes:** nothing.

## The request

While taking pictures for the Store we asked the assistant about a contract and
got wrong dates and names. Two models were to be measured on deadlines, sums
and parties in contracts, in Bulgarian and English: `llama3.2:3b`, what setup
recommends for a computer sold as 16 GB without a graphics card, and
`qwen3:8b`. A fault of our search or our instructions was to be repaired with
numbers before and after; a weakness of the model was only to be described.
The documents were not to be fitted to the model.

## The method

`TestMeasureContracts` in `clients/internal/brain/brain`, which runs only when
asked (`PN_CONTRACTS_OLLAMA`). Three invented documents in each language (an
accounting agreement, a contract for furniture, an insurance policy), written
before the first measurement and not changed after it, and 28 questions, 14 in
each language: ten about deadlines, ten about sums, eight about parties. Every
question goes the whole way of the program: search, instructions, tools, answer.

- **Given**: whether every value of the right answer stands in what the program
  put before the model. A matter of our search alone. A bare number ("60") can
  also stand there for another reason, so this is an upper figure.
- **Right**: whether the answer has the right values and none of the wrong ones
  named for the question. Scored by rule, not by reading, so this is an upper
  figure too: a tool call written as text that happens to hold the name counts
  as right. No answer in 20 minutes is a wrong one.

The computer is that of ADR 0012 (Intel Core i5-7500, no graphics card), with a
separate Ollama and its own models. Other work ran beside every measurement, so
the times say how long it can take and are no comparison between models.

## What was wrong with us

- A passage was found and then **one sentence** of it was shown, the one with the
  most words of the question. In a contract that is often the heading ("Term and
  notice"), and the sixty days are in the sentence under it. "1." was taken for
  a sentence, so the name of a party was cut off its own number. Now a heading
  speaks through what is under it, a clause keeps its number, and as many whole
  sentences round the nearest one are shown as fit in 1,200 characters for all
  the passages of an answer (300 when it is spoken). A sentence longer than that
  is shown in part: the words of it that hold the most words of the question,
  with as much before them as after. When the question's words open a very long
  clause and its sum ends it, the sum can still be left out.
- The instructions let a small model ask for a tool with the answer in front of
  it. They now say to answer at once from the documents shown.
- `llama3.2:3b`, asked about a monthly fee, wrote for an hour and fifty-five
  minutes until it was stopped: Ollama has no limit of its own and goes on past
  a full window. An answer now has the length of the window as its limit, and
  says so when it was cut there.
- "How long is the **guarantee** on the furniture?" did not find "is
  **guaranteed** for 36 months": the clause was left out of what was shown, and
  both models said, rightly for what they saw, that nothing is written about
  it. Inside a passage that was found already, a word and a longer one that
  begins with it (five letters or more) are now one.

## What was measured

What the model is given, of 28. The first and the last row were measured for both
models, the middle one for `llama3.2:3b`:

| | Bulgarian | English | All |
|---|---|---|---|
| before | 7 | 8 | 15 |
| after the repair | 14 | 13 | 27 |
| with "guaranteed" | 14 | 14 | 28 |

The 28th was repaired after it was seen in the results, so it says that the
fault is gone and nothing about questions that were not asked.

Right answers, of 28. The "after" runs are from before the 28th was repaired:

| Model | | Bulgarian | English | All |
|---|---|---|---|---|
| llama3.2:3b | before | 5 | 10 | 15 |
| | after | 7 | 13 | 20 |
| | after, again | 6 | 11 | 17 |
| qwen3:8b | before | 8 | 8 | 16 |
| | after | 14 | 13 | 27 |

Two runs of the same program with `llama3.2:3b` differ by three, so a
difference of three is not one this measurement can show: 15 and 17 are the
same, and that the repair helps this model is possible and not proved.
With `qwen3:8b` it is plain, 16 and 27: a model that reads what it is given
answers when the clause is there.

The second "after" run of `llama3.2:3b` was started as a run of `qwen3:8b`: the
program saw both models installed and gave the talking to the smaller one, and
Ollama's log has only `llama3.2:3b` and `bge-m3` in that hour. It is counted for
the model that answered, and the measurement now shows the program only the
model it measures. In that run two of the 17 right answers were tool calls
shown as text with the right name in them; without those two it is 15. Calls
like these two are no longer shown.

The logs of the `qwen3:8b` runs say "given 0": the measurement read only the
system's messages, and for that model the program puts the passages in the
message with the question. That is repaired, and what `qwen3:8b` is given was
measured again without asking it: 15 before and 28 after.
Asked again about the guarantee after its repair, `qwen3:8b` said 36 months in
both languages; `llama3.2:3b` asked to read a file instead of answering. The
other questions were not asked of the models again.
In the run after, `qwen3:8b` took a median of 170 seconds a question and 637 at
the most; in the run before, one question took 731.

## What is the model's own

`llama3.2:3b`, with the clause before it, asks for a tool it does not need
(`ask_first`, or `read_file` with a path that does not exist), mixes languages,
and now and then gives a wrong name or sum. Neither the documents nor the
questions were changed for that. It is in the known limits.

## What was not measured

What a person hears instead of reads, the other 27 questions on the last code
(the models were asked before a word and its longer form were one, and before
a long sentence was cut round its answer), contracts longer than a page, scans,
tables, a computer with a graphics card, `llama3.2:1b`, and questions other than these 28.
