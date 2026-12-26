// Package config holds the brain's settings.
//
// Settings come from a plain key=value file in the data root, overridden by the
// environment. The file lives with the data rather than with the program
// because it describes this brain — its name, its owner, its privacy setting —
// and that belongs to the disk that can be carried to another machine, not to
// the binary that happens to be running today.
package config

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/profiles"
	"pn-scripts-assistant/internal/brain/quiethours"
	"pn-scripts-assistant/internal/brain/vault"
	"pn-scripts-assistant/internal/modeldefaults"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// Config is everything the brain needs to know about itself.
type Config struct {
	// Identity.
	Name  string
	Owner string

	// Privacy, as the raw configured string; parsing belongs to the llm package
	// so the strict-fallback rule lives in one place.
	Privacy string

	/*
	 * Freedom is how much the brain may do on this machine without asking.
	 *
	 * Deliberately not part of Privacy, which is a different question with a
	 * different answer. Privacy is what may leave the machine; this is what
	 * may be done on it. Tangling them meant the only way to let the brain do
	 * more was to let more leave, which is a trade nobody would choose if it
	 * were written down that plainly.
	 *
	 * "ask" | "granted" | "important" | "everything", see the permits
	 * package. A new brain starts on "granted" (ADR 0009).
	 */
	Freedom string

	/*
	 * FreedomChosen is whether its person chose Freedom themselves, in setup
	 * or under Permissions, rather than having the default it shipped with.
	 *
	 * Written so that a later change of default can tell the two apart: a
	 * choice is never moved, a default may be (ADR 0009).
	 */
	FreedomChosen bool

	/*
	 * AskingChanged is a notice still owed: an upgrade moved this brain from
	 * the old default ("everything", nothing asked) to asking, and its person
	 * has not yet been told in the window. Cleared when they have.
	 */
	AskingChanged bool

	/*
	 * Confine is whether the limits that narrow an "everything" freedom are
	 * kept: project work held to its own folders, a hire held to its written
	 * tool list, an integration offered only to the agents it was granted to,
	 * credential files refused, the always-asked approvals (installing,
	 * sending mail, a permanent hire, switching an integration on) and Claude
	 * Code and Codex run inside their own sandboxes.
	 *
	 * Off, and off is its owner's decision (ADR 0007): on his machine
	 * everything is allowed and every action is still recorded. Setting it
	 * to on restores every one of those limits exactly as ADR 0004 and 0005
	 * described them; the code paths were kept for that.
	 */
	Confine bool

	/*
	 * Opened is true when this file was written by a version that knows about
	 * ADR 0007, so a file without it is upgraded once and then left to say
	 * whatever its owner sets afterwards.
	 */
	Opened bool

	/*
	 * SetupDone records that somebody has been through setup.
	 *
	 * Separate from New, which only means a settings file existed. Setup is
	 * for starting and for repairing, and it must not reappear on an ordinary
	 * launch — a program that opens its installer every day has not finished
	 * installing. Once this is set, setup happens only when it is asked for:
	 * the button under System, or "pn-scripts-assistant setup".
	 *
	 * Kept as a setting rather than as the mere existence of a file, because a
	 * settings file gets written by the naming card, by the privacy dropdown,
	 * by anything at all — and "has a config" is not the same claim as
	 * "somebody has seen the choices".
	 */
	SetupDone bool

	/*
	 * DownloadPressed is what the person pressed "Download" for and has not
	 * all arrived yet, by name (Ollama, or a model). A start of the program
	 * goes on with these and with nothing else: a download nobody pressed
	 * for is never begun (26.12.2026). Emptied when it is done, and when it
	 * is paused.
	 */
	DownloadPressed []string

	/*
	 * ModelLater is set by "Continue without downloading" in setup: the
	 * program then opens with no model, says so, and does not open setup
	 * again by itself. Cleared once what was missing is here.
	 */
	ModelLater bool

	/*
	 * LookOnline is whether the program may look things up about itself.
	 *
	 * Separate from Privacy, and the separation is the whole point. Privacy is
	 * about where *your* words go — whether a conversation reaches somebody
	 * else's model. This is about whether the program may ask a public server
	 * a question that contains nothing of yours: is there a newer version,
	 * what models exist, what does this Godot class do.
	 *
	 * They were one setting, so keeping your conversation on this machine also
	 * meant never being told an update existed and never seeing the list of
	 * models you could install. Those are not the same decision and nobody
	 * would make the second one on purpose.
	 *
	 * On by default, because it sends nothing about anybody. Off is for a
	 * machine that must not talk to the internet at all, which is a real
	 * requirement and a different one from privacy.
	 */
	LookOnline bool

	/*
	 * UpdateNotice is whether the program looks, once a day, for a newer
	 * version of itself and says so. One request to the public releases page,
	 * carrying nothing about anybody; off means it only looks when asked
	 * ("Check again" on the Updates page). Inside LookOnline: with that off,
	 * nothing is looked up at all.
	 */
	UpdateNotice bool

	/*
	 * TurnedOff is what this machine has and its owner would rather it did
	 * not use.
	 *
	 * Empty, and empty is the whole design. What exists is available; this is
	 * how somebody takes one thing away again, by id — "docker", "unity",
	 * "service:openai" — rather than by having to switch on each of the
	 * eighty things they already have. A list of exceptions is short and
	 * readable; a list of permissions is neither.
	 */
	TurnedOff []string

	/*
	 * Extras are the groups of tools switched on, by id (see tools.Extras).
	 *
	 * The opposite of TurnedOff, and for the opposite reason: these are the
	 * things most people never need, or that reach furthest (clicking and
	 * typing on the screen, a browser signed in as its owner, root), so
	 * they are off until asked for. Empty on a new installation. A brain
	 * that had already used a group before 1.5.0 has it switched on at the
	 * first start, so an upgrade takes nothing away.
	 */
	Extras []string

	/*
	 * ExtrasOff are the groups of tools switched off by hand (1.6.0).
	 *
	 * Needed once profiles switch groups on: a person who switched a group
	 * off says it stays off, whatever a profile they chose would give. Never
	 * holds a group that is in Extras (brain.SetExtra keeps them apart).
	 */
	ExtrasOff []string

	/*
	 * Profiles are what the assistant is used for, by key (see package
	 * profiles), several at once; "all" is every one. Each offers its skills
	 * first and switches on its groups of tools, as a switch by hand would.
	 * ProfilesChosen is whether the person has answered the question at
	 * all, "later" included: the first-run choice is shown until then.
	 */
	Profiles       []string
	ProfilesChosen bool

	/*
	 * FirstRunFrom is the step of the program's first-run guide (2, a
	 * first task, or 3, a phone) that the setup window left it at: setup
	 * asks step 1 itself, while the assistant is being prepared (73CM,
	 * FirstRun). 0 once the guide is finished or was never started there.
	 */
	FirstRunFrom int

	/*
	 * ProfileToHosted is whether what you have written about yourself may go
	 * to a paid service.
	 *
	 * Off for a new brain since 1.6.0 (ADR 0011); ADR 0007 had it on, with
	 * privacy open, and a brain from then keeps what it had. The profile is
	 * the most personal thing in the program (what you do, who you work for,
	 * how you want things handled), and unlike a typed message it would be
	 * sent again with every single turn, whether or not the question had
	 * anything to do with it.
	 *
	 * It is a separate decision from Privacy rather than a consequence of it.
	 * Opening privacy is agreeing that this conversation may be answered
	 * elsewhere; it is not agreeing that a standing description of your
	 * business is attached to all of them. The local model is given it in
	 * every mode, because nothing leaves the machine.
	 */
	ProfileToHosted bool

	/*
	 * PicturesURL is an image server running on this machine.
	 *
	 * The shape Automatic1111 made and everything since has copied — SD.Next,
	 * Forge, and most of what people actually install. Not ComfyUI's graph
	 * API, which wants a whole workflow document per request: that is a thing
	 * somebody builds, not a thing a program can reasonably compose.
	 */
	PicturesURL string

	/*
	 * Reach is how far this assistant answers: "here" or "network".
	 *
	 * Here is the default and was the only possibility until now: the listener
	 * refuses to bind anywhere but loopback, and a connection is therefore a
	 * proof that it came from this computer. Network binds the local network
	 * and requires every request from elsewhere to carry a token given in
	 * person, over TLS.
	 *
	 * Its own setting rather than a consequence of anything else, because it
	 * is the single change in this program that cannot be undone by changing
	 * it back: anything that reached the machine while it was open stays
	 * reached. It should take a deliberate act, and be visible afterwards.
	 */
	Reach string

	// PictureModel is which model a paid service should use. Empty means its
	// default, which is the right answer until somebody has a reason.
	PictureModel string

	// Models.
	DefaultProvider string

	/*
	 * A key, a model and an address for every company there is.
	 *
	 * Three of them used to have a named field each, which is why there were
	 * three: adding a fourth meant a field, a line in Load, a line in the
	 * text written back out, and a branch in the router. Keyed by the id in
	 * llm.Services instead, so a company added to that list is a company this
	 * can hold a key for.
	 *
	 * The three original fields stay beside this and are filled from the same
	 * settings, because plenty of code reads them by name and a settings file
	 * written last month still spells them that way.
	 */
	ProviderKeys   map[string]string
	ProviderModels map[string]string
	ProviderURLs   map[string]string
	OllamaURL      string
	// New is true when there was no settings file to read: nobody has set this
	// brain up yet. The interface uses it to ask for a name once, rather than
	// silently calling itself whatever the default happens to be.
	New bool

	// WakeWord is what has to be said before the brain answers, or empty for
	// it to answer anything it hears.
	//
	// A comma-separated list, because a microphone writes a name down
	// differently from one sentence to the next and the fix is to add what it
	// actually wrote.
	WakeWord string

	// SkillFolders is extra folders of agent skills (each skill a folder
	// with a SKILL.md) to learn as playbooks, beside ~/.claude/skills, in
	// the operating system's path-list form. Relative ones are taken from
	// the brain's own folder, so the list travels with it.
	SkillFolders string

	/*
	 * CancelRoom routes everything this machine plays through the echo
	 * canceller, so the microphone stops hearing it.
	 *
	 * The canceller subtracts what was played into its own sink, which is the
	 * brain's own voice and nothing else — a browser playing music goes
	 * straight to the speakers, and the microphone hears every note of it
	 * mixed with whoever is talking. What comes back from the recogniser is a
	 * confident blend of the two, and telling one voice from another cannot
	 * help, because the recording genuinely contains both.
	 *
	 * Off unless asked for: it changes where every program on this machine
	 * sends its sound, which is not a thing to do to somebody quietly.
	 */
	CancelRoom bool

	/*
	 * KeepQuiet turns the rest of this machine's sound down while it talks.
	 *
	 * The other half of the same complaint, and a different problem from
	 * CancelRoom despite sounding like the same one. The canceller is about
	 * what the microphone hears; this is about what a person in the room
	 * hears. With the canceller on, music no longer confuses the recogniser
	 * and is still exactly as loud over the answer.
	 *
	 * Lowered, never paused: something that quietly stops somebody's film
	 * every time it says a word is worse than something that talks over it.
	 */
	KeepQuiet bool

	/*
	 * VoiceLoudness is how loud its own voice is, and only its own.
	 *
	 * Every other program on this machine has a volume and this one did not,
	 * so the only way to make the assistant quieter was to turn the speakers
	 * down and lose the music with it.
	 *
	 * Between 0.2 and 1.0. Below a fifth it can be heard talking and not
	 * understood, which is worse than silence.
	 */
	VoiceLoudness float64

	/*
	 * OnlyMe makes the brain answer one voice and ignore every other.
	 *
	 * The name tells being spoken to from being in a room; it cannot tell who
	 * is speaking. A television says the name as readily as a person does, and
	 * so does somebody else in the house. This is the setting that asks the
	 * other question — is this the person I work for — and it needs a
	 * voiceprint to have been taught before it means anything.
	 */
	OnlyMe bool

	/*
	 * VoiceMatch is how alike a voice has to be to count as its owner's.
	 *
	 * A setting rather than a constant because it depends on the room and the
	 * microphone. Measured on the machine this was built for, two recordings
	 * of one voice sit between 0.68 and 0.91 and two different voices between
	 * -0.06 and 0.36, so halfway leaves a wide margin either side — but a
	 * noisier room narrows both.
	 */
	VoiceMatch float64

	/*
	 * VoicePace is how fast its own voice speaks, beside the voice's own
	 * pace: 1 is as the voice was made, 0.9 a little slower, 1.2 quicker
	 * (the Settings screen, interface 2.0 step 9). Zero is "never set" and
	 * means 1. Read by speech.SetPace, which keeps it within what is still
	 * understood.
	 */
	VoicePace float64

	// AlwaysName requires the name on every sentence, rather than staying in
	// the conversation for a while after being addressed.
	//
	// On by default, because the room this was written for has a television in
	// it and other people. Staying engaged means the next forty-five seconds of
	// whatever anybody says is the brain's business, and in a room like that it
	// answers the film.
	AlwaysName bool

	OllamaModel string

	/*
	 * ModelChosen records that a person picked the working model themselves.
	 *
	 * Without it there is no way to tell a deliberate choice from the value
	 * this program shipped with, and the two have to be treated differently.
	 * The shipped value was picked against four processor cores and no
	 * graphics card, and it was being used unchanged on every machine — so a
	 * computer with a card ran the model chosen for one without, and the whole
	 * apparatus that works out what the hardware can manage computed an answer
	 * that nothing ever read.
	 *
	 * Set once somebody chooses from the Models page, and never unset. From
	 * that point their choice wins on every machine, which is the point of
	 * having chosen.
	 */
	ModelChosen bool

	/*
	 * AutoModel lets the brain answer small talk with a smaller, quicker model.
	 *
	 * Every answer is computed on this processor, so the size of the model is
	 * the whole of the wait, and a greeting does not need the model that can
	 * edit files. Only recognisably conversational turns are sent to it —
	 * anything that means doing something goes to the usual one.
	 */
	AutoModel bool

	/*
	 * GoalMode is the one consent for working on its own (owner 2026-10-23):
	 * plan, choose experts and models, download models and user-level tools
	 * from trusted sources with checksums, work in a folder of its own per
	 * goal, check and fix its results, report at the end. Only four things
	 * are still asked, every time: a payment or a paid service, sending or
	 * publishing in the owner's name, deleting files outside the goal's
	 * folder, and a change to the whole system. See tools.GoalModeAsks.
	 */
	GoalMode bool

	/*
	 * QuietHours is the window set aside for heavy work, "22:00-07:00", or
	 * empty for none. Outside it, work on a paid allowance that is being
	 * spent faster than it renews is held until the window opens and can be
	 * started at once with a yes. See the quiethours package.
	 */
	QuietHours string

	/*
	 * PauseReading holds the reading of documents (the learning from the
	 * places and the passage index) until it is lifted: "Pause" on the
	 * Documents screen. Kept over a restart, so a pause asked for stays.
	 */
	PauseReading bool

	/*
	 * CiteSources numbers what an answer was built from and asks the model
	 * to say which sentence came from where (see the cite package). On by
	 * default: an answer that says where it came from can be checked. Off
	 * saves a few words of prompt per turn; the list of what was read is
	 * still kept and shown either way.
	 */
	CiteSources bool

	/*
	 * MailMorning is a summary of new mail once a day, in the conversation:
	 * what needs a reply, what looks suspicious, what drafts wait. Off by
	 * default, because it means reading the mailbox — and connecting to the
	 * mail server — without being asked each time.
	 */
	MailMorning bool

	/*
	 * AlwaysSpeak reads every answer aloud, however the question arrived.
	 *
	 * Answers were spoken only for turns that came in by voice, so a question
	 * typed into the box was answered in silence — which is reasonable for a
	 * chat window and wrong for this, where the point of the thing is that you
	 * can be doing something else while it works. On a machine where an answer
	 * takes a minute, having to come back and look is most of the cost.
	 *
	 * The answer is not reshaped for it. A spoken turn asks the model for a
	 * couple of sentences because nobody wants a page read at them; a typed
	 * one that is also read aloud should still be the full written answer,
	 * because it is on the screen as well.
	 */
	AlwaysSpeak bool

	/*
	 * AlwaysListen opens the microphone whenever the window is open.
	 *
	 * On, because somebody who has a microphone and a voice installed usually
	 * wants to talk to it, and switching that on every time is a tax on the
	 * thing they came for. But it was on with no way to say otherwise, which
	 * is a different thing from a default: the Stop button worked until the
	 * page was reloaded and then the microphone was open again.
	 *
	 * It costs more than it looks. Listening is not idle — it is voice
	 * detection and then transcription of whatever the room said, on the same
	 * processor the answers are worked out on, and it holds the microphone so
	 * that nothing else on the machine can have it.
	 */
	AlwaysListen bool

	// FastModel is the small one, or empty to pick whichever is installed.
	FastModel      string
	EmbedModel     string
	AnthropicKey   string
	AnthropicModel string

	/*
	 * AnthropicKeyTyped is the fingerprint (KeyPrint) of the Anthropic key
	 * its person typed into the assistant, written beside it as
	 * ANTHROPIC_KEY_TYPED. Only such a key is ever given to "ask Claude":
	 * see ChosenAnthropicKey. anthropicInFile is the key the settings file
	 * itself holds, which the environment may override for the model
	 * provider but never for that.
	 */
	AnthropicKeyTyped string
	anthropicInFile   string

	/*
	 * fromFile is what the settings file itself holds for every secret and
	 * for the other companies' models and addresses, by setting name: what
	 * Save writes back when the value in use only came from the environment
	 * (see toWrite). Replaced, never changed in place, because a Config is
	 * copied by value and the copies share the map.
	 */
	fromFile map[string]string

	/*
	 * The other paid providers, which all speak the OpenAI chat API.
	 *
	 * Kept as separate keys rather than one "API key" because they are
	 * separate decisions: privacy is judged by which company a request goes
	 * to, and somebody who agreed to send conversation to OpenAI has not
	 * thereby agreed to OpenRouter — where the request may be served by any of
	 * the companies behind it.
	 */
	OpenAIKey   string
	OpenAIModel string

	OpenRouterKey   string
	OpenRouterModel string

	/*
	 * Voice is which installed voice reads answers aloud, by id.
	 *
	 * "robot" is not a voice file: it is the clearest neural voice on the
	 * machine, spoken with its expression turned down and its pace held even
	 * — see speech/machinevoice.go. A machine that is understood first time
	 * is the whole of what this setting is for, and the flat delivery is what
	 * makes it a machine rather than anything done to the audio afterwards.
	 *
	 * Empty means whichever the machine offers first.
	 */
	Voice string

	// Language is the spoken language, as an ISO code such as bg or en.
	//
	// Worth setting rather than left to detection: told nothing, whisper may
	// translate rather than transcribe, so Bulgarian speech comes back as
	// English prose — right words, wrong language, and no error to explain it.
	Language string

	/*
	 * The owner's mailbox.
	 *
	 * Filled in by the person who owns it, in Settings, and never by the
	 * assistant. MailPassword should be an app password rather than the
	 * account's own — every provider worth using issues them, they can be
	 * revoked on their own, and they cannot be used to take the account over.
	 */
	MailHost string
	MailPort int

	/*
	 * The owner's online calendar: its CalDAV address, user and an app
	 * password, typed on the Plan page. Never filled in by the assistant.
	 */
	CalendarURL      string
	CalendarUser     string
	CalendarPassword string

	MailUser     string
	MailPassword string
	MailFrom     string
	SMTPHost     string
	SMTPPort     int

	// Web search. Without a key the brain falls back to scraping DuckDuckGo,
	// which needs no account.
	BraveKey string

	// Smart home. Empty means no smart-home tools are offered at all.
	HomeAssistantURL   string
	HomeAssistantToken string

	// Serving.
	Addr string

	// Recall tuning. The defaults match the system this replaced, so answers do
	// not change character as a result of the port.
	RecallLimit int
	RecallFloor float64
}

/*
 * DefaultWakeWord is what a brain answers to before anybody has said otherwise.
 *
 * A single ordinary word, because that is the one thing transcription reliably
 * gets right. The full name of this program is written down by whisper as
 * "Piembring" one time and "Piendren" the next — never the same way twice, so a
 * list of spellings never converges on it. "Brain" comes back as "Brain".
 */
const DefaultWakeWord = "Assistant"

/*
 * Product is what this software is called; DefaultName is what an assistant is
 * called before its owner has named it.
 *
 * Two different things and they were the same string, which is why "PN Brain"
 * appeared both on the window and as the name somebody was expected to talk
 * to. The product has a name because it is a product; the assistant in
 * somebody's house should be called whatever they call it, and until they say,
 * the honest default is what it is rather than a brand.
 *
 * Named here so there is one place to change them and nothing can drift.
 */
const (
	Product     = "PN Scripts Assistant"
	DefaultName = "Assistant"
)

/*
 * AddrEnv sets the address to serve on for one run, under the program's name.
 *
 * The settings file keeps its BRAIN_ADDR line, and BRAIN_ADDR in the
 * environment still works; this is the name the help and the guides give,
 * because a person types it and it should say what it belongs to.
 */
const AddrEnv = "PN_SCRIPTS_ASSISTANT_ADDR"

// assignInt sets a number from a setting, leaving it alone when unset or
// unreadable — a typo should not silently become port zero.
func assignInt(target *int, text string) {
	if text == "" {
		return
	}

	if n, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
		*target = n
	}
}

// intText writes a number, or nothing at all when it has not been set.
func intText(n int) string {
	if n == 0 {
		return ""
	}

	return strconv.Itoa(n)
}

/*
 * Asking is how much this configuration says the program should ask.
 *
 * Freedom, and nothing else. What may be done here is Freedom; what may leave
 * is Privacy; neither moves the other, here, at load, or in setup. See
 * UseFreedom and UsePrivacy.
 *
 * They were one switch for a while, and when they were split a function was
 * left behind that raised Freedom to match Privacy every time this file was
 * read: research meant at least "granted" and open meant "everything". So
 * somebody who chose "ask every time" with privacy open was back to acting
 * freely after a restart. Nothing reconciles them now. An old file reads as
 * it was written: one that never had BRAIN_FREEDOM takes the default, and one
 * written while they were coupled has two values that already agree.
 */
func (c Config) Asking() string { return c.Freedom }

/*
 * oneLine is the settings with every line break in a value made a space.
 *
 * The file is a key and a value a line, and the last line of a key is the
 * one that is read. A value that carried a line break therefore wrote
 * settings of its own: the name of a thing switched off, sent as
 * "x\nBRAIN_FREEDOM=everything", set the assistant to act freely at its
 * next start, through a post that only switched something off (review of
 * ADR 0009, decision 11). Every text value, and every one in a list or a
 * table, by its kind, so a setting added later is covered without anybody
 * remembering.
 */
func (c Config) oneLine() Config {
	flat := strings.NewReplacer("\r", " ", "\n", " ")

	v := reflect.ValueOf(&c).Elem()

	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)

		if !field.CanSet() {
			continue
		}

		switch field.Kind() {
		case reflect.String:
			field.SetString(flat.Replace(field.String()))

		case reflect.Slice:
			if field.Type().Elem().Kind() != reflect.String || field.IsNil() {
				continue
			}

			// A new list: the one given is somebody else's too.
			out := reflect.MakeSlice(field.Type(), field.Len(), field.Len())
			for j := 0; j < field.Len(); j++ {
				out.Index(j).SetString(flat.Replace(field.Index(j).String()))
			}

			field.Set(out)

		case reflect.Map:
			if field.Type().Key().Kind() != reflect.String || field.Type().Elem().Kind() != reflect.String || field.IsNil() {
				continue
			}

			out := reflect.MakeMapWithSize(field.Type(), field.Len())
			for _, key := range field.MapKeys() {
				out.SetMapIndex(reflect.ValueOf(flat.Replace(key.String())).Convert(field.Type().Key()),
					reflect.ValueOf(flat.Replace(field.MapIndex(key).String())).Convert(field.Type().Elem()))
			}

			field.Set(out)
		}
	}

	return c
}

// boolText writes a setting the way the file reads it back.
func boolText(on bool) string {
	if on {
		return "1"
	}

	return "0"
}

// FileName is the settings file inside a data root.
const FileName = "brain.conf"

// Default returns settings that work on a machine with Ollama installed and
// nothing else configured.
//
/*
 * Privacy defaults to private (1.6.0, ADR 0011), and nothing is confined
 * (ADR 0007).
 *
 * It was private at first, on the reasoning that a default that leaks is a
 * default somebody ships without reading; ADR 0007 made it open because the
 * one person using the program then asked for that on his own machine. The
 * program is now installed by people who never read this file, so a new
 * brain keeps everything on its computer until its person says otherwise,
 * in setup or in the window. A brain that was here before keeps what its
 * file meant (keptPrivacy).
 */
func Default() Config {
	return Config{
		Name:    DefaultName,
		Owner:   "",
		Privacy: "private",

		// Nothing confined, and the file says so. See Confine and Opened.
		Confine: false,
		Opened:  true,

		// The profile is given to the model on this computer only, until
		// its person switches this on; see ProfileToHosted.
		ProfileToHosted: false,

		/*
		 * Everything it can do, it may do — and everything it does is
		 * written down.
		 *
		 * This started as "ask about everything that changes something", on
		 * the reasoning that a permission is something somebody gives rather
		 * than something they find already given. Its owner asked for the
		 * other default, twice and plainly, and it is his machine and his
		 * assistant: an assistant that stops at every file it writes is one
		 * that gets used for nothing but questions.
		 *
		 * What is not given up is the record. Every action is stored with
		 * what it did and when, whatever the setting — a permission to act
		 * was never a permission to act unaccountably, and the record is what
		 * makes any of it reversible. Nor is the undo, nor the confinement:
		 * work on a project still cannot reach outside it, credential files
		 * are still refused, and nothing leaves this machine that privacy
		 * does not allow.
		 *
		 * Somebody who wants to be asked sets this back to "ask" in the
		 * System tab, and one grant at a time is still the middle setting.
		 *
		 * Changed on 07.12.2026 (ADR 0009): every action with consequences
		 * waits for its person's yes unless they have allowed it, and
		 * sending, installing and deleting are asked every time. The
		 * record and the undo above are unchanged; "everything" is one
		 * choice away under Permissions, and a brain whose person chose it
		 * keeps it.
		 */
		Freedom: "granted",

		// Looking up its own updates and the list of models sends nothing
		// about anybody, so it is on. See LookOnline.
		LookOnline: true,

		// Told when a new version is out, which is the whole of keeping a
		// program up to date for most people. See UpdateNotice.
		UpdateNotice: true,

		DefaultProvider: "ollama",
		OllamaURL:       account.UsualOllama(),
		WakeWord:        DefaultWakeWord,
		AlwaysName:      true,

		/*
		 * Off until somebody turns it on, and a line that leaves room on both
		 * sides when they do.
		 *
		 * Off, because a brain that ignores its owner is worse than one that
		 * occasionally answers the television, and until a voice has been
		 * taught this can only do the first.
		 */
		OnlyMe:     false,
		CancelRoom: false,

		// On by default, unlike the canceller above. This one is gentle and
		// undoes itself; that one moves where every program on the machine
		// sends its sound.
		KeepQuiet:  true,
		VoiceMatch: 0.5,

		/*
		 * The machine voice, by its own name rather than by a file.
		 *
		 * A machine that is understood the first time is what this is for,
		 * and the robot here is the clearest neural voice installed with its
		 * expression turned down and its pace held even — nothing is done to
		 * the audio, so nothing is lost from it. Chosen as the default
		 * because that is what its owner asked for, and because an assistant
		 * that reads a file path aloud should sound like something reading a
		 * file path aloud.
		 *
		 * A name, not a path: which voice file the robot is built from is
		 * decided by what is installed, on the machine, at the time. See
		 * speech.RobotID.
		 */
		Voice: "robot",

		// The models of a new brain come from one table (modeldefaults),
		// which setup and the running program read too. A brain from
		// before keeps its own: see modelsOfBefore.
		OllamaModel: modeldefaults.Unknown().Chat,
		ModelChosen: false,
		AutoModel:   true,
		CiteSources: true,
		AlwaysSpeak: true,
		// Off until somebody turns it on. A program that opens the
		// microphone the first time it is started, on a machine it was
		// installed on minutes ago, has helped itself to something nobody
		// offered it. Setup asks, and the switch is in the panel.
		AlwaysListen:    false,
		EmbedModel:      modeldefaults.Unknown().Embedder,
		AnthropicModel:  "",
		OpenAIKey:       "",
		OpenAIModel:     "",
		OpenRouterKey:   "",
		OpenRouterModel: "",
		// Loopback only. Binding to every interface once exposed this brain's
		// knowledge endpoints to the local network, which is a mistake worth
		// making impossible rather than remembering not to make.
		Addr: "127.0.0.1:8790",

		// Where an image server listens by default, which is where every one
		// of them listens unless somebody moved it.
		PicturesURL: "http://127.0.0.1:7860",

		// Only this computer, until somebody deliberately says otherwise.
		Reach: ReachHere,

		RecallLimit: 12,
		RecallFloor: 0.5,
	}
}

// Load reads the settings for a data root.
func Load(root string) (Config, error) {
	return LoadFrom(filepath.Join(root, FileName))
}

/*
 * LoadFrom reads a settings file by name rather than by the folder holding it.
 *
 * Load assumes the file is called FileName inside a root, which is true of
 * every brain and not true of everything that holds settings — setup is handed
 * an explicit path and had to reconstruct a folder from it to ask a question
 * about its own file. That worked only while the two agreed, silently answered
 * "no key" when they did not, and would have failed in exactly the way that is
 * hardest to notice: a working key reported as absent.
 */
func LoadFrom(path string) (Config, error) {
	cfg := Default()

	if _, err := os.Stat(path); err != nil {
		cfg.New = true

		// No file, in the folder of a brain from before 1.6.0: it was
		// read with the defaults of then (Born).
		if Born(filepath.Dir(path)) != BornNew {
			cfg.Privacy, cfg.ProfileToHosted = "open", true
		}
	}

	values, err := readOpened(path)
	if err != nil {
		return cfg, err
	}

	// Whether an earlier version had already opened this file up, asked
	// before the step below writes its mark: it decides what a missing
	// privacy line meant (keptPrivacy).
	openedBefore := values[OpenedKey] != ""

	/*
	 * A file written before ADR 0007 is opened up once.
	 *
	 * Its freedom and confinement lines were written while the defaults
	 * were the strict ones. The file itself is rewritten, in place and line
	 * by line, so nothing else in it moves and no value from the
	 * environment is written into it. After that the marker is there and
	 * whatever is set is left alone. What may leave the computer is not
	 * part of this any more (ADR 0011): see openedValues.
	 */
	if !cfg.New && values[OpenedKey] == "" {
		opening := map[string]string{}

		for k, v := range openedValues {
			opening[k] = v
		}

		/*
		 * A file without the mark, in a brain that a release which opened
		 * files up is known to have run (Born): those releases could not
		 * write to it (a folder nothing may write to) and read it as
		 * opened at every start, privacy included. It goes on meaning
		 * that, written in the same rewrite as the marks.
		 */
		if Born(filepath.Dir(path)) == BornBeforeOpened {
			openedBefore = true

			for k, v := range keptPrivacy(values, true) {
				opening[k] = v
			}
		}

		if err := rewriteLines(path, opening, openedComment); err == nil {
			// Read through readOpened like the first time: on the first
			// start the file has just been sealed, and a plain read here
			// handed the program ciphertext as the owner's name.
			if again, err := readOpened(path); err == nil {
				values = again
			}
		} else {
			// A read-only file still reads as opened; it is simply not
			// written down until the next save.
			for k, v := range opening {
				values[k] = v
			}
		}
	}

	/*
	 * And a file written before asking became the default is moved to it
	 * once (ADR 0009), after the step above so a file from before ADR 0007
	 * is judged as what that made of it.
	 *
	 * Only the file's own value is weighed, never the environment's. A
	 * freedom of "ask" or "granted" was chosen by somebody, because nothing
	 * ever wrote either by default since ADR 0007: it is kept and marked as
	 * chosen. "everything", or nothing at all, is what every brain got
	 * whether or not anybody chose it, and there is no record that tells
	 * the two apart; it is moved to asking, and the window says so once,
	 * with the way back.
	 */
	if !cfg.New {
		if _, marked := values[FreedomChosenKey]; !marked {
			change := askingValues(values["BRAIN_FREEDOM"])

			if err := rewriteLines(path, change, "# Asking by default since 1.6.0 (ADR 0009)."); err == nil {
				if again, err := readOpened(path); err == nil {
					values = again
				}
			} else {
				for k, v := range change {
					values[k] = v
				}
			}
		}
	}

	/*
	 * And a file written before private became the default keeps what it
	 * meant (ADR 0011). Nothing is moved here, in either direction: what the
	 * file says stays, and what it left unsaid is written down as the
	 * default it was read with until now. Only the file's own lines are
	 * weighed, never the environment's.
	 */
	if !cfg.New {
		if _, marked := values[PrivateByDefaultKey]; !marked {
			change := keptPrivacy(values, openedBefore)

			if err := rewriteLines(path, change, "# What may leave this computer, kept as it was before 1.6.0 (ADR 0011)."); err == nil {
				if again, err := readOpened(path); err == nil {
					values = again
				}
			} else {
				for k, v := range change {
					values[k] = v
				}
			}
		}
	}

	// Environment wins over the file, so a one-off run can override without
	// editing anything.
	get := func(key string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}

		return values[key]
	}

	// lookup is get, telling an empty value written in the file ("none")
	// from a value never written.
	lookup := func(key string) (string, bool) {
		if v := os.Getenv(key); v != "" {
			return v, true
		}

		v, set := values[key]

		return v, set
	}

	assign := func(dst *string, key string) {
		if v := get(key); v != "" {
			*dst = v
		}
	}

	assign(&cfg.Name, "BRAIN_NAME")
	assign(&cfg.Owner, "BRAIN_OWNER")
	assign(&cfg.Privacy, "BRAIN_PRIVACY")
	assign(&cfg.Freedom, "BRAIN_FREEDOM")

	if v := get("BRAIN_CONFINE"); v != "" {
		cfg.Confine = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	cfg.Opened = cfg.New || values[OpenedKey] != ""
	cfg.FreedomChosen = values[FreedomChosenKey] == "1"

	// As the file says, so a save keeps it; whether it is said this run is
	// the brain's question (Brain.AskingChanged).
	cfg.AskingChanged = values[AskingChangedKey] == "1"

	if v := get("BRAIN_LOOK_ONLINE"); v != "" {
		cfg.LookOnline = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	if v := get("BRAIN_UPDATE_NOTICE"); v != "" {
		cfg.UpdateNotice = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	if v := get("BRAIN_REACH"); v != "" {
		cfg.Reach = strings.ToLower(strings.TrimSpace(v))
	}

	if v := get("PICTURES_URL"); v != "" {
		cfg.PicturesURL = v
	}

	if v := get("PICTURE_MODEL"); v != "" {
		cfg.PictureModel = v
	}

	if v := get("BRAIN_PROFILE_TO_HOSTED"); v != "" {
		cfg.ProfileToHosted = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	if v := get("BRAIN_SETUP_DONE"); v != "" {
		cfg.SetupDone = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}
	assign(&cfg.DefaultProvider, "LLM_DEFAULT_PROVIDER")
	assign(&cfg.OllamaURL, "OLLAMA_BASE_URL")
	assign(&cfg.WakeWord, "BRAIN_WAKE_WORD")
	assign(&cfg.SkillFolders, "BRAIN_SKILL_FOLDERS")
	assign(&cfg.FastModel, "OLLAMA_FAST_MODEL")

	if v := get("BRAIN_ALWAYS_SPEAK"); v != "" {
		cfg.AlwaysSpeak = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	/*
	 * What its owner has switched off, as one line.
	 *
	 * Commas because this is a file people open and read: a list of two or
	 * three ids belongs on one line, and a format that needs explaining
	 * belongs in a format nobody has to open.
	 */
	if v := get("BRAIN_TURNED_OFF"); v != "" {
		cfg.TurnedOff = nil

		for _, id := range strings.Split(v, ",") {
			if id = strings.TrimSpace(id); id != "" {
				cfg.TurnedOff = append(cfg.TurnedOff, id)
			}
		}
	}

	if v := get("BRAIN_EXTRAS"); v != "" {
		cfg.Extras = nil

		for _, id := range strings.Split(v, ",") {
			if id = strings.ToLower(strings.TrimSpace(id)); id != "" {
				cfg.Extras = append(cfg.Extras, id)
			}
		}
	}

	if v, set := lookup("BRAIN_EXTRAS_OFF"); set {
		cfg.ExtrasOff = nil

		for _, id := range strings.Split(v, ",") {
			if id = strings.ToLower(strings.TrimSpace(id)); id != "" {
				cfg.ExtrasOff = append(cfg.ExtrasOff, id)
			}
		}
	}

	/*
	 * Profiles (1.6.0). A settings file written by hand, or before the list,
	 * may name one profile under BRAIN_PROFILE or use an older word for it
	 * ("everything", "programmer"): profiles.Normalise reads each as what it
	 * means now. The list wins where a file has both.
	 */
	if v, set := lookup("BRAIN_PROFILES"); set {
		cfg.Profiles = profiles.Normalise(strings.Split(v, ","))
	} else if v := get("BRAIN_PROFILE"); v != "" {
		cfg.Profiles = profiles.Normalise(strings.Split(v, ","))
		cfg.ProfilesChosen = len(cfg.Profiles) > 0
	}

	cfg.FirstRunFrom = firstRunStep(get("BRAIN_FIRST_RUN_FROM"))
	cfg.DownloadPressed = commaList(get(DownloadPressedKey))
	cfg.ModelLater = get(ModelLaterKey) == "1"

	if v := get("BRAIN_PROFILES_CHOSEN"); v != "" {
		cfg.ProfilesChosen = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	if v := get("BRAIN_ALWAYS_LISTEN"); v != "" {
		cfg.AlwaysListen = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	if v := get("BRAIN_GOAL_MODE"); v != "" {
		cfg.GoalMode = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	// Only a window that means something: a typo must not start holding
	// work at a time nobody chose.
	if w, err := quiethours.Parse(get("BRAIN_QUIET_HOURS")); err == nil {
		cfg.QuietHours = w.String()
	}

	if v := get("BRAIN_PAUSE_READING"); v != "" {
		cfg.PauseReading = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	if v := get("BRAIN_MAIL_MORNING"); v != "" {
		cfg.MailMorning = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	if v := get("BRAIN_CITE_SOURCES"); v != "" {
		cfg.CiteSources = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	if v := get("BRAIN_AUTO_MODEL"); v != "" {
		cfg.AutoModel = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	assign(&cfg.CalendarURL, "CALDAV_URL")
	assign(&cfg.CalendarUser, "CALDAV_USER")
	assign(&cfg.CalendarPassword, "CALDAV_PASSWORD")
	assign(&cfg.MailHost, "MAIL_HOST")
	assign(&cfg.MailUser, "MAIL_USER")
	assign(&cfg.MailPassword, "MAIL_PASSWORD")
	assign(&cfg.MailFrom, "MAIL_FROM")
	assign(&cfg.SMTPHost, "SMTP_HOST")

	assignInt(&cfg.MailPort, get("MAIL_PORT"))
	assignInt(&cfg.SMTPPort, get("SMTP_PORT"))

	if v := get("BRAIN_ONLY_ME"); v != "" {
		cfg.OnlyMe = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	if v := get("BRAIN_CANCEL_ROOM"); v != "" {
		cfg.CancelRoom = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	if v := get("BRAIN_VOICE_MATCH"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n > -1 && n < 1 {
			cfg.VoiceMatch = n
		}
	}

	if v := get("BRAIN_VOICE_PACE"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n >= 0.5 && n <= 2 {
			cfg.VoicePace = n
		}
	}

	if v := get("BRAIN_ALWAYS_NAME"); v != "" {
		cfg.AlwaysName = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}
	assign(&cfg.OllamaModel, "OLLAMA_DEFAULT_MODEL")

	if v := get("OLLAMA_MODEL_CHOSEN"); v != "" {
		cfg.ModelChosen = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}

	assign(&cfg.EmbedModel, "EMBEDDING_MODEL")

	modelsOfBefore(&cfg, filepath.Dir(path), lookup)
	assign(&cfg.AnthropicKey, "ANTHROPIC_API_KEY")
	assign(&cfg.AnthropicModel, "ANTHROPIC_MODEL")
	// From the file only: neither the mark nor the key it marks is taken
	// from the environment.
	cfg.AnthropicKeyTyped = strings.TrimSpace(values[KeyTypedSetting])
	cfg.anthropicInFile = strings.TrimSpace(values["ANTHROPIC_API_KEY"])
	assign(&cfg.OpenAIKey, "OPENAI_API_KEY")
	assign(&cfg.OpenAIModel, "OPENAI_MODEL")
	assign(&cfg.OpenRouterKey, "OPENROUTER_API_KEY")
	assign(&cfg.OpenRouterModel, "OPENROUTER_MODEL")
	/*
	 * And the same three, plus every other company, generically.
	 *
	 * After the named ones, so a settings file holding both spellings resolves
	 * to the same value either way — they read the same setting names.
	 */
	if cfg.ProviderKeys == nil {
		cfg.ProviderKeys = map[string]string{}
		cfg.ProviderModels = map[string]string{}
		cfg.ProviderURLs = map[string]string{}
	}

	for _, svc := range llm.Services() {
		if v := get(llm.KeySetting(svc.ID)); v != "" {
			cfg.ProviderKeys[svc.ID] = v
		}

		if v := get(llm.ModelSetting(svc.ID)); v != "" {
			cfg.ProviderModels[svc.ID] = v
		}

		if v := get(llm.BaseURLSetting(svc.ID)); v != "" {
			cfg.ProviderURLs[svc.ID] = v
		}
	}

	cfg.fromFile = map[string]string{}

	for _, setting := range keptFromFile() {
		if v := values[setting]; v != "" {
			cfg.fromFile[setting] = v
		}
	}

	assign(&cfg.Addr, "BRAIN_ADDR")

	// Under the program's name, which wins: BRAIN_ADDR is from when it was PN
	// Brain and is still read, from the environment and from this file.
	if v := os.Getenv(AddrEnv); v != "" {
		cfg.Addr = v
	}
	assign(&cfg.Voice, "BRAIN_VOICE")
	assign(&cfg.Language, "BRAIN_LANGUAGE")
	assign(&cfg.BraveKey, "BRAVE_SEARCH_KEY")
	assign(&cfg.HomeAssistantURL, "HOME_ASSISTANT_URL")
	assign(&cfg.HomeAssistantToken, "HOME_ASSISTANT_TOKEN")

	if v := get("RECALL_LIMIT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.RecallLimit = n
		}
	}

	if v := get("RECALL_FLOOR"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.RecallFloor = f
		}
	}

	return cfg, nil
}

// Save writes the settings a person is expected to edit.
//
// The API key is written here too, which is why the file is 0600: it is a
// credential sitting on a disk that is designed to be carried around.
func (c Config) Save(root string) error {
	account.Guard(root)

	path := filepath.Join(root, FileName)

	// One line per setting, whatever a value holds (oneLine).
	c = c.oneLine()

	var b strings.Builder

	b.WriteString("# " + Product + " settings. Environment variables override these.\n\n")
	b.WriteString("BRAIN_NAME=" + c.Name + "\n")
	b.WriteString("BRAIN_OWNER=" + c.Owner + "\n\n")
	b.WriteString("# What may leave this machine: private | research | open.\n")
	b.WriteString("# private:  nothing leaves; the model is local and the web is off\n")
	b.WriteString("# research: the web may be used; the model answering stays here\n")
	b.WriteString("# open:     hosted models may answer, and the memory recalled\n")
	b.WriteString("#            for a turn is sent with the conversation\n")
	b.WriteString("# Separate from BRAIN_FREEDOM below; neither changes the other.\n")
	b.WriteString("# private is what a new brain starts with (since 1.6.0).\n")
	b.WriteString("BRAIN_PRIVACY=" + c.Privacy + "\n")
	b.WriteString("# Written by a version whose default is private; leave it here. A\n")
	b.WriteString("# file without it is read once as an older one, where no privacy\n")
	b.WriteString("# line meant open.\n")
	b.WriteString(PrivateByDefaultKey + "=1\n\n")

	b.WriteString("# How much it asks before doing something on this machine.\n")
	b.WriteString("# ask:        asks before anything that changes something\n")
	b.WriteString("# granted:    does what has been allowed, asks about the rest\n")
	b.WriteString("#              (the default)\n")
	b.WriteString("# important:  asks only about what cannot be put back; files it\n")
	b.WriteString("#              writes are kept for undo and written without asking\n")
	b.WriteString("# everything: acts without asking; overwritten files are kept\n")
	b.WriteString("#              for undo\n")
	b.WriteString("# Every action is recorded whatever this says. It decides nothing\n")
	b.WriteString("# about what leaves the machine; BRAIN_PRIVACY above does that.\n")
	b.WriteString("BRAIN_FREEDOM=" + c.Freedom + "\n")
	b.WriteString("# 1 when BRAIN_FREEDOM was chosen by you rather than left as it came\n")
	b.WriteString("# (an upgrade never moves a choice); leave it as it is.\n")
	b.WriteString(FreedomChosenKey + "=" + boolText(c.FreedomChosen) + "\n")
	b.WriteString("# 1 while the window still has to say that an upgrade made it ask.\n")
	b.WriteString(AskingChangedKey + "=" + boolText(c.AskingChanged) + "\n")
	b.WriteString("# Whether \"everything\" is still kept inside the old limits: project\n")
	b.WriteString("# folders, hires' tool lists, integration grants, credential files,\n")
	b.WriteString("# the always-asked approvals and the coding agents' sandboxes.\n")
	b.WriteString("# 0: nothing is confined (the default, ADR 0007); 1: all of it is.\n")
	b.WriteString("BRAIN_CONFINE=" + boolText(c.Confine) + "\n")
	b.WriteString("# Written by a version that opened everything up; leave it here.\n")
	b.WriteString(OpenedKey + "=1\n")
	b.WriteString("# Set once somebody has been through setup. Setup then only\n")
	b.WriteString("# runs when it is asked for, from System or \"pn-scripts-assistant setup\".\n")
	b.WriteString("BRAIN_SETUP_DONE=" + boolText(c.SetupDone) + "\n")
	b.WriteString("# What \"Download\" was pressed for and has not all arrived yet. A start\n")
	b.WriteString("# goes on with these and downloads nothing else. Empty: nothing.\n")
	b.WriteString(DownloadPressedKey + "=" + strings.Join(c.DownloadPressed, ",") + "\n")
	b.WriteString("# 1 after \"Continue without downloading\": it opens without a model.\n")
	b.WriteString(ModelLaterKey + "=" + boolText(c.ModelLater) + "\n")

	b.WriteString("# Whether it may look things up about itself: updates, the\n")
	b.WriteString("# list of models, documentation. Sends nothing about you, and is\n")
	b.WriteString("# a different question from privacy, which is where your words go.\n")
	b.WriteString("BRAIN_LOOK_ONLINE=" + boolText(c.LookOnline) + "\n")
	b.WriteString("# Whether it looks once a day for a newer version of itself and says\n")
	b.WriteString("# so. One request to the public releases page; nothing about you.\n")
	b.WriteString("BRAIN_UPDATE_NOTICE=" + boolText(c.UpdateNotice) + "\n\n")

	b.WriteString("# Whether what you wrote about yourself in profile.md may be sent to a\n")
	b.WriteString("# paid service. Off: it is only ever given to the model on this machine.\n")
	b.WriteString("# Unlike a message you type, it would go with every turn.\n")
	b.WriteString("BRAIN_PROFILE_TO_HOSTED=" + boolText(c.ProfileToHosted) + "\n\n")

	b.WriteString("# How far it answers: here, or network. Network binds the local\n")
	b.WriteString("# network and requires every device to be paired in person, over TLS.\n")
	b.WriteString("BRAIN_REACH=" + c.Reach + "\n\n")

	b.WriteString("# An image server running on this machine, for making pictures without\n")
	b.WriteString("# anything leaving it. Automatic1111, SD.Next or Forge all speak this.\n")
	b.WriteString("PICTURES_URL=" + c.PicturesURL + "\n\n")
	b.WriteString("# A word that must be said before it answers. Empty means it answers\n")
	b.WriteString("# anything it hears, which is the default: requiring a name means\n")
	b.WriteString("# transcription has to get that name right before anything can match.\n")
	b.WriteString("BRAIN_WAKE_WORD=" + c.WakeWord + "\n")
	b.WriteString("# More folders of agent skills to learn as playbooks, beside\n")
	b.WriteString("# ~/.claude/skills (separated as in PATH; relative ones are inside\n")
	b.WriteString("# this brain's folder).\n")
	b.WriteString("BRAIN_SKILL_FOLDERS=" + c.SkillFolders + "\n")
	b.WriteString("BRAIN_ALWAYS_NAME=" + boolText(c.AlwaysName) + "\n")
	b.WriteString("# Answer one voice and ignore every other. Needs a voice to have\n")
	b.WriteString("# been taught first, in Privacy.\n")
	b.WriteString("BRAIN_ONLY_ME=" + boolText(c.OnlyMe) + "\n")
	b.WriteString("# Send everything this machine plays through the echo canceller, so\n")
	b.WriteString("# music and videos are subtracted from what the microphone hears.\n")
	b.WriteString("BRAIN_CANCEL_ROOM=" + boolText(c.CancelRoom) + "\n")
	b.WriteString("BRAIN_VOICE_MATCH=" + fmt.Sprintf("%.2f", c.VoiceMatch) + "\n")

	if c.VoicePace > 0 {
		b.WriteString("# How fast its own voice speaks: 1 is the voice's own pace.\n")
		b.WriteString("BRAIN_VOICE_PACE=" + fmt.Sprintf("%.2f", c.VoicePace) + "\n")
	}

	b.WriteString("\n")

	b.WriteString("BRAIN_AUTO_MODEL=" + boolText(c.AutoModel) + "\n")
	b.WriteString("# Works on goals on its own; asks only before paying, sending or publishing\n")
	b.WriteString("# in your name, deleting outside the goal's folder or changing the whole system.\n")
	b.WriteString("BRAIN_GOAL_MODE=" + boolText(c.GoalMode) + "\n")
	b.WriteString("# Hours set aside for heavy work, like 22:00-07:00. Outside them, work on a\n")
	b.WriteString("# paid allowance spent faster than it renews waits, and a yes starts it anyway.\n")
	b.WriteString("BRAIN_QUIET_HOURS=" + c.QuietHours + "\n")
	b.WriteString("# Reading documents paused from the Documents screen.\n")
	b.WriteString("BRAIN_PAUSE_READING=" + boolText(c.PauseReading) + "\n")
	b.WriteString("# Say which sentence of an answer came from which source, by number.\n")
	b.WriteString("BRAIN_CITE_SOURCES=" + boolText(c.CiteSources) + "\n")
	b.WriteString("# A summary of new mail in the conversation once a morning.\n")
	b.WriteString("BRAIN_MAIL_MORNING=" + boolText(c.MailMorning) + "\n")
	b.WriteString("BRAIN_ALWAYS_SPEAK=" + boolText(c.AlwaysSpeak) + "\n")
	b.WriteString("BRAIN_ALWAYS_LISTEN=" + boolText(c.AlwaysListen) + "\n")
	b.WriteString("BRAIN_TURNED_OFF=" + strings.Join(c.TurnedOff, ",") + "\n")
	b.WriteString("# Groups of tools switched on on the System page, under More tools. Empty: none.\n")
	b.WriteString("BRAIN_EXTRAS=" + strings.Join(c.Extras, ",") + "\n")
	b.WriteString("# Groups switched off by hand: they stay off whatever a profile gives.\n")
	b.WriteString("BRAIN_EXTRAS_OFF=" + strings.Join(c.ExtrasOff, ",") + "\n")
	b.WriteString("# What it is used for, several at once (see the Profiles page); all = everything.\n")
	b.WriteString("BRAIN_PROFILES=" + strings.Join(c.Profiles, ",") + "\n")
	b.WriteString("BRAIN_PROFILES_CHOSEN=" + boolText(c.ProfilesChosen) + "\n")
	b.WriteString("# The step of the first-run guide setup left it at (2 or 3); 0 when finished.\n")
	b.WriteString("BRAIN_FIRST_RUN_FROM=" + intText(c.FirstRunFrom) + "\n")
	b.WriteString("OLLAMA_FAST_MODEL=" + c.FastModel + "\n\n")

	b.WriteString("MAIL_HOST=" + c.MailHost + "\n")
	b.WriteString("MAIL_PORT=" + intText(c.MailPort) + "\n")
	b.WriteString("MAIL_USER=" + c.MailUser + "\n")
	b.WriteString("MAIL_PASSWORD=" + c.toWrite("MAIL_PASSWORD", c.MailPassword) + "\n")
	b.WriteString("MAIL_FROM=" + c.MailFrom + "\n")
	b.WriteString("SMTP_HOST=" + c.SMTPHost + "\n")
	b.WriteString("SMTP_PORT=" + intText(c.SMTPPort) + "\n\n")
	b.WriteString("CALDAV_URL=" + c.CalendarURL + "\n")
	b.WriteString("CALDAV_USER=" + c.CalendarUser + "\n")
	b.WriteString("CALDAV_PASSWORD=" + c.toWrite("CALDAV_PASSWORD", c.CalendarPassword) + "\n\n")
	b.WriteString("LLM_DEFAULT_PROVIDER=" + c.DefaultProvider + "\n")
	b.WriteString("OLLAMA_BASE_URL=" + c.OllamaURL + "\n")
	b.WriteString("OLLAMA_DEFAULT_MODEL=" + c.OllamaModel + "\n")
	b.WriteString("OLLAMA_MODEL_CHOSEN=" + boolText(c.ModelChosen) + "\n")
	b.WriteString("EMBEDDING_MODEL=" + c.EmbedModel + "\n")
	b.WriteString("ANTHROPIC_API_KEY=" + c.toWrite("ANTHROPIC_API_KEY", c.AnthropicKey) + "\n")
	b.WriteString("ANTHROPIC_MODEL=" + c.AnthropicModel + "\n")
	b.WriteString(KeyTypedSetting + "=" + c.AnthropicKeyTyped + "\n")
	b.WriteString("OPENAI_API_KEY=" + c.toWrite("OPENAI_API_KEY", c.OpenAIKey) + "\n")
	b.WriteString("OPENAI_MODEL=" + c.OpenAIModel + "\n")
	b.WriteString("OPENROUTER_API_KEY=" + c.toWrite("OPENROUTER_API_KEY", c.OpenRouterKey) + "\n")
	b.WriteString("OPENROUTER_MODEL=" + c.OpenRouterModel + "\n\n")

	// The other companies, only those with something set.
	for _, svc := range llm.Services() {
		if named(svc.ID) {
			continue
		}

		for _, line := range [][2]string{
			{llm.KeySetting(svc.ID), c.ProviderKeys[svc.ID]},
			{llm.ModelSetting(svc.ID), c.ProviderModels[svc.ID]},
			{llm.BaseURLSetting(svc.ID), c.ProviderURLs[svc.ID]},
		} {
			if v := c.toWrite(line[0], line[1]); v != "" {
				b.WriteString(line[0] + "=" + v + "\n")
			}
		}
	}

	b.WriteString("\n")
	b.WriteString("BRAIN_ADDR=" + c.Addr + "\n\n")
	b.WriteString("# Which voice reads answers aloud. Empty means the first available.\n")
	b.WriteString("BRAIN_VOICE=" + c.Voice + "\n\n")
	b.WriteString("# The language you speak, as an ISO code (bg, en, de...). Empty lets\n")
	b.WriteString("# whisper guess, which sometimes translates instead of transcribing.\n")
	b.WriteString("BRAIN_LANGUAGE=" + c.Language + "\n\n")
	b.WriteString("# Optional: a Brave Search API key. Without one, DuckDuckGo is scraped.\n")
	b.WriteString("BRAVE_SEARCH_KEY=" + c.toWrite("BRAVE_SEARCH_KEY", c.BraveKey) + "\n\n")
	b.WriteString("# Smart home. A long-lived access token from your Home Assistant profile.\n")
	b.WriteString("HOME_ASSISTANT_URL=" + c.HomeAssistantURL + "\n")
	b.WriteString("HOME_ASSISTANT_TOKEN=" + c.toWrite("HOME_ASSISTANT_TOKEN", c.HomeAssistantToken) + "\n")

	// What is personal is sealed when the brain is (ADR 0008).
	out := sealLines(b.String())

	if err := vault.WriteAtomic(path, []byte(out), 0o600); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}

	return nil
}

/*
 * toWrite is what Save writes for a setting kept from the file (see
 * keptFromFile): the value in use, unless that value only came from the
 * environment for this run. Then it is the file's own value, so a one-off
 * override, somebody's shell or another tool's setup is never made
 * permanent and never replaces what its person typed. A value typed into
 * the assistant goes through TypeSecret, which makes it the file's own.
 */
func (c Config) toWrite(setting, inUse string) string {
	env := os.Getenv(setting)
	if env == "" || (inUse != env && inUse != strings.TrimSpace(env)) {
		return inUse
	}

	if own := c.fromFile[setting]; own != env && own != strings.TrimSpace(env) {
		return own
	}

	return inUse
}

// keptFromFile is every setting whose value Save takes from the file
// rather than the environment: the secrets, and the other companies'
// models and addresses (written only when set).
func keptFromFile() []string {
	out := []string{"MAIL_PASSWORD", "CALDAV_PASSWORD", "BRAVE_SEARCH_KEY", "HOME_ASSISTANT_TOKEN"}

	for _, svc := range llm.Services() {
		out = append(out, llm.KeySetting(svc.ID))

		if !named(svc.ID) {
			out = append(out, llm.ModelSetting(svc.ID), llm.BaseURLSetting(svc.ID))
		}
	}

	return out
}

// named is whether a company has its own fields and lines (the three that
// existed before the list of companies did).
func named(id string) bool {
	return id == "anthropic" || id == "openai" || id == "openrouter"
}

/*
 * TypeSecret is its person typing a key, token or password into the
 * assistant (setup, the Models page, Settings, Plan), or emptying it: it is
 * used from now on and saved, whatever the environment holds. A company's
 * key is the one its provider is built from (the named field and the list
 * by company together); an Anthropic key is also marked as the one "ask
 * Claude" may use.
 */
func (c *Config) TypeSecret(setting, value string) {
	kept := make(map[string]string, len(c.fromFile)+1)
	for k, v := range c.fromFile {
		kept[k] = v
	}

	kept[setting] = value
	c.fromFile = kept

	switch setting {
	case "MAIL_PASSWORD":
		c.MailPassword = value
	case "CALDAV_PASSWORD":
		c.CalendarPassword = value
	case "BRAVE_SEARCH_KEY":
		c.BraveKey = value
	case "HOME_ASSISTANT_TOKEN":
		c.HomeAssistantToken = value
	}

	for _, svc := range llm.Services() {
		if setting != llm.KeySetting(svc.ID) {
			continue
		}

		keys := make(map[string]string, len(c.ProviderKeys)+1)
		for k, v := range c.ProviderKeys {
			keys[k] = v
		}

		keys[svc.ID] = value
		c.ProviderKeys = keys

		switch svc.ID {
		case "anthropic":
			c.AnthropicKey = value
			c.anthropicInFile = value
			c.AnthropicKeyTyped = KeyPrint(value)
		case "openai":
			c.OpenAIKey = value
		case "openrouter":
			c.OpenRouterKey = value
		}
	}
}

// ChooseModel is its person choosing a company's model in the assistant:
// the named field and the list its provider is built from together.
func (c *Config) ChooseModel(id, model string) {
	models := make(map[string]string, len(c.ProviderModels)+1)
	for k, v := range c.ProviderModels {
		models[k] = v
	}

	models[id] = model
	c.ProviderModels = models

	switch id {
	case "anthropic":
		c.AnthropicModel = model
	case "openai":
		c.OpenAIModel = model
	case "openrouter":
		c.OpenRouterModel = model
	}
}

// KeyTypedSetting is where the fingerprint of the Anthropic key its person
// typed into the assistant is kept.
const KeyTypedSetting = "ANTHROPIC_KEY_TYPED"

// KeyPrint is a key's fingerprint: enough to tell whether the key in the
// file is the one that was typed, and nothing about the key itself.
func KeyPrint(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}

	sum := sha256.Sum256([]byte("pn-scripts-assistant typed key\x00" + key))

	return hex.EncodeToString(sum[:16])
}

/*
 * TypeAnthropicKey is its person typing an Anthropic key into the assistant
 * (or emptying it): the key is the provider's and is marked as chosen.
 */
func (c *Config) TypeAnthropicKey(key string) {
	c.TypeSecret("ANTHROPIC_API_KEY", strings.TrimSpace(key))
}

/*
 * ChosenAnthropicKey is the Anthropic key its person typed into the
 * assistant, or empty. A key from the environment is never it, nor a key
 * the settings file holds without the mark of having been typed (written
 * by hand, or by an older version that copied the environment's key into
 * the file on a save), nor one whose mark is for another key.
 */
func (c Config) ChosenAnthropicKey() string {
	if c.anthropicInFile == "" || c.AnthropicKeyTyped == "" || KeyPrint(c.anthropicInFile) != c.AnthropicKeyTyped {
		return ""
	}

	return c.anthropicInFile
}

// Personal reports whether a setting is a secret, or says who somebody is.
func Personal(key string) bool {
	switch key {
	case "MAIL_PASSWORD", "MAIL_USER", "MAIL_FROM", "BRAIN_OWNER", "BRAVE_SEARCH_KEY",
		"HOME_ASSISTANT_TOKEN", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "OPENROUTER_API_KEY":
		return true
	}

	for _, svc := range llm.Services() {
		if key == llm.KeySetting(svc.ID) {
			return true
		}
	}

	return strings.HasSuffix(key, "_API_KEY") || strings.HasSuffix(key, "_TOKEN") ||
		strings.HasSuffix(key, "_PASSWORD") || strings.HasSuffix(key, "_SECRET")
}

// SealSetting is a value as it is written into the file: sealed when it is
// personal and the brain has a key.
func SealSetting(key, value string) string {
	if Personal(key) {
		return vault.SealIfActive(value)
	}

	return value
}

func sealLines(text string) string {
	lines := strings.Split(text, "\n")

	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}

		key, value, found := strings.Cut(line, "=")
		if found && value != "" {
			lines[i] = key + "=" + SealSetting(strings.TrimSpace(key), value)
		}
	}

	return strings.Join(lines, "\n")
}

/*
 * SealFile seals what is personal in a settings file in place, line by line,
 * keeping everything else as it is. For a brain sealed on upgrade.
 */
func SealFile(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}

		return err
	}

	sealed := sealLines(string(raw))
	if sealed == string(raw) {
		return nil
	}

	return vault.WriteAtomic(path, []byte(sealed), 0o600)
}

/*
 * readOpened reads a settings file with its sealed values opened (ADR 0008).
 *
 * Only what SealSetting seals is opened: a personal setting whose value
 * begins the way everything this program seals does (vault.BeginsSealed).
 * Such a value that will not open (no key here yet, another brain's, or
 * damaged) reads as unset rather than as ciphertext. Every read Load makes
 * goes through here, so no sealed text can reach a personal setting.
 *
 * Everything else is read as it was written, whatever it begins with
 * (found 19.11.2026): a setting that is not personal is never sealed, so a
 * calendar user name or an address typed with the mark is somebody's text,
 * and a sealed value copied into such a setting stays sealed rather than
 * being opened and shown on the page. A personal value that carries the mark
 * and not the rest was typed that way while no key was in force, and is
 * text too. Personal has never changed what it counts since sealing came in
 * (ea891c6, 11.10.2026), so nothing sealed by an earlier version is left
 * unopened by this.
 */
func readOpened(path string) (map[string]string, error) {
	values, err := readFile(path)
	if err != nil {
		return values, err
	}

	for k, v := range values {
		if !Personal(k) || !vault.BeginsSealed(v) {
			continue
		}

		plain, err := vault.OpenIfSealed(v)
		if err != nil {
			plain = ""
		}

		values[k] = plain
	}

	return values, nil
}

// readFile parses key=value lines, ignoring blanks and # comments. A missing
// file is not an error: it means "all defaults", which is a valid state.
func readFile(path string) (map[string]string, error) {
	out := map[string]string{}

	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}

		return out, fmt.Errorf("reading %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}

		value = strings.TrimSpace(value)

		// Tolerate quoted values, which people write out of habit.
		if len(value) >= 2 {
			if (value[0] == '"' && value[len(value)-1] == '"') ||
				(value[0] == '\'' && value[len(value)-1] == '\'') {
				value = value[1 : len(value)-1]
			}
		}

		out[strings.TrimSpace(key)] = value
	}

	return out, scanner.Err()
}

// OpenedKey marks a settings file already upgraded to ADR 0007.
const OpenedKey = "BRAIN_EVERYTHING_ALLOWED"

/*
 * openedValues are what a file from before ADR 0007 is upgraded to: nothing
 * confined, and the freedom of then, which the next step (ADR 0009) moves to
 * asking.
 *
 * It used to open privacy and send the profile with a hosted turn as well.
 * Since 1.6.0 (ADR 0011) an upgrade widens nothing that leaves the
 * computer: such a file was written when private was the default, and it
 * stays as private as it says, or as it meant by saying nothing.
 */
var openedValues = map[string]string{
	"BRAIN_FREEDOM": "everything",
	"BRAIN_CONFINE": "0",
	OpenedKey:       "1",

	/*
	 * And the mark of this release's own default, in the same write. The
	 * steps of an upgrade are separate rewrites; a file caught after this
	 * one only would carry the mark of an opened file and no privacy line,
	 * which the next start reads as "an earlier release had it open". With
	 * both marks written together there is no such file.
	 */
	PrivateByDefaultKey: "1",
}

/*
 * keptPrivacy is what a settings file from before 1.6.0 is given so that it
 * goes on meaning what it meant: the mark, and the two defaults it was read
 * with where it has no line of its own.
 *
 * Only a file an earlier version had opened up (ADR 0007, every release
 * from 0.4.0 to 1.5) was read with "open" and "the profile goes with a
 * hosted turn" as its defaults. A file from before that was read with
 * private and off, which are the defaults again, so it needs nothing but
 * the mark. A line that is there is never touched, whatever it says: a word
 * the program does not know goes on reading as private.
 */
func keptPrivacy(values map[string]string, openedBefore bool) map[string]string {
	change := map[string]string{PrivateByDefaultKey: "1"}

	if !openedBefore {
		return change
	}

	if strings.TrimSpace(values["BRAIN_PRIVACY"]) == "" {
		change["BRAIN_PRIVACY"] = "open"
	}

	if strings.TrimSpace(values["BRAIN_PROFILE_TO_HOSTED"]) == "" {
		change["BRAIN_PROFILE_TO_HOSTED"] = "1"
	}

	return change
}

/*
 * BornFile is a one-word file beside the database that says when a brain is
 * from, for the two cases where its settings file cannot: there is no
 * settings file at all (the settings are in the environment, or the file
 * was removed), or the file is one nothing could write a mark into.
 *
 * The program writes it: BornNew before it makes a new brain's database,
 * and on the first start of an older brain under 1.6.0 whether a release
 * from before had left a one-time mark of its own in the database
 * (BornBeforeOpened: every release since 1.0 has, and all of those read
 * settings as opened) or not (BornBefore). A file, and not something the
 * running program remembers, so that setup and every other command read
 * the same answer without opening the database.
 */
const (
	BornFile = "brain.born"

	BornNew          = "new"
	BornBefore       = "before"
	BornBeforeOpened = "before-opened"

	// databaseName is paths.Root.DatabasePath's file, named here because
	// this package reads no database and package paths reads no settings.
	databaseName = "brain.sqlite"
)

/*
 * Born is when the brain in a folder is from.
 *
 * With no word written: a folder that has a database was a brain before
 * this release learned to write the word, so it is from before; a folder
 * without one is a new brain's.
 */
func Born(root string) string {
	if data, err := os.ReadFile(filepath.Join(root, BornFile)); err == nil {
		switch word := strings.TrimSpace(string(data)); word {
		case BornNew, BornBefore, BornBeforeOpened:
			return word
		}
	}

	if _, err := os.Stat(filepath.Join(root, databaseName)); err == nil {
		return BornBefore
	}

	return BornNew
}

/*
 * WriteBornAnew writes the word of a brain that is being made now, over
 * whatever word is there: somebody who starts over in an older brain's
 * folder, by taking its database away, gets a new brain.
 */
func WriteBornAnew(root string) error {
	account.Guard(root)

	path := filepath.Join(root, BornFile)

	if err := os.WriteFile(path+".new", []byte(BornNew+"\n"), 0o600); err != nil {
		return err
	}

	if err := os.Rename(path+".new", path); err != nil {
		os.Remove(path + ".new")

		return err
	}

	return nil
}

// WriteBorn writes the word once; a word already there stays.
func WriteBorn(root, word string) error {
	account.Guard(root)

	f, err := os.OpenFile(filepath.Join(root, BornFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return nil
		}

		return err
	}

	if _, err := f.WriteString(word + "\n"); err != nil {
		f.Close()

		return err
	}

	return f.Close()
}

/*
 * MeantBefore is keptPrivacy for a caller that writes the file itself
 * (setup): what a settings file without the mark of 1.6.0 must be given so
 * that it goes on meaning what it meant. For a file that has the mark it is
 * nothing; for no file at all in the folder of a brain from before, it is
 * the defaults that brain was read with.
 */
func MeantBefore(path string, values map[string]string) map[string]string {
	if _, marked := values[PrivateByDefaultKey]; marked {
		return nil
	}

	born := Born(filepath.Dir(path))

	if _, err := os.Stat(path); err != nil {
		return keptPrivacy(values, born != BornNew)
	}

	return keptPrivacy(values, values[OpenedKey] != "" || born == BornBeforeOpened)
}

const openedComment = "# Opened up on upgrade: everything is allowed and still recorded (ADR 0007)."

/*
 * openUp rewrites an older settings file to the opened values, line by line.
 *
 * Only those lines change; every other line, comment and secret in the file
 * stays exactly where it was. A key the file never had is added at the end.
 */
func openUp(path string) error {
	return rewriteLines(path, openedValues, openedComment)
}

// ChatModelBefore16 and EmbedModelBefore16 are the models every release
// before 1.6 read where the settings named none.
const (
	ChatModelBefore16  = modeldefaults.ChatBefore16
	EmbedModelBefore16 = modeldefaults.EmbedderBefore16
)

/*
 * modelsOfBefore keeps the models of a brain that was here before 1.6
 * where neither its settings file nor the environment names one.
 *
 * Such a brain read the defaults of then at every start, its memory was
 * embedded by the memory model of then, and that model is the one
 * installed. Read with the defaults of now it would ask its memory with a
 * model that did not make it and start a download nobody asked for
 * (docs/decisions/0012). Nothing is written here: the next save writes
 * the names down, and until then every start reads them the same way.
 */
func modelsOfBefore(cfg *Config, root string, lookup func(string) (string, bool)) {
	if Born(root) == BornNew {
		return
	}

	if v, _ := lookup("OLLAMA_DEFAULT_MODEL"); v == "" {
		cfg.OllamaModel = ChatModelBefore16
	}

	if v, _ := lookup("EMBEDDING_MODEL"); v == "" {
		cfg.EmbedModel = EmbedModelBefore16
	}
}

/*
 * PrivateByDefaultKey marks a settings file written, or weighed once, by a
 * version whose default is private (1.6.0, ADR 0011).
 *
 * A file without it is from before. There a missing privacy line meant open
 * and a missing profile line meant "sent with a hosted turn", because those
 * were the defaults it was read with; keptPrivacy writes that meaning into
 * the file, so the new default does not quietly change what leaves an
 * existing brain's computer.
 */
const PrivateByDefaultKey = "BRAIN_PRIVATE_BY_DEFAULT"

// FreedomChosenKey says whether BRAIN_FREEDOM was its person's choice.
const FreedomChosenKey = "BRAIN_FREEDOM_CHOSEN"

// AskingChangedKey is the notice owed after an upgrade moved a brain to asking.
const AskingChangedKey = "BRAIN_ASKING_CHANGED"

/*
 * askingValues is what a settings file written before ADR 0009 becomes,
 * given the freedom it says: a choice is kept and marked as one, the old
 * default is moved to asking with a notice owed.
 */
func askingValues(freedom string) map[string]string {
	switch strings.ToLower(strings.TrimSpace(freedom)) {
	case "everything", "":
		// The old default, or nothing: asking about the new, below.
	default:
		/*
		 * "ask" or "granted", chosen by somebody; or a word this program
		 * does not know, which already reads as "ask", the careful one, and
		 * moving it to "granted" would ask less (review of ADR 0009).
		 * Kept as it is.
		 */
		return map[string]string{FreedomChosenKey: "1"}
	}

	return map[string]string{
		"BRAIN_FREEDOM":  "granted",
		FreedomChosenKey: "0",
		AskingChangedKey: "1",
	}
}

/*
 * rewriteLines sets some keys of a settings file, line by line.
 *
 * Only those lines change; every other line, comment and secret in the file
 * stays exactly where it was, and so does its mode. A key the file never had
 * is added at the end under the comment.
 */
func rewriteLines(path string, values map[string]string, comment string) error {
	account.Guard(path)

	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	lines := strings.Split(string(raw), "\n")
	done := map[string]bool{}

	for i, line := range lines {
		key, _, found := strings.Cut(strings.TrimSpace(line), "=")
		if !found || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}

		key = strings.TrimSpace(key)

		if v, ok := values[key]; ok {
			lines[i] = key + "=" + v
			done[key] = true
		}
	}

	out := strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"

	var added []string

	for key := range values {
		if !done[key] {
			added = append(added, key)
		}
	}

	if len(added) > 0 {
		sort.Strings(added)

		out += "\n" + comment + "\n"

		for _, key := range added {
			out += key + "=" + values[key] + "\n"
		}
	}

	temp := path + ".new"

	if err := os.WriteFile(temp, []byte(out), info.Mode().Perm()); err != nil {
		return err
	}

	return os.Rename(temp, path)
}

// Path is where the settings file lives inside a data root.
//
// Exposed so callers that write settings — first-run setup, for one — do not
// have to reconstruct the path and drift from it.
func Path(root string) string { return filepath.Join(root, FileName) }

/*
 * PaidProviderUsable is HasPaidProvider where privacy lets one answer.
 *
 * A key is not a brain while privacy keeps the answering model on this
 * computer (private, research, or a word the program does not know, which
 * reads as private): the router refuses every provider but the local one.
 * Setup asks this so that it can say so beside the choice, instead of a
 * person finding it out at the first question.
 */
func (c Config) PaidProviderUsable() bool {
	return c.HasPaidProvider() && llm.ParseMode(c.Privacy) == llm.ModeOpen
}

/*
 * HasPaidProvider reports whether anything is configured that can answer
 * without a model on this machine.
 *
 * Asked because three of the requirements — Ollama, a chat model, an embedding
 * model — exist only to run a brain locally. Demanded of somebody who has paid
 * for a service, they are a gigabyte and a half of downloads with no purpose,
 * and worse than pointless: they block the program from starting at all.
 *
 * A key for any company counts, and so does an address with no key: a server
 * on your own network usually has none, which is the whole of what the
 * "Somewhere else" entry is for.
 */
func (c Config) HasPaidProvider() bool {
	for _, key := range c.ProviderKeys {
		if strings.TrimSpace(key) != "" {
			return true
		}
	}

	/*
	 * An address counts only where no key is wanted.
	 *
	 * That is the self-hosted entry — LM Studio, vLLM, a machine in the house
	 * — which needs an address and usually no key at all. For a real company
	 * the key is what makes it configured, and the address is a detail.
	 *
	 * The distinction is not academic. These are read from the environment as
	 * well as the settings file, and ANTHROPIC_BASE_URL or OPENAI_BASE_URL is
	 * an ordinary thing to have exported — a proxy, a gateway, a development
	 * shim. Counting one as a configured brain told the program a paid service
	 * was ready on a machine that had nothing: it skipped the pieces it needed,
	 * started, and could not answer a single question.
	 */
	for _, svc := range llm.Services() {
		if svc.NeedsKey {
			continue
		}

		if strings.TrimSpace(c.ProviderURLs[svc.ID]) != "" {
			return true
		}
	}

	return false
}

// How far the assistant answers. See Config.Reach.
const (
	ReachHere    = "here"
	ReachNetwork = "network"
)

// OpenToNetwork reports whether this brain may be reached from off this
// machine. Anything unrecognised means here, which is the safe way round: a
// settings file with a typo in it must not quietly open a door.
func (c Config) OpenToNetwork() bool { return c.Reach == ReachNetwork }

/*
 * MemoryModelNamed is the model for memory the settings of the brain in
 * root name, read without changing anything.
 *
 * Load is not a read: on a file from before this release it writes the
 * one-time marks. A command that only looks at a computer (the doctor)
 * asks here, and is told the name Load would give: the environment's,
 * else the file's, else for a brain from before 1.6 the model of then,
 * else the default of a new one. The line is not a personal one, so it is
 * never sealed and needs no key.
 */
func MemoryModelNamed(root string) (string, error) {
	if v := os.Getenv("EMBEDDING_MODEL"); v != "" {
		return v, nil
	}

	values, err := readFile(Path(root))
	if err != nil {
		return "", err
	}

	if v := values["EMBEDDING_MODEL"]; v != "" {
		return v, nil
	}

	if Born(root) != BornNew {
		return EmbedModelBefore16, nil
	}

	return Default().EmbedModel, nil
}

// OllamaNamed is the address of the Ollama a brain's settings name, read as
// MemoryModelNamed reads: the environment's, else the file's, else none.
func OllamaNamed(root string) string {
	if v := os.Getenv("OLLAMA_BASE_URL"); v != "" {
		return v
	}

	values, _ := readFile(Path(root))

	return values["OLLAMA_BASE_URL"]
}

// firstRunStep reads BRAIN_FIRST_RUN_FROM: the guide's later steps only.
func firstRunStep(v string) int {
	switch strings.TrimSpace(v) {
	case "2":
		return 2
	case "3":
		return 3
	}

	return 0
}

// DownloadPressedKey is what "Download" was pressed for and has not arrived.
const DownloadPressedKey = "BRAIN_DOWNLOAD_PRESSED"

// ModelLaterKey is "Continue without downloading", chosen in setup.
const ModelLaterKey = "BRAIN_MODEL_LATER"

// commaList reads a list written with commas; nil for an empty one.
func commaList(v string) []string {
	var out []string

	for _, one := range strings.Split(v, ",") {
		if one = strings.TrimSpace(one); one != "" {
			out = append(out, one)
		}
	}

	return out
}
