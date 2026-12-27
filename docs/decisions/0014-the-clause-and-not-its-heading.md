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
  named for the question. Scored by rule. No answer in 20 minutes is a wrong one.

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
  the passages of an answer (300 when it is spoken).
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

What the model is given, of 28:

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
| qwen3:8b | after | 14 | 13 | 27 |

Two runs of the same program with `llama3.2:3b` differ by three, so a
difference of three is not one this measurement can show: 15 and 17 are the
same, and that the repair helps this model is likely and not proved.
`qwen3:8b` took a median of 170 seconds a question, 637 at the most.

## What is the model's own

`llama3.2:3b`, with the clause before it, asks for a tool it does not need
(`ask_first`, or `read_file` with a path that does not exist), mixes languages,
and now and then gives a wrong name or sum. Neither the documents nor the
questions were changed for that. It is in the known limits.

## What was not measured

Contracts longer than two pages, scans, tables, a computer with a graphics
card, `llama3.2:1b`, and questions other than these 28.
