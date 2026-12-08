# The second Bulgarian retrieval set (bg2)

Made on 06.12.2026 for PN Scripts Assistant 1.6 (milestone 3), to measure
search over many documents with questions a person would ask in their own
words.

## What is in it

- 12 documents, 7 496 to 10 650 characters each, 147 passages when cut by
  `passages.Split` (8 to 15 each):
  - contracts and agreements: `dogovor-uslugi.txt` (software development
    services), `nda.txt` (mutual non-disclosure), `obshti-usloviya.txt`
    (terms of an online shop);
  - invoices: `fakturi-trimesechie.txt` (a quarter of invoices and credit
    notes with the accountant's notes);
  - manuals: `peralnya-rakovodstvo.txt` (washing machine),
    `ruter-rakovodstvo.txt` (home router), `schetovodna-programa.txt`
    (accounting program);
  - policies and rules: `politika-lichni-danni.txt` (privacy policy of a
    fitness club), `vatreshni-pravila.txt` (internal rules of a small
    company), `sklad-bezopasnost.txt` (warehouse safety);
  - letters: `pisma-reklamaciya.txt` (ten letters about a delayed and
    damaged order);
  - notes: `belezhki-sreshti.txt` (eight meetings preparing a cafe).
- 106 questions in `queries-a.json`, `queries-b.json`, `queries-c.json`
  (one part per writer), each `{"q", "doc", "has", "reworded"}`: `has` is a
  short exact piece of the one passage that answers.
  - 41 asked with the document's own words (`"reworded": false`): they share
    at least one term with their passage.
  - 65 REWORDED (`"reworded": true`): they share no term at all with their
    passage once both are brought to `passages.Terms` (small words dropped,
    Bulgarian stems), as somebody asks who never read the document.

## How it was made

Every document and question was written for this set by three AI writer
agents (Claude), each given four kinds of document, under one brief: invent
every word, copy nothing from real documents or the web, no real people,
companies, numbers, addresses or emails (names like „Слънчеви системи“
ЕООД, гр. Примерово, ЕИК 000000001, addresses under `example.invalid`).
Samples of the texts and questions were read by the agent that made the measurement.
They are made-up documents, not real ones, and some are tidier than real
documents are; real questions mix the two kinds in proportions nobody has
measured, and the set leans to the reworded kind on purpose.

`TestBg2EveryQuestionIsWhatItSays` holds the set to the above: every `has`
is in exactly one passage of its document, a reworded question shares no
term with its passage and a worded one at least one, no question twice.
`TestBg2IsLargeEnough` holds the sizes.

## What it measured (bge-m3 through the machine's Ollama, 06.12.2026)

`PN_BG_CHECK_OLLAMA=… PN_BG_CHECK_MODEL=bge-m3 PN_BG_CHECK_CACHE=<file outside the repo> go test ./internal/brain/passages/ -run Bg2Meaning -v`.
All 147 passages searched together for each question. First / in the
first three / in the first five / mean reciprocal rank:

| ranking | all 106 | worded 41 | reworded 65 |
|---|---|---|---|
| words (BM25, stemmed) | 34 / 40 / 40 / 0.349 | 34 / 40 / 40 / 0.902 | 0 / 0 / 0 / 0.000 |
| meaning (bge-m3) | 64 / 84 / 88 / 0.715 | 28 / 37 / 38 / 0.798 | 36 / 47 / 50 / 0.662 |
| RRF 1:1 (k 60) | 36 / 46 / 53 / 0.420 | 33 / 38 / 40 / 0.876 | 3 / 8 / 13 / 0.132 |
| RRF words 1 : meaning 3 | 35 / 55 / 62 / 0.459 | 30 / 39 / 39 / 0.834 | 5 / 16 / 23 / 0.223 |
| relative scores, meaning 0.9 | 61 / 81 / 88 / 0.692 | 30 / 38 / 39 / 0.829 | 31 / 43 / 49 / 0.606 |
| **in turn, meaning first** | **64 / 85 / 88 / 0.706** | **28 / 41 / 41 / 0.825** | **36 / 44 / 47 / 0.630** |

Reading: fusing the two rankings by reciprocal rank does worse than meaning
alone, because a passage that shares a stray word with a reworded question
is in both rankings and so always outranks the right one that only meaning
found. Taking from each ranking in turn, meaning first, keeps meaning's
first places and brings every worded question's passage into the first
three; this is what the passage index uses (`docindex`). On the first set
(`testdata/bg`, 30 worded questions, 11 passages) the same order gives 22
first, 30 in three, MRR 0.867 (words alone 26 / 30 / 0.933, meaning alone
22 / 29 / 0.847, RRF 26 / 30 / 0.933).

Closeness of the best passage (cosine, bge-m3): when it is the answer, least
0.492, half 0.609; when it is not, half 0.557; for twelve questions no
document answers, most 0.507, half 0.416. Passages are offered unasked with a
question from 0.52 (`docindex.OfferFloor`).

Every way, its numbers for all, worded and reworded, and the spreads are
printed by the check; logs in `~/.cache/pn-assistant-1.6-docs/m3/` on the
machine that ran it.
