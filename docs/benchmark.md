# Measured beside the others

([на български](benchmark.bg.md))

What a person choosing a local assistant can compare before installing
anything: how much there is to download, how much memory the program holds
when nobody uses it, how fast it starts. This page says how PN Scripts
Assistant is measured, gives its numbers, and puts them beside what Jan,
LM Studio, Msty Studio, AnythingLLM and Open WebUI publish about themselves.

Two rules keep it honest:

- **Our numbers are measured, by a script anybody can run.** One command,
  below, on the released packages.
- **Their numbers are only what they publish themselves**, each with the
  page it was read from and the day. Nothing of theirs was installed,
  measured or estimated by us. Where a product states no number, the table
  says "not published", and that row is not compared.

## The numbers

PN Scripts Assistant 2.0.1, the released `.deb` and Windows setup file,
measured on 23.12.2026 on a desktop with four processor threads, 31 GB of
memory and no graphics card, while other work was running on it. The others
as read on 23.12.2026.

| | PN Scripts Assistant 2.0.1 | Jan 0.8.8 | AnythingLLM Desktop 1.21.0 | Open WebUI Desktop 0.1.4 | LM Studio | Msty Studio |
|---|---|---|---|---|---|---|
| Download for Linux (x64) | **11.5 MB** (`.deb`) | 712.8 MB (AppImage), 1,062.7 MB (`.deb`) | 959.3 MB (AppImage) | 115.6 MB (`.deb`), the program itself is fetched at the first start | not published | not published |
| Download for Windows (x64) | **12.0 MB** | 571.7 MB | 304.0 MB | 132.3 MB | not published | not published |
| The same with the engine that runs the models, Linux | 1,557 MB (Ollama, downloaded by setup) | **712.8 MB** (engine inside) | 959.3 MB (engine inside) | no engine of its own | not published | not published |
| The same, Windows | 1,630 MB | 571.7 MB | **304.0 MB** | no engine of its own | not published | not published |
| Memory held by the server while nobody uses it | **74 MiB** | not published | not published | about 300 MiB (Open WebUI 0.12.3, slim image, their test of 16.10.2026) | not published | not published |
| Memory they say the computer needs | the two default models hold 4.1 GB on a computer that reports 8 to under 16 GB | 8 GB for 3B models, 16 GB for 7B (macOS) | 16 GB | not published (5 GB of disk) | 16 GB recommended | not published |

Also measured, with nothing published by anybody to set beside it:

| | PN Scripts Assistant 2.0.1 |
|---|---|
| On disk after installing, Linux, without the engine and the models | 38.1 MB |
| From starting the server to its first answer (median of three) | 0.7 s |
| One core used by the server while nobody uses it | 0.07 % |
| The first screen | 81 files, 2.6 MB, all from the computer itself |
| Sentences of the interface that have Bulgarian | 4,265 of 4,285 (18 of the rest are written the same in both languages) |

The window's own cost (one core and memory, in use and at rest) is measured
by `scripts/load-check.sh` on every release and has budgets the release
must stay under; see *What it needs* in the [README](../README.md).

## Where it loses

The program is small, the engine is not. PN Scripts Assistant does not
carry a model engine: setup downloads Ollama's own release archive, checked
against the checksum written in the program, and that archive is 1.5 GB on
Linux and 1.6 GB on Windows. Jan and AnythingLLM carry their engine inside
a smaller installer. Whoever already has Ollama downloads 12 MB; whoever
does not downloads more with us than with them. A model, 2 GB and up, is
downloaded on top by every one of these programs.

## How it is measured

```
make packages
make benchmark
```

or, on any released package:

```
bash scripts/benchmark.sh --deb pn-scripts-assistant_2.0.1_amd64.deb \
    --windows-setup pn-scripts-assistant-2.0.1-windows-setup.exe \
    --check docs/benchmark/published.json
```

The script unpacks the package into a temporary folder, without installing
it and without root, and starts the program from there with data of its
own on a loopback port. Nothing of the account it runs under is read or
written.

| | What | How |
|---|---|---|
| M1 | Download and disk | The size of the package files; the unpacked size of the `.deb`; the pinned Ollama archive's size as written in `clients/internal/preflight/pinned.go` |
| M2 | Server at rest | `serve` with no window, left alone for 20 s, then 30 s measured: memory as the sum of `Pss` of the program and its children, processor time from `/proc` |
| M3 | Start | From starting the process to the first `200` on `/health`, on new data each time; the median of the runs (5 unless `--runs` says otherwise) |
| M5 | First screen | Every file the first page names, fetched from the program and counted |
| M6 | Window | `scripts/load-check.sh` on a private display (needs `xvfb` and `xdotool`; `--no-window` leaves it out) |
| M8 | Bulgarian | Entries of the interface's word list with a Bulgarian sentence |

M4 (time to the first word of an answer) and M7 (answers right) depend on
the model and the computer far more than on the program, and are measured
with their own method in
[ADR 0012](decisions/0012-default-models-for-1.6.md); they are in the
README under *What it needs*.

The numbers move with what else the computer is doing: start time most,
memory by a few MiB, sizes not at all.

## The comparison is a check

`docs/benchmark/published.json` holds every published number with its
source. `--check` compares this build with the best number anybody
publishes for each row, and fails when a row is lost that the file does not
already name as a known loss, with the reason. So a release that grows past
a competitor, or a competitor that shrinks past us, is seen before the
release and not after. `scripts/benchmark-test.sh`, run by `make check`,
tries the comparison itself: won, lost, known, equal, and not published.

Before every release the published numbers are read again from the sources
in the file, and the day in it is changed.

## Sources

Read on 23.12.2026:

- Jan: release files of <https://github.com/janhq/jan/releases/tag/v0.8.8>;
  memory from the README of <https://github.com/janhq/jan>.
- AnythingLLM: release files of
  <https://github.com/Mintplex-Labs/anything-llm/releases/tag/v1.21.0>;
  <https://docs.anythingllm.com/installation-desktop/system-requirements>.
- Open WebUI: release files and README of
  <https://github.com/open-webui/desktop/releases/tag/v0.1.4>; the idle
  memory from <https://docs.openwebui.com/getting-started/quick-start/>.
- LM Studio: <https://lmstudio.ai/docs/app/system-requirements>;
  <https://lmstudio.ai/download> states no size.
- Msty Studio:
  <https://docs.msty.ai/studio/v3/getting-started/install-and-upgrade>
  states no size and no requirement, and names macOS and Windows.

The names are their owners'. This page compares published facts and
says nothing about what any of these programs is good at.
