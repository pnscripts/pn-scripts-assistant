# PN Scripts Assistant beside five other local assistants

На български: [comparison.bg.md](comparison.bg.md)

As of 14.12.2026. PN Scripts Assistant 1.6 beside Jan, LM Studio, Msty Studio,
AnythingLLM Desktop and Open WebUI.

How to read it. Every fact about another product was read on 14.12.2026 on
that product's own site, documentation or GitHub page, and the pages are
listed under each product. "Not published" means the pages read do not say
it. Nothing here is estimated, nothing was measured by running the other
products, and nothing is a forecast. Our own column comes from this
repository: the [README](../README.md), the [changelog](../CHANGELOG.md), the
[known limits](guide/known-limits.md) and the decision records.

## The five

**Jan 0.8.8**, released 28.10.2026. Apache 2.0 with an attribution request.
Free; paid tiers not published. Installers: `.exe` x64 545 MB and arm64
320 MB, universal `.dmg` 110 MB, `.deb` 1013 MB, AppImage 680 MB, also
Microsoft Store and Flathub. Stated minimum: macOS 13.6 or newer, 8 GB of
memory for 3B models and 16 GB for 7B; Windows 10 or newer; "most" Linux
distributions. Its engine (llama.cpp) is in the download. The first launch
downloads a default model by itself.
Sources: <https://github.com/janhq/jan>,
<https://github.com/janhq/jan/releases/latest>,
<https://raw.githubusercontent.com/janhq/jan/main/LICENSE>,
<https://docs.jan.ai/desktop>, <https://docs.jan.ai/desktop/quickstart>,
<https://docs.jan.ai/desktop/mcp>, <https://docs.jan.ai/desktop/cowork>,
<https://docs.jan.ai/desktop/file-upload>,
<https://docs.jan.ai/desktop/projects>, <https://docs.jan.ai/desktop/privacy>.

**LM Studio 0.4.31 build 1**, release date not published. Its agent is a
separate app, Bionic 1.2.6 of 09.12.2026, which uses LM Studio for local
models. Proprietary: a licence for personal and internal business use. Free
($0) with the Bionic agent, local models, offline transcription and LM Link
for up to 5 devices; Bionic+ $20 a month; Pro $100 a month; Teams and
Enterprise prices not published. Engines llama.cpp and MLX. Requirements:
Windows x64 with AVX2 or ARM, 16 GB of memory and 4 GB of video memory
recommended; Linux AppImage, Ubuntu 20.04 or newer, x64 and ARM64; macOS 14
or newer on Apple Silicon only. Download size not published.
Sources: <https://lmstudio.ai/download>, <https://lmstudio.ai/pricing>,
<https://lmstudio.ai/changelog>, <https://lmstudio.ai/bionic>,
<https://lmstudio.ai/link>, <https://lmstudio.ai/blog>,
<https://lmstudio.ai/app-terms>, <https://lmstudio.ai/app-privacy>,
<https://lmstudio.ai/docs/app>,
<https://lmstudio.ai/docs/app/system-requirements>,
<https://lmstudio.ai/docs/app/offline>,
<https://lmstudio.ai/docs/app/basics/rag>, <https://lmstudio.ai/docs/app/mcp>,
<https://lmstudio.ai/docs/app/user-interface/languages>,
<https://github.com/lmstudio-ai/localization>.

**Msty Studio 3.0.2**, 08.12.2026. Proprietary; the licence text was not
read. Free ($0); Aurum $149 per user per year; Aurum Lifetime $349; Teams
and Enterprise on request. The install page of 3.x names macOS (Apple
Silicon, Intel) and Windows (x64, ARM64) only; the changelog mentions a
packaged Linux app. Installer formats, sizes and requirements not published.
Engines Ollama, llama.cpp and MLX, installed on demand.
Sources: <https://msty.ai/pricing>, <https://msty.ai/changelog>,
<https://msty.ai/privacy>, <https://docs.msty.ai/studio>,
<https://docs.msty.ai/studio/v3/getting-started/install-and-upgrade>,
<https://docs.msty.ai/studio/v3/managing-models/local-models>,
<https://docs.msty.ai/studio/v3/agent-mode/sessions-and-permissions>,
<https://docs.msty.ai/studio/v3/knowledge-stacks/overview>,
<https://docs.msty.ai/studio/v3/settings/remote-connections>.

**AnythingLLM Desktop 1.21.0**, 11.12.2026. MIT. Free, with no sign-up;
Desktop Pro removes the daily limits of three features and the watermarks
on documents, price not published in the documentation. Installers: `.exe`
x64 290 MB and ARM64 317 MB; `.dmg` 479 and 523 MB; AppImage x64 915 MB and
ARM64 654 MB. The Linux install script refuses root; an optional AppArmor
rule sits in `/etc`. Stated minimum: 16 GB of memory, a processor with 8
cores, macOS 13.3 or newer. Built-in engine: Lemonade (llama.cpp); Ollama,
LM Studio and others can be connected.
Sources: <https://github.com/Mintplex-Labs/anything-llm/releases/latest>,
<https://anythingllm.com/desktop>, <https://docs.anythingllm.com/>,
<https://docs.anythingllm.com/installation-desktop/system-requirements>,
<https://docs.anythingllm.com/installation-desktop/linux>,
<https://docs.anythingllm.com/setup/llm-configuration/local/built-in>,
<https://docs.anythingllm.com/features/privacy-and-data-handling>,
<https://docs.anythingllm.com/features/memories>,
<https://docs.anythingllm.com/features/text-to-speech>,
<https://docs.anythingllm.com/features/transcription-models>,
<https://docs.anythingllm.com/scheduled-jobs/overview>,
<https://docs.anythingllm.com/pro/overview>,
<https://docs.anythingllm.com/mobile/overview>,
<https://docs.anythingllm.com/mcp-compatibility/desktop>,
<https://docs.anythingllm.com/agent/usage/file-system-agent>.

**Open WebUI 0.14.0**, 07.12.2026, and **Open WebUI Desktop 0.1.4**,
02.11.2026. The server has its own licence, based on BSD-3 with a branding
clause since 0.6.6, not approved by the OSI; Desktop is AGPL-3.0. Free; the
price of the enterprise licence is not published. The server is installed
with Docker (recommended) or Python 3.11 or 3.12. Desktop needs neither:
`.deb` 110 MB, AppImage 140 MB, snap, flatpak, `.exe` 126 MB, `.dmg` 129 to
136 MB, a disk of 5 GB or more, and the internet to install. The server has
no engine of its own: Ollama or an OpenAI-compatible service. The first
screen creates an administrator account.
Sources: <https://github.com/open-webui/open-webui/releases/latest>,
<https://github.com/open-webui/open-webui>,
<https://github.com/open-webui/desktop>,
<https://docs.openwebui.com/getting-started/quick-start/>,
<https://docs.openwebui.com/license/>, <https://docs.openwebui.com/features/>,
<https://docs.openwebui.com/features/knowledge/>,
<https://docs.openwebui.com/features/memory/>,
<https://docs.openwebui.com/features/tools/>,
<https://docs.openwebui.com/features/automations/>,
<https://docs.openwebui.com/features/voice/>.

## The table

The sources of each cell are the pages listed above for that product.

| | Jan | LM Studio | Msty | AnythingLLM | Open WebUI | PN Scripts Assistant 1.6 |
|---|---|---|---|---|---|---|
| Licence | Apache 2.0 | proprietary | proprietary | MIT | own licence with a branding clause; Desktop AGPL | MIT |
| Price | free | free; $20 and $100 a month | free; $149 a year, $349 lifetime | free; Pro price not published | free; enterprise price not published | free; Pro is a subscription by the month or by the year, the price is shown at the checkout and is not in this repository |
| Systems | Windows x64 and ARM, macOS, Linux | Windows x64 and ARM, macOS on Apple Silicon, Linux x64 and ARM | Windows, macOS; Linux only in the changelog | Windows x64 and ARM, macOS, Linux x64 and ARM, an Android app | Windows, macOS, Linux x64 and ARM | Ubuntu 24.04 or newer and Debian with the same libraries, Windows 10 and 11, all 64-bit Intel or AMD; no macOS, no ARM |
| Root or Docker | `.deb` needs root, AppImage does not | AppImage, none | not published | none (the installer refuses root) | Desktop none; the server Docker or Python | installing the `.deb` needs the administrator password once, nothing after it; none on Windows; no Docker |
| Engine | llama.cpp, in the download | llama.cpp and MLX, in the download | Ollama, llama.cpp, MLX, on demand | Lemonade (llama.cpp), in the download | Ollama or a service, not its own | Ollama, not in the download: setup installs it on Linux and on Windows, for the account only |
| Works with no internet | stated | stated, once the models are fetched | not published | not stated in those words | stated; Desktop needs the internet to install | a new install is private: the model answers on the computer, the web is not read, nothing of the person's is sent. The daily question whether a new version is out stays on until switched off |
| Bulgarian interface | no Bulgarian folder among its translations | Bulgarian listed, by the community | not published | a Bulgarian translation folder is there | a Bulgarian translation folder is there | the interface, the setup, the guides and the built-in skills, with what stays in English listed in the known limits |
| Documents with sources | project files are indexed; citations not published | docx, pdf, txt; citations not published | Knowledge Stacks; citations not published | answers from documents; citations not published | numbered marks with the page and the passage | sources by number with the file, the page and the matching sentence; scans read on the computer |
| Memory between conversations | not published | not published | not published for Studio | off by default; extracted automatically, with limits of 20 and 5 | on by default, the model saves by itself | learns; what it inferred waits for approval |
| Tools and MCP | MCP | MCP since 0.3.17 | MCP with sign-in, sets of tools | agent skills, MCP tools | tools, MCP over Streamable HTTP only | 62 tools offered by default, 152 built-in skills, MCP servers approved one by one, sign-in |
| Asks before it acts | every MCP call is approved by default | the app: not published; Bionic has approval prompts | Allow Once, Always or Deny in Agent Mode | not published (folder permissions only) | off by default, experimental | asks by default from 1.6; sending, installing and deleting every time |
| Tasks that repeat | not published | "scheduling" named in Bionic's changelog; no documentation read | not published for Studio | Scheduled Jobs, unattended | Automations, with webhooks | Automatic tasks; steps with consequences wait for approval |
| Coding agent | Cowork, a preview, in nightly builds only | Bionic | Agent Mode in a folder | not published | Open Terminal, code execution | its own agent in a copy of the folder, confined by the kernel on Linux, accept or undo |
| Voice | not published | transcription on the computer in Bionic; speaking not published | not published | speaking (the system's voice, Piper) and listening (the browser's by default) | listening, speaking, voice calls | listening and speaking on the computer, Linux only |
| Phone or from elsewhere | not published | LM Link (Tailscale), free for up to 5 devices; an iPhone through Locally | Remote Tools with a tunnel, by plan | an Android app, paired by QR code on the local network | not published on the pages read | paired by QR code on the home network, a page in the phone's browser; a certificate warning, no notifications, use across the internet not exercised |
| Telemetry by default | a choice at the first launch, PostHog EU | says it has none; requests for updates and search | none, by its privacy policy | anonymous, can be switched off; the default not published | not published | none; with a Pro key typed in, that key is checked about once a day |
| Download size | 110 MB to 1 GB | not published | not published | 290 to 915 MB | Desktop 102 to 141 MB | in the README, under *What it needs* |
| Minimum hardware | 8 GB of memory (the macOS line) | 16 GB recommended, AVX2 | not published | 16 GB, 8 cores | Desktop: a disk of 5 GB | in the README, under *What it needs*: the default model by the memory the system reports |

## Where it is ahead

Each of these rests on what both sides publish, as read on 14.12.2026.

- **Asking first.** Its own documents say that repeating tasks, the coding
  agent and the tools all stop for a yes by default. Of the other five, Jan
  and Msty publish approval for parts of this, Open WebUI ships its approval
  switched off, and AnythingLLM publishes none.
- **Sources.** The file, the page and the matching sentence. Open WebUI
  publishes the equal of it; the other four publish nothing about citations.
- **Memory you approve.** What it inferred waits for a yes. None of the five
  publishes a step of review.
- **Telemetry.** None, with a list of every address it reaches that a test
  holds. Level with LM Studio and Msty; Jan asks at the first launch, and
  AnythingLLM has anonymous telemetry that can be switched off.
- **Licence.** MIT, level with AnythingLLM.
- **Processor use at rest.** Published, and held by a budget in CI. None of
  the five publishes a figure.
- **Office work.** Mail, invoices, PDF forms, proofreading. None of the
  pages read claims these. This is what the product is for, not a measured
  row.

## Where it is level

Tools and MCP. Tasks that repeat (AnythingLLM and Open WebUI have them too).
The coding agent, on paper: its quality against the others needs a run of
all of them. Root or Docker.

## Where it loses

1. **Systems.** No macOS and no ARM. All five have macOS.
2. **The engine and the first run.** Jan, LM Studio and AnythingLLM carry
   their engine in the download, and Jan's first launch fetches a model by
   itself. Ours downloads Ollama during setup (about 1.6 GB on Windows) and
   then the model.
3. **Bulgarian is not ours alone.** LM Studio, AnythingLLM and Open WebUI
   have a Bulgarian translation. How complete each is on screen was not
   compared.
4. **Voice on Windows.** None. LM Studio, AnythingLLM and Open WebUI
   publish speech features.
5. **The phone.** The home network only, a page in the browser, a
   certificate warning, no notifications. AnythingLLM has an Android app and
   LM Studio reaches across the internet.
6. **Published numbers.** Until 1.6 there was no download size and no
   minimum hardware in our documents, while Jan, LM Studio and AnythingLLM
   publish theirs. The README has them now, under *What it needs*; they come
   from one computer.
7. **Languages of the interface.** 2. The others have from 17 (Jan) to
   about 60 (Open WebUI).
8. **The oldest Linux it runs on.** Ubuntu 24.04. LM Studio states 20.04.
9. **Our own README contradicted itself.** On 14.12.2026 one part said it
   acts without asking and another that it asks first, and its head said
   "Version 1.0". Corrected in 1.6, and a test now holds the README to the
   table of default models.
10. **An unsigned Windows installer.** SmartScreen stops the first run.
    Whether the others sign theirs is not published.

## Not compared

It takes a run of all six on one computer, and none was made: the size on
disk once installed, processor and memory at rest, the time from start to
ready, the first word and the words a second on one model, the steps from
the download to the first answer, how complete the Bulgarian of each is on
screen, the quality of citations and of the coding agents, and code signing
on Windows.
