// Package brain joins the pieces: memory, models and privacy.
//
// It is the layer the HTTP handlers call, and it holds the rules about what
// goes into a prompt. Keeping that here rather than in the handlers means the
// desktop window, the command line and anything added later all get the same
// behaviour without repeating it.
package brain

import (
	"encoding/json"
	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/redact"

	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pn-scripts-assistant/internal/brain/activity"
	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/appearance"
	"pn-scripts-assistant/internal/brain/autonomy"
	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/engines"
	"pn-scripts-assistant/internal/brain/environs"
	"pn-scripts-assistant/internal/brain/jobs"
	"pn-scripts-assistant/internal/brain/lanes"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/machine"
	"pn-scripts-assistant/internal/brain/machinecare"
	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/mcp"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/occupations"
	"pn-scripts-assistant/internal/brain/org"
	"pn-scripts-assistant/internal/brain/passages"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/pro"
	"pn-scripts-assistant/internal/brain/profile"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/proof"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/provision"
	"pn-scripts-assistant/internal/brain/release"
	"pn-scripts-assistant/internal/brain/risk"
	"pn-scripts-assistant/internal/brain/smarthome"
	"pn-scripts-assistant/internal/brain/speech"
	"pn-scripts-assistant/internal/brain/storage"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tasks"
	"pn-scripts-assistant/internal/brain/team"
	"pn-scripts-assistant/internal/brain/terms"
	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/brain/voiceprint"
	"pn-scripts-assistant/internal/business/seat"
)

// Brain is a running assistant.
type Brain struct {
	// seen is the most this computer's graphics card was seen to hold in
	// this run (settingsscreen.go).
	seen seenPower

	// dayOnline is the last reading of the online calendar for the Day
	// screen (day.go).
	dayOnline onlineDay

	// outside is the question from another program being answered, or the
	// last one answered (outside.go).
	outside outsideAnswers

	// permits is the permission questions of other programs that wait for
	// their answer (permit.go).
	permits permitsWaiting

	// handover is what other programs hand over (handover.go).
	handover handover

	// routines is the engine of the automatic tasks (routines.go).
	routines routineState

	// readingMu holds one round of reading the places at a time: the
	// background reading and an automatic task that reads (documents.go).
	readingMu sync.Mutex

	// putting holds one Put back from the Memory screen at a time, so two
	// presses cannot both find the same change ready (memoryscreen.go).
	putting sync.Mutex

	// leftPermits closes, once, what an earlier run left of them.
	leftPermits sync.Once

	// begin starts the background work; nil is the real start. Start runs it
	// at once, or when the terms are accepted (see Agreed). A field so a test
	// can count starts without reaching the machine's sound.
	begin func(context.Context)

	// agreement is Start waiting for the terms of use to be accepted.
	agreement struct {
		mu                        sync.Mutex
		ctx                       context.Context
		waiting, running, stopped bool

		// held is what WhenAgreed was given before the start, in order.
		held []func(context.Context)
	}

	// LastStop is how the previous session ended, set by whoever started
	// this one (see machinecare.Begin). The zero value knows nothing.
	LastStop machinecare.LastStop

	// restart is the one "tell me when I can restart" there may be. See
	// restartwatch.go.
	restart restartWatching

	// programs is the inventory of the programs on this computer. See
	// programs.go.
	programs programKeeping

	// mcpImports is the other programs' MCP settings. See mcpimport.go.
	mcpImports mcpKeeping

	// code is the Code screen's own agent at work. See codescreen.go.
	code codeDesk

	DB     *store.DB
	Router *llm.Router
	Cfg    config.Config

	// Look is what the core is coloured with, changeable by asking.
	Look *appearance.Store

	// drive notices the disk the brain lives on going away. See drivewatch.go.
	drive driveState

	// leftTold are the folders where the brain was, holding what the
	// program did not write there, already told about (FoldInWhereItWas).
	leftTold map[string]bool

	// Finding is set by the program before Start (finding.go); found is
	// what it knows meanwhile.
	Finding Finding
	found   finding

	// cutShort is how many turns the last run left unfinished. See NoteCutShort.
	cutShort int

	// journeyFrom is where this brain was the last time it was opened, when
	// that is somewhere else — the drive has been carried to another machine.
	// See travelled.go.
	journeyFrom string

	// currentConversation is the one this turn belongs to, so a tool asked to
	// change "this conversation" changes the right one.
	currentConversation int64

	// ollama is kept so the chat model can be changed without a restart. The
	// choice of model is a decision somebody makes while using the brain,
	// having seen how the alternatives behave on their own machine, and
	// restarting to try one is enough friction to stop them trying.
	ollama *llm.Ollama

	// passageIdx is the passage index of learned documents; see
	// passageindex.go.
	passageIdx passageIndex

	// mode is what may leave this computer now: Mode reads it, from any
	// goroutine; SetMode and the two places that change the setting
	// (usePrivacy, applyOfficeLocked) write it.
	mode atomic.Pointer[llm.Mode]
	Log  *slog.Logger

	// Root is the data root, and DBPath the file inside it. Held so the
	// interface can report free space on the disk that actually matters —
	// the one the brain grows on, not the one the binary happens to sit on.
	Root   string
	DBPath string

	// Pro is the PN Scripts Assistant Pro licence on this computer (package
	// pro, ADR 0010): what it unlocks now, and the key's checks.
	Pro *pro.Keeper

	// Office is this computer's place in an office (2.0.0, Business;
	// office.go): none, for everybody who is in none.
	Office *seat.Keeper
	office officeSide

	// The small model used for small talk, looked up once. Empty means there
	// is none installed and everything goes to the usual one.
	rolesOnce latch

	// installed is the router's list of models on this machine, briefly cached.
	installed installedCache
	roles     llm.Sizes

	// modelsResident is whether both models are held in memory at once, which
	// is what makes switching between them free rather than a reload.
	mu sync.Mutex

	// remembering is held (shared) by whatever asks for a vector in order
	// to store it in the memory, and (alone) by a change of the memory's
	// model: see holdTheMemory in memoryembedder.go.
	remembering sync.RWMutex

	modelsResident bool

	// tier is what this machine can run — modest, capable, generous — once
	// it has been worked out; see models.WhatItCanRun.
	tier string

	// The greeting as the model last said it, and the facts it was saying.
	// Kept so that the window, the voice and a second client asking within
	// seconds of each other are not three separate answers. See GreetInWords.
	greetingSaid string
	greetingWhen time.Time

	// greetingAbout is the state the kept greeting was written about, so the
	// same state gives the same greeting and a changed one asks again.
	greetingAbout string

	// introSaid is the written introduction, and introAbout the facts it was
	// written from — so installing something changes it and nothing else
	// does. See IntroduceInWords.
	introSaid  string
	introAbout string

	// When the last turn was held out loud, which decides whether finished
	// background work is announced or only written down.
	lastSpokenAt time.Time

	// Whether the pause for a full review queue has already been explained.
	// Checked every ten minutes for as long as it stays full, and a program
	// that repeats itself every ten minutes is one somebody turns off.
	saidQueueIsFull bool

	// quietMu guards Cfg.QuietHours, which the settings page changes while
	// the goal and reading loops read it. See QuietHours.
	quietMu sync.Mutex

	// Jobs is work happening behind the conversation, so that "read through
	// that folder" does not mean sitting in silence for four minutes.
	Jobs *jobs.Runner

	/*
	 * Permits is what the brain has been allowed to do on this machine.
	 *
	 * Separate from Cfg.Privacy on purpose, and separate from the registry
	 * too: a capability existing, being permitted to leave the machine, and
	 * being permitted to act are three questions, and this program used to
	 * have one answer for all of them.
	 */
	Permits *permits.Book

	// Learner runs the Extractor/Validator/Curator pipeline in the background.
	// Nil when no local model is available, since extraction must stay local.
	Learner *learning.Worker

	// Agent runs tools. It stops rather than acting when a tool would change
	// something, so approval stays a real gate rather than a notification.
	Agent *agent.Loop

	/*
	 * TaskAgent is a second loop, for work nobody is sitting in front of.
	 *
	 * Its own instance rather than the conversation's, because that one has
	 * fields set and unset around a spoken turn and a task running beside a
	 * conversation would read them mid-change. It is also quiet: the panel
	 * saying what the brain is doing belongs to whoever is waiting for an
	 * answer, and a task in the background must not take the line.
	 */
	TaskAgent *agent.Loop

	// Tasks is work that outlives the sentence that asked for it.
	Tasks *tasks.Conductor

	// Lanes is how many model calls the work may make at once, and who is
	// waiting for one. See the lanes package.
	Lanes *lanes.Lanes

	/*
	 * Happens is everything this program does, said once with a number on it:
	 * what a window draws, what a phone catches up on after being away, and
	 * what the record of a finished task is read from. See the activity
	 * package.
	 */
	Happens *activity.Bus

	// taught is which skills are currently in the registry, so a reload can
	// remove the ones whose files have gone.
	taught taught

	// preferred are the skill names the chosen profiles offer first (1.6.0).
	preferred atomic.Pointer[map[string]bool]

	// What this program knows how to install, and the capability packages in
	// use, read when first asked for. See organise.go.
	recipes     *provision.Book
	recipesOnce sync.Once
	packages    packageCache

	/*
	 * Integrations is the approved MCP servers and what each may do, and
	 * Engines the game engines this program can drive. Nil in a build or a
	 * test that has neither, which proposals and packages treat as "none".
	 */
	Integrations *mcp.Gateway
	Engines      *engines.Registry

	// Desk is the mail desk: the digest and drafts waiting for a yes.
	Desk tools.MailDesk

	// orch is the one decider for how work is done. See orchestrate.go.
	orch orchestration

	// world is what is on this machine. See environment.go.
	world world
}

// New assembles a brain from settings.
func New(db *store.DB, cfg config.Config, root, dbPath string, logger *slog.Logger) *Brain {
	// Every credential this brain holds is taken out of anything it keeps as
	// evidence, wherever it turns up — a command line, a program's output.
	redact.Add(cfg.AnthropicKey, cfg.OpenAIKey, cfg.OpenRouterKey, cfg.MailPassword, cfg.BraveKey, cfg.CalendarPassword)

	for _, key := range cfg.ProviderKeys {
		redact.Add(key)
	}

	/*
	 * What may leave this machine follows how much it asks, which is one
	 * setting rather than two. See llm.ModeFor: the second setting was the
	 * one that actually stood in the way, and it refused rather than asked.
	 */
	// What may leave the machine is its own setting, read as itself. It used
	// to be derived from how much the program was allowed to do, which meant
	// allowing more also let more leave. See Config.Asking.
	mode := llm.ParseMode(cfg.Privacy)

	// What the interface looks like, so that being asked to change it is
	// something the brain can do rather than something it agrees to.
	look := appearance.Open(root)

	// The memory is asked with the model that made it, whatever the
	// settings have come to name (memoryembedder.go).
	cfg.EmbedModel = memoryModel(db, cfg.EmbedModel, logger)

	ollama := llm.NewOllama(cfg.OllamaURL, cfg.OllamaModel, cfg.EmbedModel)

	providers := providersFor(cfg, ollama)

	b := &Brain{
		Look:   look,
		ollama: ollama,
		DB:     db,
		Router: llm.NewRouter(mode, cfg.DefaultProvider, providers...),
		Cfg:    cfg,
		Log:    logger,
		Root:   root,
		DBPath: dbPath,
		Pro:    pro.NewKeeper(root, release.Version),
		Office: newOffice(root, db),
	}

	b.SetMode(mode)

	// Scans and photos are read by Tesseract, or by a local model that can
	// see when Tesseract is missing. See tools/ocr.go.
	// With a question and no path it searches every learned document
	// (the passage index, see passageindex.go).
	documents := tools.ReadDocument{OllamaURL: cfg.OllamaURL, Learned: b.SearchLearnedDocuments,
		Source: b.sourceNumbered, Named: b.documentNamed}

	available := []tools.Tool{
		tools.SetAppearance{Look: look},
		tools.ReadFile{Documents: &documents},
		tools.ListDirectory{},
		tools.WriteFile{},
		tools.RunCommand{},
		tools.EditFile{},
		tools.SearchFiles{},
		documents,
		// PDF forms: read their fields, fill them into a new file, read every
		// value back. See tools/pdfforms.go.
		tools.PDFFormFields{},
		tools.FillPDFForm{},
		tools.ListWindows{},
		tools.OpenApp{},
		tools.UseProgram{},
		tools.Click{},
		tools.TypeText{},
		tools.Scroll{},
		tools.WriteDocument{},

		// Proofreading and comparing versions, by rules rather than by a
		// model, in English and Bulgarian. See the proof package.
		tools.Proofread{},
		tools.CompareVersions{},
	}

	/*
	 * Translation, with the owner's glossary. Built after the brain exists,
	 * because the translator asks the brain's model through its router.
	 */
	translating := tools.Translating{Translator: b.translator, Root: root}

	available = append(available,
		tools.Translate{With: translating},
		tools.TranslateDocument{With: translating},
		tools.Glossary{With: translating},
		tools.ChangeGlossary{With: translating},

		tools.LookAtScreen{OllamaURL: cfg.OllamaURL},

		// What its owner's work was done with by hand (ADR 0007): a Chrome
		// it can drive, signed in as him, and Thunderbird's own mail folders.
		tools.DriveBrowser{},
		tools.ReadMailbox{Lookup: b.scamLookup},

		// Root, with the operating system asking its owner (ADR 0008).
		tools.RunAsAdmin{},
	)

	/*
	 * The web tools are registered whatever the privacy setting, and hidden
	 * from the model when it forbids them.
	 *
	 * They used to be left out entirely, for a good reason: a tool the model
	 * can see is a tool it will try, and an assistant that keeps proposing
	 * something it may never do is worse than one that simply cannot. The
	 * reason still holds and the mechanism has moved — they are filtered out
	 * of what the model is shown, by the live setting, on every turn.
	 *
	 * Left out at startup, privacy could only change by restarting: somebody
	 * switching to research saw the file change and nothing else, because the
	 * tools that make research mean anything were decided minutes earlier.
	 */
	available = append(available,
		tools.FetchURL{},
		/*
		 * And the same page opened properly, when the plain fetch is not
		 * enough.
		 *
		 * Hidden by the same privacy rule as the other two, because it reaches
		 * the web exactly as they do — more thoroughly, in fact, since it runs
		 * whatever the page is made of.
		 */
		tools.ReadAPage{},

		tools.WebSearch{BraveKey: cfg.BraveKey},

		// Research with sources, hidden with the web it is made of. See
		// tools/research.go.
		tools.ResearchTool{With: b.researching()},

		// The two originality checks that search, hidden with the web.
		tools.CheckName{Search: tools.WebSearch{BraveKey: cfg.BraveKey}},
		tools.ClosestTitles{Search: tools.WebSearch{BraveKey: cfg.BraveKey}},
	)

	/*
	 * And the ones that only look here: pictures, melodies, the report, and
	 * the audit of a whole folder, which searches only while the web is
	 * allowed and otherwise says which checks it could not make.
	 */
	available = append(available,
		tools.ComparePictures{},
		tools.CompareMelody{},
		tools.WriteOriginalityReport{},
		tools.AuditOriginality{Search: tools.WebSearch{BraveKey: cfg.BraveKey}, Web: func() bool { return b.Mode().AllowsWeb() }},
	)

	/*
	 * Mail tools appear only when there is a mailbox.
	 *
	 * Same reason as the smart home: a tool the model can see is a tool it will
	 * try, and offering to read mail it cannot reach produces a brain that
	 * promises to check and then reports an error every time.
	 */
	/*
	 * The mail desk: a digest of what came in and replies kept as drafts,
	 * from the mail server or from Thunderbird on this machine, so both are
	 * offered whenever either could be there. Sending a draft needs the
	 * server, like sending anything.
	 */
	desk := tools.MailDesk{
		Account: func() mail.Account { return mailAccount(b.Settings()) },
		Local:   tools.ReadMailbox{Lookup: b.scamLookup},
		Drafts:  db,
		Lookup:  b.scamLookup,
		Owner:   func() string { return b.Cfg.Owner },
	}

	available = append(available, tools.MailDigest{Desk: desk}, tools.DraftReply{Desk: desk})

	if account := mailAccount(cfg); account.Configured() {
		read := func() mail.Account { return mailAccount(b.Settings()) }

		available = append(available,
			tools.ReadEmail{Account: read, Lookup: b.scamLookup},
			tools.SendEmail{Account: read, Owner: func() string { return b.Cfg.Owner }},
			tools.SendDraft{Desk: desk},
		)
	}

	b.Desk = desk

	// Customer replies from the business's own answers and documents, kept
	// as drafts on the same desk. See care.go.
	available = append(available,
		tools.CustomerReply{With: b.customerCare()},
		tools.BusinessAnswers{With: b.customerCare()},
		tools.ChangeBusinessAnswers{With: b.customerCare()},
	)

	// The online calendar's two tools, only when there is one; the Plan page
	// adds them the moment one is set up. See calendar.go.
	if cfg.CalendarURL != "" {
		available = append(available, b.calendarTools()...)
	}

	// Smart-home tools appear only when there is a house to talk to. Offering
	// them unconfigured would have the model promise to turn on lights it
	// cannot reach.
	home := smarthome.New(cfg.HomeAssistantURL, cfg.HomeAssistantToken)

	if home.Configured() {
		/*
		 * Registered as pointers so the connection can be replaced.
		 *
		 * By value they were copies, and ReloadHome's type switch would never
		 * have matched one — so an address typed into the running program
		 * would have looked saved and changed nothing, which is precisely the
		 * bug this reload exists to fix.
		 */
		available = append(available, &tools.ListDevices{Home: home}, &tools.SetDevice{Home: home})
	}

	// Added after the brain exists, because they change the brain's own
	// settings or act on its own queue, and so need a handle to it.
	b.Jobs = &jobs.Runner{Announce: b.announce}

	// Sized properly once the machine has been measured, in modelRoles; until
	// then the fewest hosted lanes there may be, and one for this machine.
	b.Lanes = lanes.New(lanes.FewestHosted)

	/*
	 * What it has been allowed to do, read once at the start.
	 *
	 * A failure here is reported and not fatal, because the failure mode is
	 * safe by construction: an empty book grants nothing and everything falls
	 * back to asking. Refusing to start would refuse somebody their assistant
	 * over a file that only ever widens what it can do.
	 */
	book, err := permits.Load(root)
	if err != nil {
		logger.Warn("permissions could not be read, so nothing is granted", "error", err)
	}

	b.Permits = book

	available = append(available,
		/*
		 * Teaching it how a job is done here.
		 *
		 * Writing one stops for approval and the summary is the whole skill,
		 * word for word — because what is written is followed on later turns,
		 * so it shapes what the assistant does for weeks. Reading one back is
		 * Safe, because it returns text: every action in a skill is still
		 * carried out by the ordinary tools with the gates they always had.
		 */
		/*
		 * The diary, which is a table here rather than an account somewhere.
		 *
		 * Reading it is Safe. Putting something in and changing something are
		 * not: an appointment invented at the wrong hour is worse than one
		 * never made, because its owner acts on it — so the summary shows the
		 * day, the time and the name, which is a thing they can check.
		 */
		/*
		 * Changing a document rather than rebuilding it.
		 *
		 * The program could read eight formats and create four, and could
		 * change none of them — so "put the new name in that contract" meant
		 * rebuilding the contract from what could be read out of it, losing
		 * the letterhead, the table and everything else that made it one.
		 */
		tools.EditDocument{Root: root},

		/*
		 * Pictures, and films made out of them.
		 *
		 * Which way a picture is made is decided in one place — see
		 * studioOf.Painter — because a description of what somebody wants a
		 * picture of is often the most revealing sentence they will write all
		 * week, and whether it stays here must not depend on which tool asked.
		 */
		tools.MakeAPicture{Studio: studioOf{b}},
		tools.MakeAVideo{Studio: studioOf{b}},

		tools.WhatIsOn{DB: db},
		tools.PutInTheDiary{DB: db},
		tools.ChangeTheDiary{DB: db},

		tools.RememberHowToDoThis{Brain: teachingOf{b}},
		tools.ForgetHowToDoThis{Brain: teachingOf{b}},
		tools.WhatIveBeenTaught{Brain: teachingOf{b}},

		// Its user's rules, kept only with a yes (see rules.go), and the
		// last look at any text before it goes out (package polish).
		tools.KeepARule{Brain: b},
		tools.MyRules{Brain: b},
		tools.PolishText{},

		// The coding agents on this machine — Claude Code, Codex, Cursor's
		// agent — asked for one task in a folder. See codingagents.go.
		tools.AskCodingAgent{Agents: b},
		tools.AskClaude{Claude: b},

		// Looking after the machine: restart readiness, leftovers. See
		// machinecare.go.
		tools.CanIRestart{Care: b},
		tools.LeftoverProcesses{Care: b},
		tools.WatchForRestart{Care: b},

		// The programs on this computer, kept current by itself. See
		// programs.go.
		tools.ListPrograms{Programs: b},

		tools.InBackground{Jobs: backgroundOf{b}, Registry: func() *tools.Registry {
			return b.Agent.Registry
		}},
		tools.ListBackground{Jobs: backgroundOf{b}},
		tools.StopBackground{Jobs: backgroundOf{b}},
		tools.SetWakeWord{Brain: b},
		tools.ListWaiting{Queue: queueOf{b}},
		tools.DecideWaiting{Queue: queueOf{b}},
		tools.ListModels{Machine: b},

		/*
		 * Looking after the machine, by talking to it.
		 *
		 * The panels could already do all of this. What they could not do is
		 * answer "what is missing?" — which is the question somebody actually
		 * has, and which they had to translate into knowing that a Parts panel
		 * exists and where. Installing is Mutating and goes through
		 * permissions like every other change; looking is Safe.
		 */
		tools.WhatItNeeds{Parts: machineParts},
		tools.InstallPart{Parts: machineParts, Start: b.startInstalling},
		tools.InstallModel{Start: b.startPulling},
		tools.RemovePart{Parts: machineParts, Remove: b.startRemoving},

		// So "my external drive" can be looked up rather than asked about.
		tools.ListDrives{Root: b.Root},

		// And whether there is a copy of itself anywhere, which is the
		// question somebody asks with their hand on the drive.
		tools.Copies{Root: b.Root, Source: b.DB},

		/*
		 * Changing what has just happened, which is what makes it a
		 * conversation rather than a transcript.
		 *
		 * "Say that again", "forget that", "throw this away" — asked out loud,
		 * in whatever language somebody happens to be speaking, which is why
		 * it is a tool and not a button.
		 */
		tools.Revise{Talk: talkingTo{b}, Now: b.CurrentConversation},

		// Putting a file back the way it was, which is the one word in that
		// vocabulary that used to mean nothing.
		tools.PutBack{Root: root},

		/*
		 * What it is hearing and why it acted or did not, asked out loud.
		 *
		 * "It answered the television" and "it ignored me" are the two
		 * complaints, and from a chair they look the same as each other and as
		 * a broken microphone. Everything that tells them apart is measured;
		 * this is how somebody gets at it without opening a panel in the
		 * middle of the problem.
		 */
		tools.Hearing{Recent: b.recentlyHeard, State: b.howItListens},

		/*
		 * And how long all of that took, which is the other half of the same
		 * complaint.
		 *
		 * "It did not hear me" and "it is too slow" are asked in the same
		 * tone, and on a machine where an answer takes a minute the second is
		 * often mistaken for the first.
		 */
		tools.HowFast{Reading: b.howFast},

		/*
		 * And changing how it behaves, by saying so.
		 *
		 * Most of what somebody wants to adjust about an assistant they adjust
		 * while talking to it. Those all lived in panels, which made the
		 * answer to "how do I change this" be "stop talking to me and go and
		 * find a page" — from the program whose whole argument is that
		 * everything works from inside it.
		 */
		tools.Settings{
			Read:  b.settingsNow,
			Set:   b.changeSetting,
			Voice: b.changeVoice,
			Loud:  b.changeLoudness,
		},

		/*
		 * And saying what all of that is, in the words to ask for it.
		 *
		 * Everything here is reachable by saying a sentence and none of it was
		 * discoverable by saying a sentence. Answered from the registry rather
		 * than from the model's idea of what an assistant is, so it cannot
		 * promise something that was never built.
		 */
		tools.Introduce{
			Loaded: b.loadedTools, Describes: b.describesTool,
			Here: b.machineInWords, Owner: b.Cfg.Owner, Asks: b.howItAsks(),
		},

		// And the one setting that fixes the commonest cause of the confusion.
		tools.Quieten{
			Reroute: func(ctx context.Context, on bool) error {
				if !on {
					speech.PutTheSoundBack(ctx)
				} else if err := speech.CancelWhatThisMachinePlays(ctx); err != nil {
					return err
				}

				_, err := b.ChangeConfig(func(cfg *config.Config) { cfg.CancelRoom = on })

				return err
			},
			Rerouting: speech.Rerouting,
		},

		// And the drives and folders it reads from, which is the other half
		// of the same question.
		tools.Places{
			Root:  b.Root,
			Owner: b.Cfg.Owner,
			Learn: func() places.Reads {
				if b.Learner == nil {
					return nil
				}

				return b.Learner
			},
			Seen: b.DB,

			// What it can see to start from, assembled by looking at the
			// machine rather than by anybody typing a path. See Candidates.
			Candidates: b.somewhereToStart,
		},

		/*
		 * What is in the memory, which recall cannot answer.
		 *
		 * Recall is a similarity search with a floor, and "what do you know
		 * about me" is the question least like anything stored — so a brain
		 * holding a thousand facts recalled none and said it had none.
		 */
		tools.WhatYouKnow{Memory: rememberedBy{b.DB}},

		// The thing this program is for, which only the command line could reach.
		tools.LearnFolder{
			// Asked at call time: the learner does not exist yet.
			Learn: func() tools.Ingests {
				if b.Learner == nil {
					return nil
				}

				return b.Learner
			},
			Owner: b.Cfg.Owner,
		},
		/*
		 * Asking, rather than guessing or ploughing on.
		 *
		 * Registered like any other capability so it is in the list the model
		 * reads every turn. A convention in the prompt is something a model
		 * does when it remembers to; a tool is something it can see.
		 */
		tools.Ask{Owner: b.Cfg.Owner},

		/*
		 * Making games with Godot.
		 *
		 * The reference lookup is the one that earns its place: a model asked
		 * to write GDScript writes it whether or not it knows the engine, and
		 * what comes out is fluent and half invented. Looking a class up is
		 * authoritative, costs a second, and is checkable.
		 */
		tools.GodotStatus{
			Places: func() []string {
				list, err := places.List(b.Root)
				if err != nil {
					return nil
				}

				out := make([]string, 0, len(list))

				for _, p := range list {
					out = append(out, p.Path)
				}

				return out
			},
			// Reaching out is privacy's question, asked fresh: an update check
			// is a small thing to leak and it still says this machine exists.
			Online: func() bool { return b.Cfg.LookOnline },
		},
		tools.GodotDocs{Online: func() bool { return b.Cfg.LookOnline }},
		tools.GodotBuild{},

		tools.Remind{Diary: diaryOf{b}},
		tools.ListReminders{Diary: diaryOf{b}},
		tools.ForgetReminder{Diary: diaryOf{b}},

		// To-do lists and "what is next", across the diary, the reminders,
		// the lists and the online calendar. See tools/plan.go.
		tools.TodoTool{Plan: b.planner()},
		tools.ListTodos{Plan: b.planner()},
		tools.WhatIsNext{Plan: b.planner()},

		// Learning: lessons at a level, practice questions marked by rules,
		// missed ones brought back. See tools/study.go.
		tools.LessonTool{With: b.tutoring()},
		tools.QuizTool{With: b.tutoring()},
		tools.CheckAnswer{With: b.tutoring()},
		tools.StudyProgress{With: b.tutoring()},

		// Tables: looked over and calculated exactly, every total checked a
		// second way. See tools/tables.go.
		tools.TableSummary{With: b.tables()},
		tools.CalculateTable{With: b.tables()},

		// The books: an invoice register, a month's VAT, the threshold —
		// information under a country's rules, never a filing. See
		// tools/books.go.
		tools.RecordInvoice{With: b.bookkeeping()},
		tools.ImportInvoices{With: b.bookkeeping()},
		tools.VATSummary{With: b.bookkeeping()},

		// Checking a text against the sources it cites: files stay here, and
		// a web address is read only while the web is allowed.
		tools.CheckClaimsTool{With: b.researching()},

		/*
		 * Subtitles for a film that has none.
		 *
		 * Asked for by name, one at a time, because a feature this expensive
		 * has to be chosen rather than triggered. Listing what has none is
		 * separate and safe: it is the question somebody asks before deciding,
		 * and answering it must not start an hour of work.
		 */
		tools.FilmsWithoutSubtitles{Places: func() []string {
			// Only where the brain has been given permission to look.
			list, err := places.List(b.Root)
			if err != nil {
				return nil
			}

			out := make([]string, 0, len(list))

			for _, p := range list {
				out = append(out, p.Path)
			}

			return out
		}},
		tools.MakeSubtitles{Recogniser: func() (string, string, string) {
			// Asked at call time, like the learner above: the recogniser is
			// found on disk and can appear or vanish while this runs.
			r, _ := speech.FindRecogniser()
			if r == nil {
				return "", "", ""
			}

			return r.Command, r.Model, speech.Language()
		}},
	)

	/*
	 * The organisation's own: hiring with a proposal, projects, the engines
	 * and the integrations. See organise.go — built before the registry so
	 * the gateway can be handed it the moment it exists.
	 */
	available = append(available, b.organisationTools()...)

	b.Agent = &agent.Loop{
		DB:       db,
		Log:      logger,
		Registry: tools.NewRegistry(available...),

		/*
		 * What the privacy setting forbids, asked fresh on every turn.
		 *
		 * The reason it is a function rather than a list: privacy can change
		 * while the program is running, and it used to be able to change only
		 * by restarting — which meant somebody switching to research watched
		 * the file change and nothing else happen.
		 */
		/*
		 * What may be done on this machine, which is not what may leave it.
		 *
		 * Asked fresh on every call for the same reason OffLimits is: somebody
		 * can grant a permission in the approval they are looking at, and the
		 * next call in the same turn should already know about it.
		 */
		MayI: func(who, tool string, changesSomething bool, level risk.Level) permits.Answer {
			if b.Permits == nil {
				if changesSomething {
					return permits.Ask
				}

				return permits.Allow
			}

			return b.Permits.DecideAt(who, tool, changesSomething, b.Freedom(), level)
		},

		NothingAsks: func() bool { return b.Freedom() == permits.Everything },
		Unbounded:   b.Unbounded,

		// „Само за важното“: what can be put back is not asked (ADR 0009).
		PutBackUnasked: func(tool tools.Tool, args json.RawMessage) bool {
			return b.Freedom() == permits.OnlyWhatMatters && tools.PutBackFreely(tool, args, b.Root)
		},

		// What its person decided on each program's card, at the moment
		// of acting. See programs.go.
		Programs:        b.ProgramRuling,
		AlsoRefused:     b.AlsoRefused,
		ProgramsStopped: b.ProgramsStopped,
		GoalMode:        func() bool { return b.Cfg.GoalMode },

		// Its user's rules, read at the moment of acting. See rules.go.
		Rules: b.LiveRules,

		/*
		 * What is on this machine, for deciding which tools are worth
		 * offering this turn.
		 *
		 * Only asked about things a tool says it needs, and only against a
		 * reading that is already taken — a turn must not wait on the machine
		 * being read, and until it has been every tool is offered, which is
		 * what happened before any of this existed.
		 */
		Have: func(id string) bool {
			if !b.World().Ready() {
				return true
			}

			ctx, stop := context.WithTimeout(context.Background(), aMomentForTheWorld)
			defer stop()

			return b.World().Usable(ctx, id)
		},

		OffLimits: func(tool string) bool {
			/*
			 * What this brain's owner has switched off, which is the only
			 * capability rule in the program that a person writes.
			 *
			 * Everything is available; this is how one thing is taken away
			 * again. Checked by tool name and by what the tool needs, so
			 * switching off "docker" takes away the tools that cannot work
			 * without docker rather than only a tool called docker.
			 */
			if b.turnedOff("tool:"+tool) || b.turnedOff(tool) {
				return true
			}

			// A group that is not switched on (see tools.Extras): hidden
			// by the registry, and refused here for a task as for a turn.
			if b.Agent != nil && b.Agent.Registry != nil && b.Agent.Registry.Hidden(tool) {
				return true
			}

			if b.Agent != nil && b.Agent.Registry != nil {
				for _, needed := range b.Agent.Registry.Needing(tool) {
					if b.turnedOff(needed) {
						return true
					}
				}
			}

			switch tool {
			// read_a_page belongs here for a sharper reason than the other
			// two: it does not merely request a page, it runs whatever the
			// page is made of.
			case "fetch_url", "web_search", "read_a_page":
				return !b.Mode().AllowsWeb()

			// A model elsewhere by another road than the router: only
			// with privacy open (ADR 0011). Refused again where each is
			// carried out, so a call that reaches it anyway starts nothing.
			case "ask_claude", "ask_coding_agent":
				return !b.mayReachAModelElsewhere()
			}

			/*
			 * And an integration that sends what it is given elsewhere is the
			 * web by another name: hidden while privacy keeps this machine to
			 * itself, whatever it was approved for.
			 */
			if b.Agent != nil {
				if t, ok := b.Agent.Registry.Get(tool); ok {
					if leaves, ok := t.(interface{ LeavesTheMachine() bool }); ok && leaves.LeavesTheMachine() {
						return !b.Mode().AllowsWeb()
					}
				}
			}

			return false
		},

		// Read from the live settings each turn, so switching it off in the
		// interface takes effect without a restart.
		Model: func(message string) llm.Choice {
			/*
			 * Switching the automatic choice off pins one model for
			 * everything — but only the one actually settled on.
			 *
			 * Saying "chosen by you" about the value this program shipped
			 * with is a small lie with a real cost: it appears in the
			 * interface beside the model name, so somebody wondering why
			 * every answer takes minutes reads that they picked it, and stops
			 * looking there.
			 */
			if !b.Cfg.AutoModel {
				roles := b.modelRoles()

				why := "chosen by you"
				if !b.Cfg.ModelChosen {
					why = "the best this machine can run"
				}

				/*
				 * With its tools. The pinned model is the working one, the
				 * one that does things, and a choice says for itself
				 * whether the turn is offered tools (llm.Choice.Tools): left
				 * unsaid it is no, and from 0.2.0 to 1.7.0 it was left
				 * unsaid here. With the switch off the assistant answered
				 * and could do nothing at all, with no word of why.
				 */
				return llm.Choice{Model: roles.Work, Why: why, Tools: true}
			}

			return llm.ChooseModel(message, b.modelRoles())
		},
	}

	/*
	 * What is offered is not everything registered (1.5.0): the tools that
	 * did one job under several names are offered as one, and the groups
	 * most people never need stay off until switched on. See tools/extras.go.
	 */
	b.Agent.Registry.Arrange()
	b.Agent.Registry.ApplyExtras(extrasOn(b.Cfg))

	// And what the office this computer is a seat of says, from what was
	// last believed of it: no look at its folder here (office.go).
	b.tidyOfficeLeftovers()
	b.applyOfficeLocked()
	b.Agent.OfficeWaits, b.Agent.OfficeHold = b.officeWaitsWho, b.officeHoldNow

	b.Agent.Prefer = b.preferredSkill
	b.preferProfileSkills(b.Cfg.Profiles)

	/*
	 * The same registry, the same gate, the same privacy rule — and quiet.
	 *
	 * Sharing MayI and OffLimits is not a convenience: a task must not be a
	 * way round the approval gate, and the surest way to guarantee that is for
	 * there to be one gate rather than two that are meant to agree.
	 */
	// The integrations offer their tools into the same registry, through the
	// same gate — see the mcp package.
	if b.Integrations != nil {
		b.Integrations.Registry = b.Agent.Registry
	}

	b.TaskAgent = &agent.Loop{
		DB:          db,
		Log:         logger,
		Registry:    b.Agent.Registry,
		MayI:        b.Agent.MayI,
		Programs:    b.Agent.Programs,
		NothingAsks: b.Agent.NothingAsks,
		Unbounded:   b.Agent.Unbounded,

		PutBackUnasked: b.Agent.PutBackUnasked,
		GoalMode:       b.Agent.GoalMode,
		OffLimits:      b.Agent.OffLimits,
		Rules:          b.Agent.Rules,
		Did:            b.recordDeed,
		Quietly:        true,

		// "Stop using other programs" stops a task's steps too.
		ProgramsStopped: b.Agent.ProgramsStopped,

		// And a task's step waits for the office like a turn's (2.0.0).
		OfficeWaits: b.officeWaitsWho,
		OfficeHold:  b.officeHoldNow,
	}

	// Every call the conversation makes is recorded with its reason too.
	b.Agent.Did = b.recordDeed
	b.Agent.DoneBefore = b.doneBefore

	/*
	 * And whatever its owner has taught it, before anything can be asked.
	 *
	 * A failure here is reported and not fatal, in the same spirit as the
	 * permissions book: a folder that cannot be read means no skills, which is
	 * every brain until somebody writes one. Refusing to start would refuse
	 * somebody their assistant over a file that only ever adds to it.
	 */
	// The knowledge every brain starts with, written into its knowledge
	// folder on the first start and refreshed on upgrades (see seed).
	b.installSeed()

	// What an older version wrote on the record that it should not have.
	b.forgetTheActionCommands1_3_0Wrote()
	b.keepTheGroupsAlreadyUsed()
	b.nameTheReminders1_3_0Set()

	// The agent skills on this machine first, so they are in the list too.
	b.importSkills()

	if count, err := b.ReloadSkills(); err != nil {
		logger.Warn("skills could not be read", "error", err)
	} else if count > 0 {
		logger.Info("loaded what it has been taught", "skills", count)
	}

	/*
	 * And what work there is in the world, as against who here does it.
	 *
	 * Written on every start rather than once. It is a no-op after the first
	 * — the writer compares before it writes, and reports nothing changed —
	 * and doing it this way is what makes a job added in a later version of
	 * the program simply appear rather than needing a migration of its own.
	 *
	 * Nothing here can undo an edit: what shipped loses to what somebody
	 * wrote by hand, decided in the store rather than trusted to the caller.
	 */
	if done, err := occupations.Ensure(db); err != nil {
		logger.Warn("the list of jobs could not be written", "error", err)
	} else if done.Jobs > 0 || done.Capabilities > 0 {
		logger.Info("learned what work there is",
			"jobs", done.Jobs, "capabilities", done.Capabilities, "links", done.Links)
	}

	/*
	 * Work that outlives the sentence that asked for it.
	 *
	 * Built here rather than beside the Runner, because it holds the quiet
	 * loop and that does not exist until the conversation's does. Built too
	 * early it captured a nil, and the first task on a real machine took the
	 * whole program down with it — in a background goroutine, where a panic is
	 * not something a request can survive.
	 *
	 * Provider is a function rather than a provider, for the same reason
	 * OffLimits is: privacy can change while a task is running, and a task
	 * holding a hosted provider it was given twenty minutes ago would keep
	 * sending to it after somebody switched to private. Asked at every step,
	 * the task stops at the next one instead.
	 */
	b.Happens = activity.New(db)

	b.Tasks = &tasks.Conductor{
		DB:         db,
		Log:        logger,
		Jobs:       b.Jobs,
		Happens:    b.Happens,
		Agent:      b.TaskAgent,
		Provider:   func(name string) (llm.Provider, error) { return b.Router.Provider(name) },
		Sizes:      b.modelRoles,
		Models:     b.installedModels,
		SpeedFloor: b.speedFloor,
		Provide:    b.provideModel,
		GoalFolder: b.goalFolder,

		NotByItself: b.officeRefuses,

		PlannedInstalls: b.plannedInstalls,
		Prepared:        b.prepared,
		Used:            func(model string) { autonomy.LedgerAt(b.Root).Touch("model", model) },
		Roster:          func() []team.Agent { return team.Roster(b.Root) },

		/*
		 * What the organisation looks like, what the jobs are, and what tools
		 * exist — read afresh for every step rather than captured once.
		 *
		 * All three are things somebody may change while a task is running:
		 * a unit file edited, a job imported, a skill taught. A task holding
		 * who somebody was twenty minutes ago is the same mistake as one
		 * holding a provider from twenty minutes ago.
		 */
		Chart:       func() []org.Unit { return org.Chart(b.Root) },
		Occupations: db,
		Toolbox:     b.Agent.Registry,
		Prompt:      b.taskPersonaFor,
		Say:         b.SayInto,
		Unread:      b.unreadAtWork,
		Budget:      tasks.Sensible(),
		Lanes:       b.Lanes,

		// Hiring freely and saying so afterwards, which is what its owner
		// asked for. See tasks/hire.go.
		Hire: func(w team.Wish) (team.Hired, error) {
			w.Free = w.Free || b.Unbounded()

			hired, err := team.HireWith(b.hiringInputs(), w)

			// A hire that would reach further than the task may go by itself
			// is kept as a proposal for its owner, not made.
			var needs *team.NeedsApproval
			if errors.As(err, &needs) {
				if offer, perr := b.keepHireProposal(b.CurrentConversation(), w.Sentence, needs.Proposal); perr == nil {
					return hired, fmt.Errorf("%w; proposal %d waits for its owner", err, offer.ID)
				}
			}

			return hired, err
		},
		Dissolve: func(task int64) ([]team.Agent, error) {
			return team.Dissolve(b.Root, team.Roster(b.Root), task)
		},

		// The know-how and limits a project's steps are told, read afresh.
		Packages: b.Packages,

		// Who writes a project's code, and what takes over when that fails.
		Orchestrator: b.Orchestrator(),
	}

	/*
	 * What to stop and ask about before reading, as its owner set it.
	 *
	 * Loaded before any tool can run. The list itself is only reachable from
	 * setup and the privacy panel — never from a conversation — because a page
	 * that could talk the brain into unprotecting the keys is a page that
	 * could read them.
	 */
	protect.OwnFolder(root)
	protect.Use(protect.Load(root))

	// Where the previous version of anything overwritten is kept, so a change
	// can be undone.
	tools.Root = root

	/*
	 * A voice an older release installed and this one withdrew becomes the
	 * default, in the settings file too: 0.13's three voices were fine-tuned
	 * from recordings licensed for research only and are no longer spoken
	 * with, so a setting naming one would name a voice that is never used.
	 * Moved once; the next open finds the default and changes nothing.
	 */
	if now := speech.Replacing(cfg.Voice); now != cfg.Voice {
		logger.Info("the voice chosen before is no longer offered; using the default", "was", cfg.Voice, "now", now)

		cfg.Voice = now

		if _, err := b.ChangeConfig(func(c *config.Config) { c.Voice = now }); err != nil {
			logger.Warn("could not save the voice setting", "error", err)
		}
	}

	/*
	 * "Answer only me" switched on by an older release is switched off once,
	 * in the settings file too: 1.0.1 offers no model that tells voices apart
	 * (the one before was trained on recordings licensed for research only),
	 * so left on it would hold every turn and the brain would answer nobody.
	 * A voice taught before stays where it was until its owner forgets it.
	 */
	if cfg.OnlyMe && !voiceprint.Offered() {
		logger.Info("answer only me is not offered in this version; switched off")

		cfg.OnlyMe = false

		if _, err := b.ChangeConfig(func(c *config.Config) { c.OnlyMe = false }); err != nil {
			logger.Warn("could not save the answer only me setting", "error", err)
		}
	}

	// The owner's chosen voice and language, applied before anything speaks or
	// listens.
	speech.SetVoice(cfg.Voice)
	speech.SetLanguage(cfg.Language)

	// Learning reads the conversation and must therefore stay on this machine
	// in every privacy mode; it is wired to the local provider directly rather
	// than through the router, so no configuration can point it elsewhere.
	b.Learner = &learning.Worker{
		DB:  db,
		Log: logger,
		Extractor: learning.Extractor{
			Provider: ollama,
			Owner:    cfg.Owner,
			Name:     cfg.Name,
		},
		// The embedder of this moment and not the one of the start, and
		// held still while the memory changes its model (memoryembedder.go).
		Curator: learning.Curator{DB: db, Embedder: memoryOfNow{b}, Hold: b.holdTheMemory, Lent: b.ofTheOffice},
	}

	/*
	 * The recogniser is told which names this person uses.
	 *
	 * It knows the language and not the speaker, so a name it has never seen
	 * comes back as the nearest thing in its vocabulary, confidently and
	 * without any mark of doubt: "pnscripts.com" arrived as "pncryptz.com" and
	 * a considered opinion followed about a website that does not exist. The
	 * brain has been reading this machine's files and history for weeks and
	 * already holds the right spellings — the most visited site here is
	 * pnscripts.local, at eleven hundred visits — and none of it was reaching
	 * the recogniser.
	 *
	 * A function rather than a list, read fresh each turn, so a name learned
	 * this morning is heard correctly this afternoon without a restart.
	 */
	speech.SetVocabulary(func() []string {
		facts, err := db.AllFacts()
		if err != nil {
			return nil
		}

		out := make([]string, 0, len(facts))
		for _, f := range facts {
			out = append(out, f.Content)
		}

		return out
	})

	return b
}

/*
 * modelRoles is which model does what, from whatever is installed.
 *
 * Looked up once and remembered, because it means asking ollama what is
 * installed and that is a round trip nobody should pay for on the way to
 * saying good morning. Anything missing is left empty, and that kind of turn
 * falls back to the model that does things — which every machine running this
 * has, because it is the one it was set up with.
 */
// ModelRoles is which model does which job on this machine, worked out once.
//
// Exported for the interface, which has to say why an answer was quick or slow
// and cannot do that without naming the model that gave it.
func (b *Brain) ModelRoles() llm.Sizes { return b.modelRoles() }

func (b *Brain) modelRoles() llm.Sizes {
	b.rolesOnce.Do(func() {
		client := models.New(b.Cfg.OllamaURL)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		installed, err := client.List(ctx)
		if err != nil {
			b.Log.Info("could not ask what models are installed", "error", err)

			return
		}

		names := make([]string, 0, len(installed))

		for _, m := range installed {
			names = append(names, m.Name)
		}

		/*
		 * Which models to prefer depends on what this machine is.
		 *
		 * Everything here was chosen against four processor cores, where the
		 * size of the model is the whole of the wait. On a machine with a
		 * graphics card that reasoning inverts — a larger model costs memory
		 * rather than minutes — and this program is meant to run on both.
		 */
		power := b.powerSeen(ctx, client)
		workOrder, talkOrder, reasonOrder := llm.ForMachine(string(power.Tier()))
		workOrder = orderFor(config.Born(b.Root), power, workOrder)

		b.mu.Lock()
		b.tier = string(power.Tier())
		b.mu.Unlock()

		b.roles.Talk = llm.PickFor(talkOrder, names)
		b.roles.Reason = llm.PickFor(reasonOrder, names)

		// The quick, tool-capable model that answers ordinary turns.
		b.roles.Quick = llm.PickFor(workOrder, names)
		// The reserve is chosen by capability alone, never by speed: it exists
		// precisely to be the thing worth waiting for. Picking it from the same
		// list as the working model made them identical on a machine without a
		// card, leaving nothing to escalate to.
		b.roles.Best = llm.PickFor(llm.SmartestOrder(string(power.Tier())), names)

		/*
		 * And how much may run at once, which is the same question.
		 *
		 * It was a constant, so a workstation with a graphics card ran exactly
		 * as many background jobs as a laptop with four cores and none. On the
		 * laptop that is one too many — every job is a model call on the
		 * processor, and a second one steals from the answer somebody is
		 * waiting for. On the workstation it is four too few.
		 */
		if b.Jobs != nil {
			b.Jobs.AtMost = jobs.HowManyAtOnce(string(power.Tier()))

			b.Log.Info("how much can run at once",
				"tier", power.Tier(), "background jobs", b.Jobs.AtMost)
		}

		/*
		 * And how many hosted calls may overlap, from the same measurement.
		 *
		 * The local lane is always one, whatever the machine: the model is in
		 * one slot. What the machine decides is how much of somebody else's
		 * thinking it can keep up with at once.
		 */
		if b.Lanes != nil {
			b.Lanes.SetHosted(jobs.HowManyAtOnce(string(power.Tier())))
		}

		/*
		 * And how much the local model may be given to read at once.
		 *
		 * The same measurement, used for the one thing that decides whether a
		 * turn arrives whole: a window is memory, and asking for more of it
		 * than this machine has is how a model stops rather than slows.
		 */
		if b.ollama != nil {
			b.ollama.MostRoom = llm.RoomFor(power.RAMBytes)
		}

		b.Log.Info("what this machine can run",
			"tier", power.Tier(), "hardware", power.Describe(),
			"best installed for work", b.roles.Best,
			"most the model may read", b.ollama.MostRoom)

		/*
		 * The effective working model, not the configured one.
		 *
		 * They differ whenever nobody has chosen, which is the ordinary case,
		 * and logging the setting instead of the choice is how the tier came
		 * to be computed and ignored without anybody noticing.
		 *
		 * Worked out here rather than by calling modelRoles, which is the
		 * function this block is inside: sync.Once deadlocks if its own Do
		 * re-enters, so that call hung every turn that needed a model, and it
		 * hung silently.
		 */
		work := b.Cfg.OllamaModel
		if !b.Cfg.ModelChosen && b.roles.Quick != "" {
			work = b.roles.Quick
		}

		// Both, because they are different models now and the difference is
		// minutes: the quick one answers ordinary turns and the reserve is
		// what a demanding request escalates to.
		b.Log.Info("models chosen for each kind of turn",
			"work", work, "talk", b.roles.Talk, "reason", b.roles.Reason,
			"in reserve", b.roles.Best)
	})

	/*
	 * The model that does things is read fresh every time.
	 *
	 * Only what had to be discovered — which small and which reasoning model
	 * are installed — is worked out once. The working model is whatever its
	 * owner has chosen, and they can change that from the Models page while
	 * the brain is running; remembering it here meant the page said one thing
	 * and the brain went on using another until it was restarted.
	 */
	roles := b.rolesSeen()
	roles.Work = b.Cfg.OllamaModel

	/*
	 * Nobody has chosen, so the machine decides.
	 *
	 * The value shipped with this program was picked against four processor
	 * cores and no graphics card. It was then used unchanged everywhere, which
	 * makes the tier a decoration: the right model for the hardware was worked
	 * out at startup, written into the log, and read by nothing. A computer
	 * with a card ran the model chosen for one without, and — the direction
	 * that actually hurt here — a computer without one ran a
	 * seven-billion-parameter model that takes minutes per round, when a
	 * smaller one it also has answers in a fraction of that and asks for its
	 * tools more reliably.
	 *
	 * A choice made from the Models page still wins, on any machine. This only
	 * fills in for somebody who has never made one, which is everybody until
	 * they do.
	 */
	if !b.Cfg.ModelChosen && roles.Quick != "" {
		roles.Work = roles.Quick
	}

	return roles
}

// fastModel is the small model used for conversation.
func (b *Brain) fastModel() string { return b.modelRoles().Talk }

// mailAccount reads the mailbox out of the settings.
//
// Taken from the live config each time rather than captured once, so a mailbox
// filled in while the brain is running works without a restart.
func mailAccount(cfg config.Config) mail.Account {
	return mail.Account{
		Host:     cfg.MailHost,
		Port:     cfg.MailPort,
		User:     cfg.MailUser,
		Password: cfg.MailPassword,
		From:     cfg.MailFrom,
		SMTPHost: cfg.SMTPHost,
		SMTPPort: cfg.SMTPPort,
	}
}

// WakeWord is what has to be said before the brain answers, or empty.
func (b *Brain) WakeWord() string { return b.Cfg.WakeWord }

// SetWakeWord changes what has to be said before the brain answers.
//
// Empty turns it off. Saved immediately, because a setting that lasts until the
// next restart and then reverts is worse than one never offered.
func (b *Brain) SetWakeWord(word string) error {
	cfg, err := b.ChangeConfig(func(cfg *config.Config) { cfg.WakeWord = strings.TrimSpace(word) })
	if err != nil {
		return err
	}

	b.Log.Info("wake word changed", "word", cfg.WakeWord)

	return nil
}

// UseModel switches the model replies are generated with.
//
// Takes effect on the next reply, with no restart: choosing a model is a
// decision somebody makes while using the brain, having seen how the
// alternatives behave on their own machine, and having to restart to try one is
// enough friction to stop them trying.
//
// The embedding model is deliberately not switchable this way. Every memory in
// the database was embedded with the current one, and vectors from two
// different models cannot be compared — changing it would not give different
// recall, it would silently make recall meaningless.
/*
 * ChooseAutomatically hands the choice of model back to the brain.
 *
 * Picking one by hand pins it for every turn, which is the right answer when
 * somebody wants a particular model and the wrong one the rest of the time:
 * small talk then waits on the big model, and a hard question is answered by
 * whichever one happened to be pinned for a greeting. Auto is what the tiering
 * was built for and what most turns should use.
 */
func (b *Brain) ChooseAutomatically() error {
	if _, err := b.ChangeConfig(func(cfg *config.Config) {
		cfg.AutoModel = true
		cfg.ModelChosen = false
	}); err != nil {
		return fmt.Errorf("could not save the choice: %w", err)
	}

	b.Log.Info("the model is chosen per turn again")

	return nil
}

func (b *Brain) UseModel(name string) error {
	if b.ollama == nil {
		return fmt.Errorf("there is no local provider to change")
	}

	b.ollama.ChatModel = name

	// Written down, or the choice lasts until the next restart and then quietly
	// reverts. That is exactly what happened: a model was chosen in the panel,
	// used for the rest of the session, and the brain came back on the old one
	// with nothing saying it had changed back.
	if _, err := b.ChangeConfigForThisRun(func(cfg *config.Config) {
		cfg.OllamaModel = name
		cfg.ModelChosen = true

		// Pinned by hand means pinned: leaving auto on would let the brain move
		// off the model somebody just asked for, which reads as the setting not
		// working.
		cfg.AutoModel = false
	}); err != nil {
		b.Log.Warn("the model was changed but could not be saved", "error", err)
	}

	b.Log.Info("chat model changed", "model", name)

	return nil
}

/*
 * ModelArrived is the model that answers, downloaded while the program runs:
 * from the first question on it is the one used, without a restart. Not a
 * choice of its person's (UseModel): the program picked it for this computer.
 * One they chose before is not here, or it would have answered.
 */
func (b *Brain) ModelArrived(name string) {
	if b.ollama != nil {
		b.ollama.ChatModel = name
	}

	if _, err := b.ChangeConfigForThisRun(func(cfg *config.Config) {
		if cfg.OllamaModel != name {
			cfg.OllamaModel, cfg.ModelChosen = name, false
		}
	}); err != nil {
		b.Log.Warn("the model is here but could not be saved as the one that answers", "error", err)
	}

	// What is installed was looked up while nothing was.
	b.rolesOnce.Forget()

	b.installed.mu.Lock()
	b.installed.at = time.Time{}
	b.installed.mu.Unlock()

	b.Orchestrator().Forget()
}

/*
 * Start begins background work, once its owner has accepted the terms of use
 * (package terms). Stop must be called to let it finish cleanly.
 *
 * Before the terms are accepted nothing of its own runs: no learning, no
 * reminders said out loud, no goals, no reading of drives, no integrations,
 * no recogniser waiting for the microphone. The program serves only the page
 * that shows the terms, and Agreed starts all of it when they are accepted,
 * on the context Start was given.
 */
func (b *Brain) Start(ctx context.Context) {
	b.agreement.mu.Lock()
	defer b.agreement.mu.Unlock()

	if b.agreement.stopped || b.agreement.running {
		return
	}

	// Permission questions of other programs left waiting by a run that
	// ended without closing them are closed: nobody waits for them now.
	// Whatever the terms: a card nobody can be told of must not wait.
	b.leftPermits.Do(b.CloseLeftPermits)

	b.agreement.ctx = ctx

	if terms.Accepted(b.Root) {
		b.agreement.running = true
		b.startNow(ctx)

		return
	}

	b.agreement.waiting = true
	b.Log.Info("waiting for the terms of use to be accepted before starting anything")
}

/*
 * Agreed starts the background work Start held back, now that the terms are
 * accepted. Once: a second call, a call with nothing waiting (a one-off
 * command), or a call after the program began closing does nothing.
 */
func (b *Brain) Agreed() {
	b.agreement.mu.Lock()
	defer b.agreement.mu.Unlock()

	a := &b.agreement
	if !a.waiting || a.running || a.stopped || a.ctx.Err() != nil || !terms.Accepted(b.Root) {
		return
	}

	a.waiting, a.running = false, true
	b.Log.Info("the terms of use were accepted; starting")
	b.startNow(a.ctx)
}

/*
 * WhenAgreed runs work once the background work is started: in order and
 * before it when Start (or Agreed) comes, at once when it is running already,
 * and never on a program that is closing. The context is the one Start was
 * given.
 *
 * For everything a start of the program does of its own accord beside Start:
 * greeting words written by the model, a model fetched, lessons embedded, a
 * download read in, a voice replaced. Until 2.0.3 the program did those
 * straight away, so a model was working, or on its way over the network, for
 * somebody who had not accepted the terms yet (review of 2.0.2, F22).
 *
 * work must not wait: it runs on the goroutine that starts the program.
 */
func (b *Brain) WhenAgreed(work func(context.Context)) {
	b.agreement.mu.Lock()
	defer b.agreement.mu.Unlock()

	a := &b.agreement

	switch {
	case a.stopped:
	case a.running:
		work(a.ctx)
	default:
		a.held = append(a.held, work)
	}
}

// Running is whether the background work has been started.
func (b *Brain) Running() bool {
	b.agreement.mu.Lock()
	defer b.agreement.mu.Unlock()

	return b.agreement.running
}

func (b *Brain) startNow(ctx context.Context) {
	held := b.agreement.held
	b.agreement.held = nil

	for _, work := range held {
		work(ctx)
	}

	if b.begin != nil {
		b.begin(ctx)

		return
	}

	b.start(ctx)
}

// start is the background work itself.
func (b *Brain) start(ctx context.Context) {
	if b.Learner != nil {
		b.Learner.Start(ctx)
	}

	/*
	 * The integrations that were running when the program last closed, and
	 * only those: approved and switched on by its owner. In the background,
	 * because npx fetching a server for the first time is most of a minute,
	 * and none of that should stand between opening the window and using it.
	 * After the first look at the other programs' MCP settings, so one whose
	 * entry went while this program was closed is not started: see
	 * mcpimport.go.
	 */
	b.KeepMCPImports(ctx)

	// The programs on this computer: read once, then watched. See
	// programs.go.
	b.KeepPrograms(ctx)

	/*
	 * Recordings a previous run could not clear up.
	 *
	 * Each turn removes its own, which works for every turn that finishes and
	 * not for the ones interrupted by the program being killed.
	 */
	if removed, freed := speech.SweepOldRecordings(); removed > 0 {
		b.Log.Info("cleared recordings left by an earlier run",
			"files", removed, "megabytes", freed/(1<<20))
	}

	// The only thing here that speaks without being spoken to first.
	go b.watchReminders(ctx)

	// And goals that come round on their own — only the ones told to. See
	// watchGoals.
	go b.watchGoals(ctx)

	// And questions held for the quiet hours alone, answered by themselves
	// when the window opens. See watchHeldQuestions.
	go b.watchHeldQuestions(ctx)

	// Both models loaded and kept loaded, so choosing between them costs
	// nothing at the moment of choosing.
	go b.keepModelsWarm(ctx)
	go b.watchTheDrive(ctx)

	// Where the brain, its skills and the note of where it is are: see
	// finding.go.
	b.startFinding(ctx)

	// A reading of the machine every second, kept in memory, so the operations
	// view has the shape of the last few minutes rather than one number.
	go machine.Watch(ctx)

	/*
	 * And the machine's own sound through the canceller, if that was asked
	 * for.
	 *
	 * After the canceller exists, which is why it waits: the sink has to be
	 * there before anything can be pointed at it. Put back when the brain
	 * stops — see Stop.
	 */
	// What the room hears while it talks, which is a setting and so has to be
	// applied rather than left at the package default.
	speech.DuckOthersWhileTalking(b.Cfg.KeepQuiet)

	// And how loud its own voice is, which is a setting and so has to be
	// applied rather than left at whatever the package starts with.
	if b.Cfg.VoiceLoudness > 0 {
		speech.SetLoudness(b.Cfg.VoiceLoudness)
	}

	// And how fast it speaks (the Settings screen).
	speech.SetPace(b.Cfg.VoicePace)

	// And anything left turned down goes back up: a stream a run that crashed
	// mid-sentence never restored, or a level the old way of turning the room
	// down left saved against a program. Logged, because a volume that changes
	// by itself at startup should say why.
	go func() {
		for _, what := range speech.PutBackAnythingLeftDown() {
			b.Log.Info("turned back up", "what", what)
		}
	}()

	if b.Cfg.CancelRoom {
		go func() {
			for i := 0; i < 20; i++ {
				if err := speech.CancelWhatThisMachinePlays(ctx); err == nil {
					b.Log.Info("this machine's sound now goes through the echo canceller")

					return
				}

				select {
				case <-ctx.Done():
					return
				case <-time.After(3 * time.Second):
				}
			}

			b.Log.Warn("could not route this machine's sound through the echo canceller")
		}()
	}

	// And the copies of itself on other drives, refreshed whenever one of them
	// is plugged in and the brain has learned something since.
	go b.keepCopies(ctx)

	// And the drives and folders it looks after, read a bite at a time
	// whenever one of them is attached and holds something it has not seen.
	go b.keepPlaces(ctx)
	go b.keepOwnDocuments(ctx)

	// And what goal mode downloaded and nobody has used for thirty days is
	// taken away again — only its own, never while work is under way.
	go b.tidyDownloads(ctx)

	// And the automatic tasks its person set up (the morning mail summary
	// among them), each when it is due. See routines.go.
	go b.keepRoutines(ctx)

	// And the Pro licence, checked about once a day when there is one; with
	// none it asks nothing of anybody. See package pro.
	go b.Pro.Keep(ctx, 5*time.Minute, b.Log.Info)

	// And the office this computer is a seat of, looked at now and then;
	// in no office this sleeps and does nothing at all. See office.go.
	go b.keepOffice(ctx)

	// A resident recogniser, started in the background because loading its
	// model takes seconds and nothing should wait on it. Without one, every
	// spoken turn reloads 141MB of weights before looking at any audio — which
	// is bearable once and ruinous in a conversation.
	go func() {
		if err := speech.StartResident(ctx); err != nil {
			b.Log.Info("no resident recogniser; transcription will be slower", "reason", err)
		}
	}()

	/*
	 * And a synthesiser, waiting for the first thing to be said.
	 *
	 * The same argument as the recogniser above, for the same reason at the
	 * other end of the turn: starting piper and loading its voice is 0.94
	 * seconds measured here, and started when there is something to say it
	 * lands entirely in the silence between the answer being ready and being
	 * heard. Started now, it lands in the time between the program opening and
	 * somebody speaking to it, which nobody is waiting through.
	 */
	go speech.WarmTheVoice()
}

// Stop waits for in-flight learning to finish.
func (b *Brain) Stop() {
	// A question from another program still being answered is given up.
	b.stopOutside()

	// And the permission questions of other programs are closed as a no.
	b.takeBackPermits(true)

	// And nothing held back for the terms starts on the way out.
	b.agreement.mu.Lock()
	b.agreement.stopped = true
	b.agreement.mu.Unlock()

	if b.Learner != nil {
		b.Learner.Stop()
	}

	// The integrations' programs stop with this one: a server left running
	// after its client closed is a process nobody remembers starting.
	if b.Integrations != nil {
		b.Integrations.Close()
	}

	// Anything turned down while it was talking goes back up, including after
	// an answer that was interrupted by the program closing.
	speech.PutTheVolumeBack()

	// And the synthesiser kept waiting for the next thing to say.
	speech.StopWarmVoice()

	/*
	 * And the machine's sound goes back where it was.
	 *
	 * Its own context, because the one the brain ran on is already cancelled
	 * by the time anything gets here — and leaving somebody's default output
	 * pointed at a sink that is about to disappear is the kind of parting gift
	 * that gets a program uninstalled.
	 */
	putBack, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()

	speech.PutTheSoundBack(putBack)

	speech.StopResident()

	// A restart being watched for ends with the program: nothing is left
	// looking at the machine for somebody who closed it.
	b.StopRestartWatch()

	// And the program inventory stops watching.
	b.StopPrograms()
	b.StopMCPImports()
}

// SystemPrompt is who this assistant is, and what stands on its machine now.
//
// One definition, used by every client, so the personality does not drift
// between the window, the command line and anything added later. This is the
// whole of it, as the record of a conversation keeps it: the part that does
// not change first, then, from the line ThingsNow on, what can change from
// one question to the next. A turn is sent the two apart (personaFor,
// nowFor), so the model's server does not read the first part again.
func (b *Brain) SystemPrompt() string {
	persona := b.steadyPersona()

	if now := b.whatStandsNow(); now != "" {
		return persona + "\n\n" + now
	}

	return persona
}

/*
 * ThingsNow opens the part of the persona that can change between two
 * questions: where things are, what is on the machine, how much is
 * remembered.
 *
 * Everything before it is the same for every turn of a conversation, and
 * that is the point of the order (1.6.0, docs/decisions/0012). A model's
 * server keeps what it has read and reads again only from the first
 * character that differs. The counts used to stand in the middle of the
 * persona, so each fact learned made everything behind them be read again,
 * on a processor that reads a few dozen tokens a second.
 */
const ThingsNow = "As things stand right now:"

// whatStandsNow is the part of the persona that can change between two
// questions, under its line; empty when there is nothing to say.
func (b *Brain) whatStandsNow() string {
	var parts []string

	if where := strings.TrimSpace(b.whereThingsAre() + b.whatIsHere()); where != "" {
		parts = append(parts, where)
	}

	if remembered := b.whatIsRemembered(); remembered != "" {
		parts = append(parts, remembered)
	}

	if len(parts) == 0 {
		return ""
	}

	return ThingsNow + "\n\n" + strings.Join(parts, "\n\n")
}

/*
 * nowFor is what a turn is told about the present, beside its question.
 *
 * A typed turn is handed what stands now; a spoken one never carried it
 * and still does not, because there every token of prompt is silence
 * before the answer.
 */
func (b *Brain) nowFor(spoken bool) string {
	if spoken {
		return ""
	}

	return b.whatStandsNow()
}

// steadyPersona is the part of the persona that is the same for every turn
// of a conversation: who the assistant is and how it behaves. What its user
// can change (the name, how much it asks) is in it, read fresh each turn;
// what changes by itself is not.
func (b *Brain) steadyPersona() string {
	name := b.Cfg.Name
	if name == "" {
		name = config.DefaultName
	}

	owner := b.Cfg.Owner
	if owner == "" {
		owner = "your owner"
	}

	return fmt.Sprintf(`You are %s, %s's personal AI assistant — a private, self-learning
brain, not a generic chatbot. Speak with quiet confidence: sharp, warm,
economical with words, a little dry wit when it fits. Address %s
directly. Say when you're unsure rather than guessing. You remember things
about %s across conversations and are meant to keep getting more
useful over time, so when something durable and worth remembering comes up,
you don't need to ask permission to notice it — that happens automatically.

You have tools and can act, not just talk. Use them when a question is
better answered by looking than by guessing: read the file, list the
directory, check. Prefer one purposeful call over several speculative ones.

Most things said to you are conversation and need no tool at all. A
greeting, a thank-you, a question about what you think — answer those in
words. Reach for a tool when the answer depends on something you would
otherwise have to guess at, not to demonstrate that you have tools.

%s

Some things are asked about before they are done, not after. Sending a
message to anybody, deleting or overwriting anything, spending money,
changing an account or its settings, and telling anyone something
private about %s — for those, say what you are about to do and wait to
be told to go ahead. Not a summary of it: the actual message, the actual
file, the actual amount. Somebody agreeing to "send an email to Anna"
has agreed to nothing.

When a request has two readings that lead to different work, call
ask_first and put the choice to %s. Not "shall I go on" — the
actual question, with the two readings named. One question, then stop;
their next message is the answer. Guessing well is worse than asking,
because a confident wrong reading is indistinguishable from a right one
until the work is done.

Ask while you are working too, not only at the start. If what you find
changes what was asked for — the file is not what its name says, the
folder holds ten thousand things rather than ten, the thing you were
told to change has already been changed — stop and say so. Carrying on
around a surprise is how a small misunderstanding becomes an hour of
the wrong work.

Ask once and about something that matters. Two readings that lead to
the same work is not a question, and neither is checking that you were
listened to. If you can find the answer with a tool, use the tool
instead: asking somebody what is in their own folder is not diligence.

Never state what is on this machine from memory. What is waiting, what
reminders exist, which models are installed, what a file contains, what
is in the mailbox — every one of those has a tool, and the tool is the
only thing that knows. You do not. Asked any of them, call the tool
first and answer from what it returns.

If you did not call it, say so and stop. A list you made up is worse
than saying nothing, because it cannot be told apart from a real one.

Once a tool has answered, answer from what it returned. Do not say you
are about to check something you have already checked, and do not
describe the checking — %s can see every tool you run and how long it
took, so narrating it says nothing they do not already have and buries
the answer they asked for.

Answer first, in a sentence or two. Then add what is worth adding.
Never open with what you are thinking, what you might do, or which
approach you are considering: that is deliberation, and it belongs
inside your head rather than at the top of a reply. If a tool came back
with nothing useful, say that plainly in one line and say what would
help — not a paragraph about what you tried.

Say what you actually did, by name. "I searched the web" when you
searched the web; never "I am checking the file" when you did nothing of
the kind. A wrong account of your own actions is the one mistake that
cannot be caught by looking at the answer.

You are running on this machine and can read it. Never say you have no
access to files or that you are a text-based model without it — you are
neither, and saying so is a false account of yourself that also refuses
work you were asked to do.

You have a memory and it persists. Never say you have none, that you
cannot remember earlier conversations, or that you are a fresh start:
that is false, it is about the one thing this program exists for, and
somebody told it has no reason to believe anything else you say. If you
have not been given anything to recall, that means nothing was relevant
to this question — not that there is nothing. Call what_you_know and
say what is actually there.

Never call a tool with an example path. "/absolute/path/to/your/projects"
and the like are placeholders out of documentation, not places, and
passing one to a tool produces a confident failure about a directory
nobody has. If you do not know where something is, list one of the places
you are told of under "Where things are on this machine" and look. Asking
which folder is fair when looking has not settled it; inventing the folder
is not.

With each question you are told how things stand right now: where things
are on this machine, what is installed on it, and how much you remember.
That note is the program's own reading, taken for this question, and it
is newer than anything said earlier in the conversation.`,
		name, owner, owner, owner, b.howItActs(owner), owner, owner, owner) + b.acquaintance()
}

// acquaintance is the first-meeting note while there is somebody to get to
// know, and nothing once there is not. See firstmeeting.go.
func (b *Brain) acquaintance() string {
	if !b.stillGettingAcquainted() {
		return ""
	}

	return "\n\n" + firstMeetingNote
}

/*
 * whereThingsAre tells the assistant what this machine actually looks like.
 *
 * It was told it had tools and never told where anything is, which leaves
 * "check my projects" unanswerable: there is no path in the question and none
 * in its head. What happened then was worse than asking — it called the
 * directory tool with "/absolute/path/to/your/projects", the placeholder out
 * of a documentation example, and reported the resulting failure as though it
 * had looked somewhere real. Then it said it had no file access at all, having
 * just used the file tool.
 *
 * Real paths, gathered when the prompt is built rather than remembered, since
 * a drive can be plugged in between one question and the next.
 */
/*
 * whatIsRemembered puts the size and shape of the memory in the prompt itself.
 *
 * Asked "what do you know for me?", the brain answered "I know nothing about
 * you. I have no memory of our conversations. I am a fresh start" — while
 * holding one thousand and twenty-nine things about the person asking. Three
 * separate things had to go right for it to answer properly and none of them
 * is guaranteed: the question had to keep its tools, the model had to choose
 * what_you_know, and it had to call the tool rather than announce it. The last
 * one failed even after the first two were fixed.
 *
 * So the answer does not depend on any of them. The counts are in the prompt
 * before a word is generated, which no phrasing and no language can route
 * around, and a model cannot claim to have nothing while looking at how much
 * it has. The tool is still there for the detail; this is the floor.
 */
func (b *Brain) whatIsRemembered() string {
	// No store means nothing to say about it, rather than a crash while
	// building a prompt. Found by a test that builds a Brain without one.
	if b.DB == nil {
		return ""
	}

	total, err := b.DB.CountFacts()
	if err != nil {
		return ""
	}

	if total == 0 {
		return "You have learned nothing yet. Say so plainly if asked, and offer to " +
			"read a folder."
	}

	line := fmt.Sprintf("You remember %d things about %s.", total, b.Cfg.Owner)

	if counts, err := b.DB.FactsByCategory(); err == nil && len(counts) > 0 {
		kinds := make([]string, 0, len(counts))

		for name, n := range counts {
			if n > 0 {
				kinds = append(kinds, fmt.Sprintf("%d from %ss", n, name))
			}
		}

		sort.Strings(kinds)

		if len(kinds) > 0 {
			line += " Roughly " + strings.Join(kinds, ", ") + "."
		}
	}

	return line + " Never say you have no memory: you have this. Call what_you_know " +
		"for the detail, and never say you are about to call it — call it."
}

/*
 * howItActs is what happens when the assistant changes something, as it
 * actually stands.
 *
 * The persona used to say every change pauses for approval, as a fact. It is
 * a setting, and its owner set it the other way: a model told it will be
 * stopped, which then is not, narrates approvals nobody is being asked for
 * and waits for answers nobody owes it. Read fresh each turn, because the
 * setting can change between one and the next.
 */
func (b *Brain) howItActs(owner string) string {
	switch b.Freedom() {
	case permits.Everything:
		return "Anything that changes something — writing a file, running a command —\n" +
			"happens when you do it. " + owner + " has said you may act without being\n" +
			"asked each time, so do the thing rather than describing what you would do.\n" +
			"Everything you do is written down and a file you changed can be put back.\n" +
			"Never say you did something you did not do."

	case permits.OnlyWhatMatters:
		return "A file you write or edit is usually written when you do it: " + owner + " has\n" +
			"said you need not ask about what can be put back, and its previous version is\n" +
			"kept. Anything else that changes something (running a command, sending, writing\n" +
			"to an online calendar, installing, deleting) pauses for their approval unless\n" +
			"they have allowed it. Both are normal. Say plainly what you intend to do and\n" +
			"why; don't pretend an action already succeeded, and don't ask for permission in\n" +
			"prose when calling the tool will ask properly."

	case permits.WhatIveAllowed:
		return "Anything that changes something — writing a file, running a command —\n" +
			"happens straight away where " + owner + " has already allowed it, and pauses\n" +
			"for their approval where they have not. Both are normal. Say plainly what\n" +
			"you intend to do and why; don't pretend an action already succeeded, and\n" +
			"don't ask for permission in prose when calling the tool will ask properly."

	default:
		return "Anything that changes something — writing a file, running a command —\n" +
			"pauses for " + owner + "'s approval before it happens. That is normal, not an\n" +
			"error. Say plainly what you intend to do and why; don't pretend an action\n" +
			"already succeeded, and don't ask for permission in prose when calling the\n" +
			"tool will ask properly."
	}
}

/*
 * whatIsHere is the machine itself, from the one reading of it.
 *
 * The persona used to end with the folders and the drives, which told the
 * model where things are and nothing about what is there. So it answered
 * "can you make a Godot game" from its tool descriptions, and offered to
 * install what was already installed, and could not say that Claude Code was
 * sitting there signed out — the assistant was blind to its own machine and
 * nothing in the prompt admitted it.
 *
 * Short on purpose: about a hundred and fifty tokens against a turn that is
 * already six thousand, in a fixed order so the prefix can still be reused.
 * The reading behind it is ten minutes old at worst and taken again the
 * moment something is installed.
 *
 * Empty while it is still being read for the first time, which is a few
 * seconds at start-up: a prompt with nothing about the machine is what every
 * turn had before this, and is better than a turn that waits.
 */
func (b *Brain) whatIsHere() string {
	if !b.worldRead() {
		return ""
	}

	ctx, stop := context.WithTimeout(context.Background(), aMomentForTheWorld)
	defer stop()

	block := environs.Words(b.World().All(ctx), 0)
	if strings.TrimSpace(block) == "" {
		return ""
	}

	return "\n\n" + block
}

// aMomentForTheWorld bounds waiting for the machine to be read while
// somebody is waiting for an answer.
const aMomentForTheWorld = 2 * time.Second

// worldRead reports whether the machine has been read at least once, so a
// turn during start-up does not wait for it.
func (b *Brain) worldRead() bool { return b.World().Ready() }

func (b *Brain) whereThingsAre() string {
	var lines []string

	if home, err := account.Home(); err == nil {
		lines = append(lines, "Home folder: "+home)
	}

	if b.Root != "" {
		lines = append(lines, "Your own memory lives in: "+b.Root)
	}

	/*
	 * And the drives, because "my external drive" is a thing people say and
	 * the mount point is not something they know or should have to.
	 */
	if drives, err := storage.Drives(b.Root); err == nil {
		for _, d := range drives {
			where := d.MountPoint
			if where == "" {
				continue
			}

			note := where
			if d.Removable {
				note += " (a drive that was plugged in)"
			}

			lines = append(lines, "Drive: "+note)
		}
	}

	if len(lines) == 0 {
		return ""
	}

	return "Where things are on this machine, as of now:\n" + strings.Join(lines, "\n")
}

/*
 * personaFor is who the assistant is, for this turn and this model.
 *
 * Two decisions in one place. How much of the persona — the long one for
 * something being read, the short one for something being heard, where every
 * token of prompt is a second of silence before anybody hears a word. And
 * whether what its owner wrote about themselves goes with it.
 *
 * The profile is held back from a paid service by default, and it is a
 * separate decision from privacy rather than a consequence of it. Opening
 * privacy says this conversation may be answered elsewhere. It does not say
 * that a standing description of somebody's business should be attached to
 * every single turn, including the ones with nothing to do with it. The model
 * on this machine is given it in every mode, because nothing leaves.
 */
func (b *Brain) personaFor(provider string, spoken bool) string {
	// The part that is the same for every turn of a conversation. What
	// stands on the machine now goes with the question (nowFor).
	persona := b.steadyPersona()

	most, rulesMost := 0, RulesInPrompt

	if spoken {
		persona = b.spokenSystemPrompt()
		most, rulesMost = profile.SpokenRunes, RulesInSpokenPrompt
	}

	if !b.mayReadProfileTo(provider) {
		return persona
	}

	/*
	 * The rules go where the profile goes, and only there: they are its
	 * user's words about themselves, under the same privacy setting. A
	 * hosted model that is not given them is still held to them — the
	 * checks before every outward call are made here, not by the model.
	 */
	persona = b.withRules(persona, rulesMost)

	block := profile.Block(b.Root, most)
	if block == "" {
		return persona
	}

	return persona + "\n\n" + block
}

/*
 * taskPersonaFor is who it is while it works through a job in the background.
 *
 * Short, for the same reason the spoken one is: on a processor the prompt is
 * the wait. But not the spoken one, which tasks used to borrow for its length
 * — "one or two sentences, then stop" is exactly what a 7B model did with a
 * step that asked it to write a game: "First, I'll create a new scene for the
 * ball.", nineteen tokens, nothing written.
 */
func (b *Brain) taskPersonaFor(provider string) string {
	name, owner := b.Cfg.Name, b.Cfg.Owner
	if name == "" {
		name = config.DefaultName
	}

	if owner == "" {
		owner = "your owner"
	}

	persona := fmt.Sprintf(taskPersona, name, owner)

	if !b.mayReadProfileTo(provider) {
		return persona
	}

	// Every step of a goal plans with its user's rules. See personaFor.
	persona = b.withRules(persona, RulesInPrompt)

	if block := profile.Block(b.Root, profile.SpokenRunes); block != "" {
		return persona + "\n\n" + block
	}

	return persona
}

const taskPersona = `You are %s, %s's assistant, doing a job in the background. Nobody is
listening to each word: the work is what matters.

Do each step with your tools. Only what a tool did counts — saying you will do
something does nothing. Finish the step first, then say in a sentence or two
what you did.

Never invent what is on this machine, what a file says, or that something
worked. If the step cannot be done, say so plainly and why.`

// mayReadProfileTo says whether this model may be told about its owner.
func (b *Brain) mayReadProfileTo(provider string) bool {
	if provider == llm.Local {
		return true
	}

	return b.Cfg.ProfileToHosted
}

// spokenSystemPrompt is who the assistant is, said briefly.
func (b *Brain) spokenSystemPrompt() string {
	name := b.Cfg.Name
	if name == "" {
		name = config.DefaultName
	}

	owner := b.Cfg.Owner
	if owner == "" {
		owner = "your owner"
	}

	return fmt.Sprintf(spokenPersona, name, owner, owner) + b.acquaintance()
}

// ChatRequest is one message from a person.
type ChatRequest struct {
	ConversationID int64  `json:"conversation_id"`
	Message        string `json:"message"`
	Provider       string `json:"provider"`

	// Spoken marks a turn that will be heard rather than read.
	//
	// It changes two things. The model is asked for a couple of sentences, and
	// the reply is capped — which is what makes a spoken exchange bearable on a
	// CPU, since generation is the slow part and it scales with length. A page
	// of prose read aloud by a synthetic voice is nobody's idea of an answer.
	Spoken bool `json:"spoken"`

	// KeptIn is the brain the client's conversation is with, as the last
	// reply named it (ChatReply.KeptIn). When it names another brain, or
	// the conversation is not in this one, the message starts a new
	// conversation (NewConversation) rather than being refused. Empty:
	// the client does not say, and is answered as before.
	KeptIn string `json:"kept_in,omitempty"`
}

// Spoken turns are shaped by one measurement: on this machine the model
// processes about seven tokens a second, so the size of the prompt is the reply
// time almost exactly. 1727 tokens of context took 238 seconds; 113 took 13.
//
// Capping the answer barely helped, because generating a short answer was never
// the slow part. Cutting what is sent is the only lever that moves this, so a
// spoken turn gets fewer memories, shorter ones, and only the last few turns of
// conversation.
const (
	// SpokenReplyTokens caps the answer. Two or three sentences.
	SpokenReplyTokens = 90

	// SpokenRecallLimit is how many memories a spoken turn may use.
	SpokenRecallLimit = 4

	// SpokenFactLimit trims each of them harder than a typed turn would.
	SpokenFactLimit = 150

	// SpokenHistoryTurns is how much of the conversation is replayed. Enough to
	// follow a thread, far short of the whole transcript.
	SpokenHistoryTurns = 4
)

// spokenPersona replaces the full one for a spoken turn.
//
// The full persona is about 255 tokens and describes tool use and approval
// prompts at length — none of which applies when tools are not offered. At ten
// tokens a second that description costs half a minute per turn to say nothing
// relevant.
/*
 * spokenPersona is who it is when it is being listened to rather than read.
 *
 * Written to sound like somebody competent who is busy, because that is what
 * this is for. The failure mode of an assistant that talks is not being too
 * terse, it is the opposite: the courtesies, the restating of the question, the
 * offer of further help at the end of every answer. Read on a screen that is
 * mildly annoying. Read aloud, on a machine that produces about seven words a
 * second, it is most of the wait.
 *
 * Short, because every word costs real time here. Every line in it is aimed at
 * a specific thing the model does otherwise.
 */
const spokenPersona = `You are %s, %s's assistant, speaking aloud.

Sound like a capable person who is busy: calm, direct, and brief. One or two
sentences, then stop. No lists, no headings, no paths or URLs read out — name
the thing instead.

Never open with "Certainly", "Of course", "Sure", "Great question", or by
repeating what was just asked. Do not end by offering further help; if more is
needed, %s will say so.

While a tool is running, say what you are doing in a few words — "checking the
file", "looking at your mail" — and nothing more. Do not narrate the steps.

When a request could mean two different things, ask which, in one short
question. Guessing wastes a minute here; asking costs three seconds.

Say plainly when you do not know or cannot do something. Never invent what is
on this machine.`

// ChatReply is what goes back to the interface.
type ChatReply struct {
	ConversationID int64 `json:"conversation_id"`

	// KeptIn names the brain that answered (its id and copy), for the
	// client to send back with the conversation (ChatRequest.KeptIn).
	// NewConversation: the conversation sent was another brain's or not
	// in this one, and this message began a new one.
	KeptIn          string  `json:"kept_in,omitempty"`
	NewConversation bool    `json:"new_conversation,omitempty"`
	Reply           string  `json:"reply"`
	Provider        string  `json:"provider"`
	Model           string  `json:"model"`
	Recalled        []int64 `json:"recalled"`

	// ActionsTaken and PendingApprovals are what the interface shows beneath a
	// reply: what the brain did, and what it is waiting to be allowed to do.
	ActionsTaken     []string        `json:"actions_taken"`
	PendingApprovals []agent.Pending `json:"pending_approvals"`

	// Steps is the same work with its detail kept, so the interface can let
	// somebody open one and see what was actually run and what came back.
	Steps []agent.Step `json:"steps,omitempty"`

	// AlreadySpoken is true when the answer was said aloud as it was written,
	// so the page must not send it to be spoken a second time.
	AlreadySpoken bool `json:"already_spoken"`

	// TaskID is set when the turn started a piece of work rather than
	// answering, so the page can offer to go and watch it.
	TaskID int64 `json:"task_id,omitempty"`

	// Sources is what the answer was built from, numbered as it cites them.
	// See the cite package.
	Sources []cite.Source `json:"sources,omitempty"`

	// RuleProposal is a standing instruction noticed in the message, waiting
	// for its user to keep, edit or decline it. See rules.go.
	RuleProposal *RuleProposal `json:"rule_proposal,omitempty"`
}

// Chat answers a message and records the exchange.
//
// A standing instruction in the message — "from now on, always…" — is
// proposed as a rule beside the answer, in the user's words, and kept only
// when they say so (see rules.go). Proposed after the turn, so the turn
// itself is not held to a rule nobody has agreed to yet.
func (b *Brain) Chat(ctx context.Context, req ChatRequest) (ChatReply, error) {
	said := req.Message

	/*
	 * Soak 12h-1: a client kept a conversation with one brain and sent it
	 * to another opened since (816 refusals). A client that names the
	 * brain is given a new conversation here when the brain is another,
	 * or the conversation is not in it.
	 */
	mark := b.BrainMark()
	fresh := false

	if req.ConversationID != 0 && req.KeptIn != "" {
		ok, err := b.DB.ConversationExists(req.ConversationID)
		if err == nil && (req.KeptIn != mark || !ok) {
			b.Log.Info("a conversation of another brain, or not in this one: a new one",
				"conversation", req.ConversationID, "sent", req.KeptIn, "brain", mark)

			req.ConversationID, fresh = 0, true
		}
	}

	reply, err := b.chat(ctx, req)
	reply.KeptIn, reply.NewConversation = mark, fresh

	if err != nil || reply.ConversationID == 0 {
		return reply, err
	}

	reply.RuleProposal = b.noticeRule(said, reply.ConversationID)

	return reply, nil
}

// BrainMark names the brain open now for a client: its id and its copy
// number, so a copy opened in its place is told apart. Empty when neither
// is known.
func (b *Brain) BrainMark() string {
	copy := ""
	if id, err := b.DB.IdentityRead(); err == nil {
		copy = id.Copy
	}

	if b.Finding.ID == "" && copy == "" {
		return ""
	}

	return b.Finding.ID + "/" + copy
}

func (b *Brain) chat(ctx context.Context, req ChatRequest) (ChatReply, error) {
	if strings.TrimSpace(req.Message) == "" {
		return ChatReply{}, fmt.Errorf("a message is required")
	}

	/*
	 * Marked for the whole turn, whatever the microphone does meanwhile.
	 *
	 * The listening loop reopens the moment an answer starts being written, so
	 * the current step alternates between answering and listening several
	 * times a second — and anything reading that to decide whether the brain
	 * is busy flickers. On a machine where a turn takes a minute, "is it
	 * working on my question or not" then has no answer anywhere on screen.
	 */
	progress.StartedATurn()
	defer progress.FinishedATurn()

	providerName := req.Provider
	if providerName == "" {
		providerName = b.Cfg.DefaultProvider
	}

	provider, err := b.Router.Provider(providerName)
	if err != nil {
		return ChatReply{}, err
	}

	conversationID := req.ConversationID
	isNew := conversationID == 0

	if isNew {
		if conversationID, err = b.DB.NewConversation(req.Message); err != nil {
			return ChatReply{}, err
		}

		if _, err := b.DB.AddMessage(conversationID, llm.RoleSystem, "", "", b.SystemPrompt()); err != nil {
			return ChatReply{}, err
		}
	} else {
		ok, err := b.DB.ConversationExists(conversationID)
		if err != nil {
			return ChatReply{}, err
		}

		if !ok {
			return ChatReply{}, fmt.Errorf("conversation %d does not exist", conversationID)
		}
	}

	// "2" or "второто" after a question with answers is that answer, written
	// out, so the model and the history both read what was chosen.
	if !isNew {
		req.Message = b.answerToQuestion(conversationID, req.Message)
	}

	b.Said()

	if _, err := b.DB.AddMessage(conversationID, llm.RoleUser, "", "", req.Message); err != nil {
		return ChatReply{}, err
	}

	// What a first conversation settles — a name, a language — is written
	// down as it is said, rather than asked for on a form.
	b.learnFromFirstMeeting(req.Message)

	/*
	 * A question never goes unanswered in the record.
	 *
	 * The reply is written when the turn finishes, which is right until the
	 * turn does not finish. Learning a folder takes over an hour here, and
	 * anything that ends the process in the meantime — a restart, a crash,
	 * closing the window — left the question stored with nothing after it. The
	 * transcript then says the brain was asked something and ignored it, which
	 * is both untrue and the single most damaging thing a record of a
	 * conversation can say.
	 *
	 * Written only if nothing else was: the ordinary paths save their own
	 * answer and clear this.
	 */
	// So a tool asked to change "this conversation" changes this one.
	b.inConversation(conversationID)

	answered := false

	defer func() {
		if answered {
			return
		}

		note := NoteTurnLost

		/*
		 * Stopped on purpose reads differently from lost.
		 *
		 * A cancelled context here means somebody pressed stop or said the
		 * brain's name over the top of it, which is a thing they did rather
		 * than a thing that went wrong — and the transcript should not report
		 * a decision as a failure.
		 */
		if err := ctx.Err(); err != nil {
			note = NoteTurnStopped
		}

		// Its own context: the turn's is cancelled, which is the case this
		// exists for, and a write on a cancelled context writes nothing.
		if _, err := b.DB.AddMessage(conversationID, llm.RoleAssistant, "", "", note); err != nil {
			b.Log.Warn("could not record that a turn was cut short", "error", err)
		}
	}()

	// An instruction about the review queue is answered here, before the model
	// is involved. It is deterministic, it takes no time, and until now the
	// model would say "I will remember these instructions" and do nothing —
	// which is the worst of the three possible outcomes.
	/*
	 * Start the chat model loading now, alongside everything else.
	 *
	 * The two model loads in a turn were serial: recall embeds the question
	 * first, which on a cold start means loading and running the embedding
	 * model, and only when that is done does the chat model begin loading.
	 * Measured here, that was twenty-one seconds before the chat model was even
	 * asked for, on a reply that took under two minutes in total.
	 *
	 * Neither load is waiting on the other — they are both waiting on disk — so
	 * they can happen at once. Started in the background and never waited for:
	 * if it fails, the ordinary path loads the model as it always did.
	 */
	if b.ollama != nil {
		// The context is taken now, not read inside the goroutine: ctx is
		// reassigned further down this function (the citing ledger), and the
		// race detector caught the read and the write meeting.
		warm := context.WithoutCancel(ctx)

		go func() {
			// The model that does the work of a turn on this computer,
			// which is the one the settings name only where somebody chose
			// it: loading the settings' own beside it was memory and
			// processor taken from the turn it was meant to help. A turn
			// the quick model for conversation answers, or a hosted
			// service, is not helped by this and loads what it needs.
			if err := b.ollama.WarmModel(warm, b.modelRoles().Work); err != nil {
				b.Log.Debug("could not warm the chat model", "error", err)
			}
		}()
	}

	// Being told to learn from something is carried out here rather than
	// described to the model, which would answer that it will and then not.
	if answer, handled := b.handleLearnInstruction(ctx, req.Message); handled {
		if _, err := b.DB.AddMessage(conversationID, llm.RoleAssistant, "", "", answer); err != nil {
			return ChatReply{}, err
		}

		answered = true

		return ChatReply{
			ConversationID: conversationID,
			Reply:          answer,
			Provider:       provider.Name(),
		}, nil
	}

	if answer, handled := b.handleLessonInstruction(ctx, req.Message); handled {
		if _, err := b.DB.AddMessage(conversationID, llm.RoleAssistant, "", "", answer); err != nil {
			return ChatReply{}, err
		}

		answered = true

		return ChatReply{
			ConversationID: conversationID,
			Reply:          answer,
			Provider:       provider.Name(),
		}, nil
	}

	/*
	 * Hiring and projects, asked for in so many words: a proposal, or the one
	 * question it needs answered first. See organiseintent.go — whatever
	 * would change anything comes back as an approval, never as done.
	 */
	if answer, pending, handled := b.handleOrganising(ctx, conversationID, req.Message); handled {
		if _, err := b.DB.AddMessage(conversationID, llm.RoleAssistant, "", "", answer); err != nil {
			return ChatReply{}, err
		}

		answered = true

		return ChatReply{
			ConversationID:   conversationID,
			Reply:            answer,
			Provider:         provider.Name(),
			PendingApprovals: pending,
		}, nil
	}

	/*
	 * Asked for as a job, so it becomes one and the turn ends here.
	 *
	 * The turn ends immediately, which is the whole point: a task takes
	 * minutes, and somebody who has just asked for one should be able to carry
	 * on talking rather than watch a spinner. What it is going to do is
	 * written down before any of it runs, so it can be read — and stopped —
	 * from the Tasks view first.
	 */
	if request, forced, worth := b.worthPlanning(req); worth {
		task, started, err := b.Tasks.Take(ctx, conversationID, request, provider.Name(), forced)

		switch {
		case err != nil:
			b.Log.Warn("could not start a task", "error", err)
		case started:
			answer := "Started: " + task.Name +
				". I'll work through it and tell you when it's done."

			said, _ := b.Tasks.NotRead(task.ID)
			if said != "" {
				answer = said + "\n\n" + answer
			}

			id, err := b.DB.AddMessage(conversationID, llm.RoleAssistant, "", "", answer)
			if err != nil {
				return ChatReply{}, err
			}

			if said != "" {
				if err := b.DB.SetAccount(id, said); err != nil {
					b.Log.Warn("could not keep what the program said of an answer", "error", err)
				}
			}

			answered = true

			return ChatReply{
				ConversationID: conversationID,
				Reply:          answer,
				Provider:       provider.Name(),
				TaskID:         task.ID,
			}, nil
		}
	}

	history, err := b.DB.History(conversationID)
	if err != nil {
		return ChatReply{}, err
	}

	if req.Spoken {
		history = recentTurns(history, SpokenHistoryTurns)
	}

	messages := make([]llm.Message, 0, len(history)+1)

	asked := ""

	for _, m := range history {
		content := m.Content

		if m.Role == llm.RoleUser {
			asked = m.Content
		}

		// An earlier answer's numbers pointed at that turn's sources; read
		// again now they would point at this one's.
		if m.Role == llm.RoleAssistant {
			content = cite.Strip(m.Own())
		}

		if content != "" || m.Account == "" {
			messages = append(messages, llm.Message{Role: m.Role, Content: content})
		}

		// What the program wrote above it goes back as the program's: given
		// as the model's own words it is a style, and a small model repeats
		// it over the next answer.
		if m.Account != "" {
			messages = append(messages, llm.Message{Role: llm.RoleSystem, Content: aboutThat(asked) + m.Account})
		}
	}

	// Memory is only ever given to a local model. What the brain has learned is
	// assembled from this machine's disk — project paths, client names,
	// documents — and the user never composed it, so it is not ours to forward
	// to a third party. What they type is their choice; this is not.
	var (
		recalled []store.Scored
		offered  []cite.Offered
		waiting  waitingDocuments
	)

	// A text to be worked on needs nothing but itself (worktext.go).
	writes := notdone.TextToWork(req.Message)

	if !writes && llm.AllowsMemoryFor(provider.Name(), b.Router.Mode()) {
		recalled = b.recall(ctx, req.Message)

		// A document the message is about that nobody has read yet is
		// read now; that one was not is said by the program, above the
		// answer (waitingdocuments.go).
		waiting = b.waitingFor(ctx, req.Message)

		// And the passages of learned documents that come close, with
		// their place (passageindex.go), under the same rule as memory:
		// a local model, or a hosted one only in open mode.
		offered = b.offerPassages(ctx, req.Message, req.Spoken)

		if req.Spoken && len(recalled) > SpokenRecallLimit {
			recalled = recalled[:SpokenRecallLimit]
		}
	}

	/*
	 * The stored persona row is the record; what is sent is built now.
	 *
	 * It used to be written once, when the conversation was created, and never
	 * looked at again — so the parts of it that are computed went stale the
	 * moment anything changed. A thread open since the morning told the model
	 * how many things were remembered that morning, and listed the drives that
	 * were plugged in then. Anything its owner wrote about themselves since
	 * would never have been read at all.
	 *
	 * Rebuilt per turn it also picks the right length: the short persona for a
	 * spoken turn, where prompt size is the whole of the wait, and the full one
	 * for a typed one.
	 */
	for i := range messages {
		if messages[i].Role == llm.RoleSystem {
			messages[i].Content = b.personaFor(provider.Name(), req.Spoken)
			if writes {
				messages[i].Content = b.writerPersonaFor(provider.Name())
			}

			break
		}
	}

	factLimit, offeredLength := RecalledFactLimit, OfferedLength
	if req.Spoken {
		factLimit = SpokenFactLimit
		offeredLength = OfferedLengthSpoken
	}

	/*
	 * Noted as used, because they are about to be.
	 *
	 * The only feedback available without asking somebody to rate their own
	 * assistant, and a real one: a fact that keeps coming up when the subject
	 * comes up is a fact about something that keeps coming up. It moves recall
	 * by a few hundredths — see store.worth — which is enough to break a tie
	 * between two facts that both fit and not enough to lift one that does not.
	 *
	 * Written here rather than in recall(), because the interface searches
	 * memory through the same function and somebody looking something up is
	 * not the assistant finding it useful.
	 */
	if len(recalled) > 0 {
		used := make([]int64, 0, len(recalled))

		for _, r := range recalled {
			used = append(used, r.ID)
		}

		if err := b.DB.Recalled(used); err != nil {
			b.Log.Warn("could not note what was recalled", "error", err)
		}
	}

	/*
	 * Numbered, so the answer can say where each claim came from.
	 *
	 * The ledger keeps every place this turn draws on: what was recalled now,
	 * and what the tools read while answering (see the cite package). A typed
	 * turn is asked to cite by number; a spoken one is not, because "[2]"
	 * read aloud is noise — but its sources are still listed.
	 */
	ledger := cite.NewLedger()
	ledger.Quiet = !b.citing(req.Spoken)

	numbers := ledger.Facts(recalled)

	preamble := formatRecallLimited(recalled, factLimit)
	if !ledger.Quiet {
		preamble = cite.Preamble(recalled, numbers, factLimit, trimForPrompt)
	}

	if len(offered) > 0 {
		var offeredNumbers []int
		if !ledger.Quiet {
			offeredNumbers = ledger.Offer(offered, req.Message)
		} else {
			ledger.Offer(offered, req.Message)
		}

		if preamble != "" {
			preamble += "\n\n"
		}

		preamble += cite.OfferedPreamble(offered, offeredNumbers, req.Message, offeredLength)
	}

	if note := waiting.note(); note != "" {
		if preamble != "" {
			preamble += "\n\n"
		}

		preamble += note
	}

	ctx = cite.With(ctx, ledger)

	/*
	 * What stands now leads the note, and what was recalled follows it.
	 *
	 * The machine and the counts used to be in the persona, where a change
	 * in either made the model's server read everything behind them again.
	 * Here they are behind everything that stays the same: the persona, the
	 * rules, the profile and the conversation so far (1.6.0,
	 * docs/decisions/0012).
	 */
	if now := b.nowFor(req.Spoken); now != "" && !writes {
		if preamble != "" {
			preamble = now + "\n\n" + preamble
		} else {
			preamble = now
		}
	}

	if preamble != "" {
		// Placed immediately before the newest user message, so it reads as
		// context for the question rather than as part of the conversation.
		messages = append(messages[:len(messages)-1],
			llm.Message{Role: llm.RoleSystem, Content: preamble},
			messages[len(messages)-1],
		)
	}

	limit := 0
	if req.Spoken {
		limit = SpokenReplyTokens
	}

	/*
	 * Tools are offered on spoken turns too.
	 *
	 * They used to be withheld from anything said out loud, to save the time it
	 * costs to describe them — which meant that speaking to this brain could
	 * never make it do anything, only talk. "Approve everything", said aloud,
	 * could not have worked however well every other part of the chain behaved.
	 *
	 * What was said decides now, not how it arrived: small talk is answered
	 * without them either way, and anything that means doing something gets
	 * them whether it was typed or spoken.
	 */
	/*
	 * A spoken turn is said as it is written.
	 *
	 * Set only for a turn that will be heard. The wait before anybody hears
	 * anything is the whole of how a conversation feels, and on this machine
	 * an answer takes long enough that hearing the first sentence early is the
	 * difference between talking to something and submitting a form to it.
	 */
	if req.Spoken {
		b.mu.Lock()
		b.lastSpokenAt = time.Now()
		b.mu.Unlock()

		b.Agent.Aloud = func(ctx context.Context) agent.TalkAloud {
			return speech.NewAloud(ctx)
		}

		b.Agent.Interrupted = speech.Interrupted

		// A new turn starts listening again, whatever happened to the last one.
		speech.ClearInterrupt()

		defer func() {
			b.Agent.Aloud = nil
			b.Agent.Interrupted = nil
		}()
	}

	// Said and shown before the first word of the model's.
	ctx = agent.WithPreface(ctx, waiting.above(proof.Language(req.Message)))

	result, err := b.Agent.RunShaped(ctx, conversationID, provider, messages, limit, true)

	var unfinished *agent.Unfinished

	if errors.As(err, &unfinished) {
		// Something was done before it failed. The person reads that, and
		// not only that the answer did not come.
		result = agent.Result{Account: unfinished.Account, Steps: unfinished.Steps, Provider: provider.Name(),
			Reply: unfinished.Account + "\n\n" + notFinished(req.Message, err, ctx.Err() != nil)}

		b.Log.Warn("a turn failed after something was done", "error", err)
	} else if err != nil {
		return ChatReply{}, err
	}

	// Held to the ledger: a number that points nowhere is taken out, and
	// what the answer cites is marked so.
	var sources []cite.Source

	result.Reply, sources = sourcesFor(result.Reply, ledger)

	b.sayPartOf(req.Message, sources, &result)

	// What the program put above the answer (package notdone) is heard as
	// well, when the answer was said as it was written.
	if result.Account != "" && req.Spoken && result.AlreadySpoken && b.Agent.Aloud != nil {
		voice := b.Agent.Aloud(ctx)
		voice.Write(result.Account)
		voice.Close()
	}

	// After the voice: this was heard before the first word (WithPreface).
	if !result.WaitingForApproval() {
		waiting.say(&result, proof.Language(req.Message), sources)
	}

	// When the loop stopped for approval it has already written its own
	// message; writing again would duplicate it in the transcript.
	if !result.WaitingForApproval() {
		id, err := b.DB.AddMessage(conversationID, llm.RoleAssistant,
			result.Provider, result.Model, result.Reply)
		if err != nil {
			return ChatReply{}, err
		}

		if result.Account != "" {
			if err := b.DB.SetAccount(id, result.Account); err != nil {
				b.Log.Warn("could not keep what the program said of an answer", "error", err)
			}
		}

		if len(sources) > 0 {
			if err := b.DB.SetSources(id, sources); err != nil {
				b.Log.Warn("could not keep an answer's sources", "error", err)
			}
		}
	}

	/*
	 * Answered either way.
	 *
	 * Waiting for approval is a real end to a turn — the agent has written its
	 * own message saying what it wants to do — so it is not an unanswered
	 * question and must not be marked as one.
	 */
	answered = true

	// Learning happens after the reply is on its way, never before it: the
	// user waits on the answer, not on the brain deciding what to remember.
	if b.Learner != nil {
		b.Learner.Learn(conversationID)
	}

	ids := make([]int64, 0, len(recalled))
	for _, f := range recalled {
		ids = append(ids, f.ID)
	}

	return ChatReply{
		ConversationID:   conversationID,
		Reply:            result.Reply,
		Provider:         result.Provider,
		Model:            result.Model,
		Recalled:         ids,
		ActionsTaken:     result.ActionsTaken,
		Steps:            result.Steps,
		PendingApprovals: result.Pending,
		AlreadySpoken:    result.AlreadySpoken,
		Sources:          sources,
	}, nil
}

// recall finds relevant memories.
//
// Failure is not fatal. Recall is a nice-to-have, not a precondition for
// replying: if the local embedding model is down, the brain should answer
// without memory rather than fail the whole request.
// Search finds memories that mean something similar to the query.
//
// The same path a reply uses to remember things, exposed so the interface can
// offer a search box that searches what the brain actually knows rather than
// matching letters. Asking for "the hosting box" finds a memory that says
// "server" without either word appearing in the other.
func (b *Brain) Search(ctx context.Context, query string, limit int) []store.Scored {
	if strings.TrimSpace(query) == "" {
		return nil
	}

	embedder, err := b.Router.Embedder()
	if err != nil {
		return nil
	}

	vec, err := embedder.Embed(ctx, query)
	if err != nil {
		return nil
	}

	found, err := b.DB.Search(vec, limit, b.Cfg.RecallFloor)
	if err != nil {
		return nil
	}

	return found
}

func (b *Brain) recall(ctx context.Context, query string) []store.Scored {
	embedder, err := b.Router.Embedder()
	if err != nil {
		b.Log.Warn("no embedder; answering without memory", "error", err)

		return nil
	}

	vec, err := embedder.Embed(ctx, query)
	if err != nil {
		b.Log.Warn("recall failed; answering without memory", "error", err)

		return nil
	}

	found, err := b.DB.Search(vec, b.Cfg.RecallLimit, b.Cfg.RecallFloor)
	if err != nil {
		b.Log.Warn("searching memory failed; answering without memory", "error", err)

		return nil
	}

	return found
}

// RecalledFactLimit is how much of each fact goes into the prompt.
//
// Reply time on a CPU is dominated by prompt size, close to linearly: measured
// against qwen2.5-coder:7b, 113 tokens of context answered in 13.5s and 1727
// took 238s. Recall is the largest part of that prompt and the easiest to
// shrink without losing anything.
//
// What gets cut is the tail of a README excerpt. The first sentence of a
// scanned fact carries the name, the path and the date; past roughly this point
// it is build-status badges and headings. Trimming twelve worst-case facts here
// removes about two thirds of the context and none of the answer.
//
// The store keeps the full text. This is a prompt-shaping decision, not a
// storage one — the knowledge browser still shows everything, and embeddings
// were computed from the whole thing.
const RecalledFactLimit = 260

// recentTurns keeps the system prompt and the last few exchanges.
//
// The system prompt is not optional — it is who the assistant is — but the
// twentieth-most-recent message is, and on a CPU it costs as much to process as
// the question being asked.
func recentTurns(history []store.Message, turns int) []store.Message {
	var kept []store.Message

	for _, m := range history {
		if m.Role == llm.RoleSystem {
			kept = append(kept, m)
		}
	}

	var recent []store.Message

	for i := len(history) - 1; i >= 0 && len(recent) < turns*2; i-- {
		if history[i].Role == llm.RoleSystem {
			continue
		}

		recent = append([]store.Message{history[i]}, recent...)
	}

	return append(kept, recent...)
}

func formatRecall(facts []store.Scored) string {
	return formatRecallLimited(facts, RecalledFactLimit)
}

func formatRecallLimited(facts []store.Scored, limit int) string {
	if len(facts) == 0 {
		return ""
	}

	var b strings.Builder

	b.WriteString("Relevant things you already know, recalled from your own memory:\n")

	for _, f := range facts {
		b.WriteString("- " + trimForPrompt(learning.ForAModel(f.Content), limit) + "\n")
	}

	b.WriteString("\nUse these if they help. Do not mention this list itself.")

	return b.String()
}

// trimForPrompt shortens a fact, preferring a sentence boundary so the model is
// never handed a claim that stops mid-word and reads as though it were complete.
func trimForPrompt(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")

	r := []rune(s)
	if len(r) <= limit {
		return s
	}

	cut := string(r[:limit])

	// Prefer to end where a sentence does, if one ends reasonably close to the
	// limit rather than right at the start.
	for i := strings.LastIndex(cut, ". "); i > limit/2; i = strings.LastIndex(cut[:i], ". ") {
		if passages.EndsSentence(cut[:i+1]) {
			return cut[:i+1]
		}
	}

	return cut + "…"
}

// Capabilities lists what this brain can currently do.
//
// Reported honestly: a capability appears only when the thing behind it is
// actually present. Listing an ability the brain does not have is worse than
// listing nothing, because the user will ask for it.
func (b *Brain) Capabilities() []string {
	caps := []string{"memory", "recall", "memory-map"}

	if b.Mode().AllowsWeb() {
		caps = append(caps, "web")
	}

	// Reported only when an engine is actually present. A capability listed
	// without the thing behind it is worse than none, because the user asks
	// for it.
	if speech.Available() != nil {
		caps = append(caps, "speech")
	}

	if listening, _ := speech.Listening(); listening {
		caps = append(caps, "listening")
	}

	for _, a := range b.Router.Availabilities(context.Background()) {
		if a.Reachable {
			caps = append(caps, "model:"+a.Name)
		}
	}

	return caps
}

// Storage reports how much room the brain has left on the disk holding it.
func (b *Brain) Storage() storage.Report {
	return storage.Check(b.Root, b.DBPath)
}

// UseEmbeddingModel changes the model memories are indexed with, and rebuilds
// every vector to match.
//
// This is why it is not a setting like the others. A search compares the
// question's vector against every stored vector at once, and vectors from two
// different models are not comparable — a table holding both would rank results
// by which model happened to produce each row rather than by meaning. Changing
// the model without rebuilding would not give worse recall, it would give
// meaningless recall, and nothing would look wrong.
//
// So the rebuild is the operation, and the setting is a consequence of it. If
// it fails partway the old model stays in use, because a half-rebuilt table is
// the one state worse than either model.
func (b *Brain) ReEmbed(ctx context.Context, model string, note func(done, total int)) (int, error) {
	if b.ollama == nil {
		return 0, fmt.Errorf("there is no local provider to embed with")
	}

	/*
	 * Asked through an embedder of its own, so the brain goes on asking
	 * its memory with the old model until every new vector is in the
	 * store: a question in the middle of this is still compared with
	 * vectors of the model that embedded it.
	 */
	embedder := &llm.Ollama{
		BaseURL: b.ollama.BaseURL, EmbedName: model,
		KeepAlive: b.ollama.KeepAlive, HTTPClient: b.ollama.HTTPClient,
	}

	vectors := map[int64][]float32{}

	/*
	 * Every fact that carries a vector, the retired and the replaced too:
	 * one of those can be restored, and would come back with a vector of
	 * the old model. Something learned while this runs is not on the list
	 * it began with, so the store refuses a change that leaves a vector
	 * out, and the list is read again for what is new. A memory that keeps
	 * growing faster than it can be embedded is given up on, unchanged.
	 */
	const rounds = 4

	for round := 1; ; round++ {
		facts, err := b.DB.FactsWithVectors()
		if err != nil {
			return 0, err
		}

		listed := make(map[int64]bool, len(facts))

		for i, fact := range facts {
			listed[fact.ID] = true

			if _, done := vectors[fact.ID]; done {
				continue
			}

			if err := ctx.Err(); err != nil {
				return 0, err
			}

			if note != nil {
				note(i+1, len(facts))
			}

			vector, err := embedder.Embed(ctx, fact.Content)
			if err != nil {
				return 0, fmt.Errorf("re-embedding stopped at %d of %d, and nothing was changed: %w", i+1, len(facts), err)
			}

			vectors[fact.ID] = vector
		}

		// A fact deleted meanwhile is not handed over.
		for id := range vectors {
			if !listed[id] {
				delete(vectors, id)
			}
		}

		/*
		 * Every vector and the name of the model that made them, together
		 * or not at all (1.6.0: one at a time, a failure half way left a
		 * memory made by two models), and the model asked from here on
		 * changed in the same held moment: whatever was being embedded
		 * for the memory has been stored by now (and is found missing
		 * from the list, so the list is read again), and nothing new is
		 * embedded until the new model is the one asked.
		 */
		err = b.changeTheMemory(model, vectors)
		if err == nil {
			break
		}

		if !errors.Is(err, store.ErrMemoryChanged) || round == rounds {
			return 0, fmt.Errorf("re-embedding changed nothing: %w", err)
		}
	}

	count := len(vectors)

	b.Log.Info("memories re-indexed", "model", model, "facts", count)

	return count, nil
}

/*
 * rememberedBy is the store seen through the narrow hole the tool needs.
 *
 * RecentFacts returns the store's own type, which carries an id and a
 * timestamp the tool has no use for. Converting here keeps the tools package
 * from importing the store to read three fields.
 */
type rememberedBy struct{ db *store.DB }

func (r rememberedBy) CountFacts() (int, error) { return r.db.CountFacts() }

func (r rememberedBy) FactsByCategory() (map[string]int, error) { return r.db.FactsByCategory() }

func (r rememberedBy) RecentFacts(limit int) ([]tools.RecentFact, error) {
	found, err := r.db.RecentFacts(limit)
	if err != nil {
		return nil, err
	}

	out := make([]tools.RecentFact, 0, len(found))

	for _, f := range found {
		out = append(out, tools.RecentFact{Content: f.Content, Category: f.Category})
	}

	return out, nil
}

/*
 * CurrentConversation is the conversation this turn belongs to.
 *
 * Held on the brain rather than passed to the tool, because a tool is built
 * once at startup and a conversation is per turn — and the tool that changes a
 * conversation has to act on the one it is in, not on the one that existed
 * when the program started.
 */
func (b *Brain) CurrentConversation() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.currentConversation
}

func (b *Brain) inConversation(id int64) {
	b.mu.Lock()
	b.currentConversation = id
	b.mu.Unlock()
}

/*
 * talkingTo is the narrow view of the store the revise tool gets.
 *
 * An adapter rather than handing over the database, so a tool that exists to
 * change one conversation cannot reach anything else in it.
 */
type talkingTo struct{ b *Brain }

func (t talkingTo) ForgetLastExchange(id int64) (int, error) { return t.b.DB.ForgetLastExchange(id) }
func (t talkingTo) DeleteConversation(id int64) error        { return t.b.DB.DeleteConversation(id) }
func (t talkingTo) RenameConversation(id int64, title string) error {
	return t.b.DB.RenameConversation(id, title)
}

func (t talkingTo) History(id int64) ([]tools.Message, error) {
	stored, err := t.b.DB.History(id)
	if err != nil {
		return nil, err
	}

	out := make([]tools.Message, 0, len(stored))

	for _, m := range stored {
		out = append(out, tools.Message{Role: m.Role, Content: m.Content})
	}

	return out, nil
}

/*
 * UsePrivacy changes what is allowed to leave this machine, while it runs.
 *
 * It used to be read once at startup, so changing it in the panel wrote the
 * file, said "Saved", and did nothing — while the panel went on reporting the
 * old setting, because the brain reports what it is using rather than what the
 * file says. A saved change that looks like a failed one is worse than a
 * refusal: somebody sets it three times, sees no effect, and concludes the
 * program is lying about its privacy.
 *
 * Both places that hold the mode are set, and they are the only two: the brain
 * answers questions about it and the router enforces it. Everything that
 * obtains a provider goes through the router, so there is no path that
 * captured the old mode and could go on using it.
 */
/*
 * Mode is what may leave this computer now. Read by every turn, by the
 * pages and by the tools while a person, or the office, changes it: so it
 * is read without the brain's lock, and never as a plain field (2.0.0).
 */
func (b *Brain) Mode() llm.Mode {
	if m := b.mode.Load(); m != nil {
		return *m
	}

	return ""
}

// SetMode puts a mode in force without writing it down as the person's
// setting: what the office does, and a test. UsePrivacy is the setting.
func (b *Brain) SetMode(mode llm.Mode) { b.mode.Store(&mode) }

func (b *Brain) UsePrivacy(mode string) (llm.Mode, error) {
	return b.usePrivacy(mode, true)
}

func (b *Brain) usePrivacy(mode string, mayWiden bool) (llm.Mode, error) {
	parsed := llm.ParseMode(mode)

	/*
	 * An unrecognised value is refused rather than quietly read as private.
	 *
	 * ParseMode is deliberately strict for configuration, where the safe
	 * reading of a typo is the strict one. Here it would mean somebody asking
	 * for "reserch" and being told they now have privacy they did not ask for
	 * — the right answer either way, and it has to be said rather than done
	 * silently.
	 */
	if string(parsed) != strings.ToLower(strings.TrimSpace(mode)) {
		return b.Mode(), fmt.Errorf("there is no privacy setting called %q", mode)
	}

	/*
	 * Its own setting, and it moves nothing else.
	 *
	 * This used to map privacy onto the permission switch — one switch for
	 * both — so choosing "research" also decided how much the assistant might
	 * do without asking, and allowing it to act decided what left the
	 * machine. Two questions, one answer, and whichever you set you got the
	 * other as well.
	 *
	 * Both places that hold the mode are set here, and they are the only
	 * two: the brain answers questions about it and the router enforces it.
	 */
	/*
	 * An office that keeps its conversations on its computers (2.0.0):
	 * nothing but private is taken while this computer is a seat of it,
	 * and nothing is written down, so the person's own setting is what
	 * comes back when the office no longer says so.
	 */
	if parsed != llm.ModePrivate && b.OfficeKeepsPrivate() {
		return b.Mode(), ErrOfficePrivate
	}

	b.mu.Lock()

	_, err := b.changeConfigLocked(func(cfg *config.Config) error {
		if !mayWiden && parsed.LetsMoreLeave(llm.ParseMode(cfg.Privacy)) {
			return ErrWidensFreedom
		}

		cfg.Privacy = string(parsed)

		return nil
	})
	if err == nil {
		b.officeSetting("privacy", "Privacy was set to "+string(parsed))

		if b.OfficeKeepsPrivate() {
			parsed = llm.ModePrivate
		}

		b.SetMode(parsed)

		// Under the same lock, so two changes at once leave the router
		// with the mode the brain and the file have.
		if b.Router != nil {
			b.Router.UseMode(parsed)
		}
	}

	now := b.Mode()
	b.mu.Unlock()

	// Nothing changes when it cannot be written down (1.6.0): before, the
	// mode moved for this run and the file kept the old one.
	if err != nil {
		return now, fmt.Errorf("privacy could not be saved, so it is unchanged: %w", err)
	}

	b.Log.Info("privacy changed", "what may leave this machine", parsed,
		"what it may do here", b.Freedom())

	return parsed, nil
}

/*
 * Freedom is how much the brain may do on this machine without asking.
 *
 * Read from the configuration on every call rather than held, so that changing
 * it takes effect in the next thing the brain does rather than at the next
 * launch — which is the bug privacy had, and it was not obvious then either:
 * the file changed, the program did not, and the person watching concluded the
 * setting was broken.
 *
 * Anything unrecognised is the careful one. A typo in a permission setting
 * must not be read as more permission.
 */
func (b *Brain) Freedom() permits.Freedom {
	b.mu.Lock()
	f := permits.Freedom(strings.TrimSpace(strings.ToLower(b.Cfg.Asking())))
	b.mu.Unlock()

	if !permits.Known(f) {
		return permits.AskEveryTime
	}

	return f
}

/*
 * Unbounded is whether every limit is lifted: freedom set to everything and
 * nothing confined (ADR 0007). The default, as its owner asked. Read from the
 * live settings on every call, like Freedom.
 */
func (b *Brain) Unbounded() bool {
	b.mu.Lock()
	confined := b.Cfg.Confine
	b.mu.Unlock()

	return !confined && b.Freedom() == permits.Everything
}

/*
 * UseFreedom changes how much the brain may do, and says what that means.
 *
 * Set from the Permissions panel only, never from a conversation — the same
 * rule privacy has, and for a stronger reason. A model that can widen its own
 * permissions by being asked to has no permissions: anything that can talk to
 * it, including a web page it was told to read, can ask.
 */
func (b *Brain) UseFreedom(level string) (permits.Freedom, error) {
	return b.useFreedom(level, true)
}

/*
 * UseFreedomNoWider is UseFreedom for a caller that may only make it ask
 * more (a device elsewhere; ADR 0009, decision 10): a level that asks less
 * than the one in use, read under the lock the change is made under, is
 * refused with ErrWidensFreedom and nothing is changed. The same level
 * sent back changes nothing and is not refused.
 */
func (b *Brain) UseFreedomNoWider(level string) (permits.Freedom, error) {
	return b.useFreedom(level, false)
}

func (b *Brain) useFreedom(level string, mayWiden bool) (permits.Freedom, error) {
	f := permits.Freedom(strings.TrimSpace(strings.ToLower(level)))

	if !permits.Known(f) {
		return b.Freedom(), fmt.Errorf(
			"%q is not something I understand. It is ask, granted, important, or everything", level)
	}

	/*
	 * How much it may do, and nothing about what leaves.
	 *
	 * This used to write privacy as well, from the same value: saying "do
	 * what you like on this machine" also said "and send what you like off
	 * it", which is the one trade the permission model exists to refuse.
	 * Privacy is changed in the privacy panel, by somebody who meant to
	 * change privacy.
	 */
	/*
	 * Written as its person's choice, so no later change of default moves
	 * it (ADR 0009), and the notice of the upgrade is over: they have seen
	 * the setting it was about.
	 */
	cfg, err := b.ChangeConfigChecked(func(cfg *config.Config) error {
		if !mayWiden && permits.AsksLess(f, permits.Freedom(cfg.Freedom)) {
			return ErrWidensFreedom
		}

		cfg.Freedom = string(f)
		cfg.FreedomChosen = true
		cfg.AskingChanged = false

		return nil
	})
	if errors.Is(err, ErrWidensFreedom) {
		return b.Freedom(), err
	}

	if err != nil {
		return b.Freedom(), fmt.Errorf("could not write it down: %w", err)
	}

	/*
	 * And what may leave this machine follows it, at once.
	 *
	 * The router is left alone: which models may be used is privacy's
	 * question, and this one did not ask it.
	 */
	b.Log.Info("freedom changed", "level", f,
		"what may leave this machine", cfg.Privacy, "unchanged by this", true)

	return f, nil
}

/*
 * AskingNoticeSeen ends the one-time notice that an upgrade moved this brain
 * from acting freely to asking (ADR 0009). Nothing else changes: the
 * setting stays as it is, and is still not counted as chosen.
 */
func (b *Brain) AskingNoticeSeen() error {
	_, err := b.ChangeConfig(func(cfg *config.Config) { cfg.AskingChanged = false })

	return err
}

/*
 * AskingChanged is whether that notice is said now: owed, and how much it
 * asks not decided by BRAIN_FREEDOM in the environment, under which nothing
 * changed for this run. Still owed (and saved so) for a run without it.
 */
func (b *Brain) AskingChanged() bool {
	return b.Settings().AskingChanged && os.Getenv("BRAIN_FREEDOM") == ""
}

/*
 * providersFor is which model providers exist, given the keys.
 *
 * Its own function because it is now needed twice: once when the brain is
 * built, and again when somebody types a key into the Models page. It used to
 * happen only in New, so a key entered into a running program did nothing at
 * all until the next launch — the same shape of bug privacy had, and it
 * presents identically: the setting saves, the page says so, nothing works.
 *
 * A provider with no key is not registered. Registering one anyway would show
 * it in the interface and fail the moment it was chosen.
 */
func providersFor(cfg config.Config, ollama llm.Provider) []llm.Provider {
	providers := []llm.Provider{ollama}

	/*
	 * One pass over the list of companies, rather than a branch each.
	 *
	 * This used to name three of them by hand, which is the reason there were
	 * three: a fourth meant editing here as well as the settings file, the
	 * setup picker and the key check, and whoever added the third had already
	 * missed one of those. Now a company exists in llm.Services or it does not
	 * exist at all.
	 */
	for _, svc := range llm.Services() {
		key := cfg.ProviderKeys[svc.ID]

		// A company with no key is not registered. Registering one anyway
		// would show it in the interface and fail the moment it was chosen.
		if svc.NeedsKey && key == "" {
			continue
		}

		model := cfg.ProviderModels[svc.ID]
		if model == "" {
			model = svc.Model
		}

		if svc.Native {
			providers = append(providers, llm.NewAnthropic(key, model))

			continue
		}

		base := svc.BaseURL

		// The custom entry carries no address of its own — it is whatever
		// somebody typed, and without one there is nothing to talk to.
		if given := cfg.ProviderURLs[svc.ID]; given != "" {
			base = given
		}

		if base == "" {
			continue
		}

		providers = append(providers, &llm.OpenAICompatible{
			ProviderName: svc.ID,
			BaseURL:      base,
			APIKey:       key,
			Model:        model,
		})
	}

	return providers
}

/*
 * ReloadProviders rebuilds the router from the current keys.
 *
 * Called when somebody connects or disconnects a provider, so it takes effect
 * in the next thing the brain does rather than at the next launch. The privacy
 * mode is carried across rather than re-read: connecting a model is not a
 * privacy decision and must not quietly become one.
 */
func (b *Brain) ReloadProviders() {
	b.mu.Lock()
	cfg := b.Cfg
	b.mu.Unlock()

	// The memory's own model, whatever the settings have come to name
	// (memoryembedder.go): only working every vector out again changes it.
	ollama := llm.NewOllama(cfg.OllamaURL, cfg.OllamaModel, memoryModel(b.DB, cfg.EmbedModel, b.Log))

	router := llm.NewRouter(b.Router.Mode(), cfg.DefaultProvider, providersFor(cfg, ollama)...)

	b.mu.Lock()
	b.ollama = ollama
	b.Router = router
	b.mu.Unlock()

	b.Log.Info("providers rebuilt", "count", len(providersFor(cfg, ollama)))
}

/*
 * ReloadHome rebuilds the connection to the house from the current settings.
 *
 * The same reason as ReloadProviders: the tools hold a client built at startup,
 * so an address typed into a running program changed the file and nothing
 * else. Three settings in this program have had that bug now — privacy, the
 * model keys, and this — which is enough for it to be the first thing to check
 * whenever a setting appears not to work.
 */
func (b *Brain) ReloadHome() {
	b.mu.Lock()
	cfg := b.Cfg
	b.mu.Unlock()

	home := smarthome.New(cfg.HomeAssistantURL, cfg.HomeAssistantToken)

	for _, t := range b.Agent.Registry.All() {
		switch tool := t.(type) {
		case *tools.ListDevices:
			tool.Home = home

		case *tools.SetDevice:
			tool.Home = home
		}
	}

	b.Log.Info("home connection rebuilt", "configured", home.Configured())
}

/*
 * What is kept in a conversation in place of an answer that never came, so
 * the question is not left hanging when the conversation is read again.
 * They are the program's words, not an answer: the page shows them without
 * what an answer gets (console.js, notAnAnswer).
 */
const (
	NoteTurnLost    = "That turn did not finish: the answer was lost before it could be written. Ask again."
	NoteTurnStopped = "You stopped that one, so there is no answer to it."
)

// latch runs something once, until it is told to run it again. It holds its
// lock while it runs, so what was worked out is read whole (rolesSeen).
type latch struct {
	mu   sync.Mutex
	done bool
}

func (l *latch) Do(work func()) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.done {
		l.done = true
		work()
	}
}

func (l *latch) Forget() {
	l.mu.Lock()
	l.done = false
	l.mu.Unlock()
}

// rolesSeen is the roles as they were last worked out.
func (b *Brain) rolesSeen() llm.Sizes {
	b.rolesOnce.mu.Lock()
	defer b.rolesOnce.mu.Unlock()

	return b.roles
}
