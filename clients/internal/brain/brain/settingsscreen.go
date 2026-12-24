package brain

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/catalogue"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/brain/profiles"
	"pn-scripts-assistant/internal/brain/speech"
	"pn-scripts-assistant/internal/modeldefaults"
)

/*
 * The Settings screen (interface 2.0, step 9; server/settingsscreen.go,
 * assets/js/prefs.js): the few settings most people change, in plain words.
 *
 *   - the model that answers a conversation, as cards: the one in use, the
 *     one this computer is best served by, and what else is here or could
 *     be, each with whether it fits this computer and how quick it will be;
 *   - privacy as two switches over the three modes the program has
 *     (nothing leaves; the web may be read; a company's model may answer),
 *     and how much it asks;
 *   - its voice: what it answers to, who it sounds like, how fast it speaks;
 *   - the phone: which devices are paired and how far it is reached (the
 *     server adds these, it holds the paired devices).
 *
 * Only what the program really knows. A model's size and whether it fits
 * are worked out for this machine as the list of models does (Power.Judge);
 * how good a model's Bulgarian is has never been measured here, so it is
 * not said. Changing anything stays on the routes that already guard it
 * (/api/settings field by field, /api/permissions/freedom, /api/models/):
 * what widens is the window's own (ADR 0009).
 */

// SettingsScreen is the screen as things stand.
type SettingsScreen struct {
	Machine MachineWords `json:"machine"`

	// Talk is where a conversation is answered (the System screen's row).
	Talk TaskModel `json:"talk"`

	// Models are the cards, the one in use first; ModelsStopped: the
	// program that runs models on this computer did not answer.
	Models        []ModelCard `json:"models"`
	ModelsStopped bool        `json:"models_stopped,omitempty"`

	Privacy PrivacyWords `json:"privacy"`

	// Asking is how much it asks: ask, granted, important or everything.
	Asking string `json:"asking"`

	Voice VoiceWords `json:"voice"`

	// Profiles are the chosen ones, by name (read on a phone).
	Profiles []ProfileName `json:"profiles"`

	// Phone and Me are filled by the server: the paired devices and how
	// far it is reached, and the device that asked.
	Phone *PhoneWords `json:"phone,omitempty"`
	Me    *ThisDevice `json:"me,omitempty"`
}

/*
 * MachineWords is this computer as the model cards judge it.
 *
 * A graphics card is known only by what the program that runs models was
 * seen to put on it (models.WhatItCanRun): with nothing loaded, nothing is
 * measured. So the most it was seen to hold since the assistant started is
 * what the cards are judged by (Brain.powerSeen), and while none was seen
 * the screen says so instead of saying there is none.
 */
type MachineWords struct {
	MemoryGB    int  `json:"memory_gb"`
	CardGB      int  `json:"card_gb"`
	Accelerated bool `json:"accelerated"`

	// MemoryUnread is the system not saying how much memory there is:
	// MemoryGB is then no figure at all, and the screen says so.
	MemoryUnread bool `json:"memory_unread,omitempty"`
}

// seenPower is the most a graphics card was seen to hold in this run.
type seenPower struct {
	mu   sync.Mutex
	most models.Power
}

// MostSeen is now, or what was seen before when that held more on the card.
func MostSeen(before, now models.Power) models.Power {
	if before.VRAMBytes > now.VRAMBytes {
		now.VRAMBytes, now.Accelerated = before.VRAMBytes, before.Accelerated
	}

	return now
}

// powerSeen is this computer as it is now, with the most its graphics card
// was seen to hold since the assistant started.
func (b *Brain) powerSeen(ctx context.Context, client *models.Client) models.Power {
	// Asked before the lock is taken: nobody waits behind a program that
	// is slow to answer, or to refuse.
	now := models.WhatItCanRun(ctx, client)

	b.seen.mu.Lock()
	defer b.seen.mu.Unlock()

	b.seen.most = MostSeen(b.seen.most, now)

	return b.seen.most
}

/*
 * orderFor is the order this brain prefers its working models in.
 *
 * A brain made under 1.6 or later is led by the model of the one table
 * for its computer (models.Power.WorkOrder), the one setup installs. A
 * brain from before keeps the order it always had: an upgrade does not
 * change which of its installed models answers, and its Settings page
 * goes on recommending what it itself picks (docs/decisions/0012).
 */
func orderFor(born string, power models.Power, tierOrder []string) []string {
	if born != config.BornNew {
		return tierOrder
	}

	return power.WorkOrder(tierOrder)
}

// HowLongTheModelsAreAskedFor is how long the Settings screen waits for the
// program that runs models: one that hangs must not hang the screen.
const HowLongTheModelsAreAskedFor = 4 * time.Second

// What a model card is, one word each.
const (
	CardInUse       = "inuse"       // the one that answers now
	CardRecommended = "recommended" // the one this computer is best served by
	CardLight       = "light"       // another that fits comfortably
	CardLarge       = "large"       // a larger one, slower here
	CardOther       = "other"       // one whose size is not known: nothing is said of it
)

// Whether a model fits this computer.
const (
	FitsWell = "fits"   // fits, and quick enough to talk to
	FitsSlow = "slow"   // fits, but each answer takes long
	FitsNot  = "toobig" // larger than this computer's memory
)

// ModelCard is one model a conversation could be answered by.
type ModelCard struct {
	// Name is the model's own name, shown behind Details only.
	Name string `json:"name"`
	Kind string `json:"kind"`

	// Recommended: the one this computer is best served by (it may also be
	// the one in use).
	Recommended bool `json:"recommended,omitempty"`
	InUse       bool `json:"in_use,omitempty"`
	Installed   bool `json:"installed"`

	// Fit and Speed (quick, steady, slow) are empty when the model's size
	// is not known: nothing is claimed about it. Unsure: its size is
	// known, and it is larger than what the graphics card was seen to
	// hold so far, which says nothing about the card's own size.
	Fit    string `json:"fit,omitempty"`
	Speed  string `json:"speed,omitempty"`
	Unsure bool   `json:"unsure,omitempty"`

	// DiskGB is what it takes on the disk (an installed one); NeedsGB an
	// estimate of the memory it wants while it answers.
	DiskGB  float64 `json:"disk_gb,omitempty"`
	NeedsGB float64 `json:"needs_gb,omitempty"`

	// Pulling: it is being downloaded now. PullFailed: the last download
	// of it did not finish (the server's, it starts them).
	Pulling    bool `json:"pulling,omitempty"`
	PullFailed bool `json:"pull_failed,omitempty"`
}

// PrivacyWords is the privacy mode as the screen's two switches.
type PrivacyWords struct {
	Mode string `json:"mode"`

	// Private: nothing leaves this computer. Cloud: a company's model may
	// answer. Neither: the web may be read, the models stay here.
	Private bool `json:"private"`
	Cloud   bool `json:"cloud"`

	// Services is how many companies' models have a key here.
	Services int `json:"services"`

	/*
	 * ByOffice is true while the person's office keeps its conversations
	 * on its computers (2.0.0): Mode, Private and Cloud are then the mode
	 * in force (private), Own is the person's own setting, which is kept
	 * and comes back when the office no longer says so, and no switch
	 * here changes anything.
	 */
	ByOffice bool   `json:"by_office,omitempty"`
	Own      string `json:"own,omitempty"`
}

// VoiceWords is its voice.
type VoiceWords struct {
	WakeWord string `json:"wake_word"`

	// Kind is robot, woman, man, or empty when the voice has no word.
	Kind     string `json:"kind,omitempty"`
	Language string `json:"language,omitempty"`

	// Pace is how fast it speaks, 1 being the voice's own pace.
	Pace float64 `json:"pace"`

	// Installed: there is something to speak with on this computer.
	Installed    bool `json:"installed"`
	AlwaysSpeak  bool `json:"always_speak"`
	AlwaysListen bool `json:"always_listen"`
}

// PhoneWords is the paired devices and how far the assistant is reached.
type PhoneWords struct {
	Devices []PhoneDevice `json:"devices"`

	// Reach is "here" (this computer only) or "network" (paired devices
	// on the same network); Outside: a way in from the internet is set up.
	Reach   string `json:"reach"`
	Outside bool   `json:"outside"`
}

// PhoneDevice is one paired device.
type PhoneDevice struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	// Full: paired with every right; else it asks and reads only.
	Full   bool   `json:"full"`
	Paired string `json:"paired,omitempty"`
	Seen   string `json:"seen,omitempty"`
}

// ThisDevice is the paired device a request came from.
type ThisDevice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Full bool   `json:"full"`
}

// The paces the screen offers.
var VoicePaces = []float64{0.9, 1, 1.2}

// SettingsNow is the Settings screen, without the phone (the server's).
func (b *Brain) SettingsNow(ctx context.Context) SettingsScreen {
	cfg := b.Settings()
	client := models.New(cfg.OllamaURL)

	asked, cancel := context.WithTimeout(ctx, HowLongTheModelsAreAskedFor)
	defer cancel()

	power := b.powerSeen(asked, client)

	s := SettingsScreen{
		Machine: machineWords(power),
		Talk:    b.modelsPerTask(asked, false)[0],
		Privacy: b.privacyInForceWords(cfg),
		Asking:  string(b.Freedom()),
		Voice:   voiceWords(cfg),
		Models:  []ModelCard{},
	}

	for _, p := range systemProfiles(cfg.Profiles).Shown {
		if p.Chosen {
			s.Profiles = append(s.Profiles, p)
		}
	}

	if len(cfg.Profiles) == 1 && cfg.Profiles[0] == profiles.All {
		s.Profiles = []ProfileName{{Key: profiles.All}}
	}

	installed, err := client.List(asked)
	if err != nil {
		s.ModelsStopped = true

		return s
	}

	work, _, _ := b.Roles()
	order, _, _ := llm.ForMachine(string(power.Tier()))
	order = orderFor(config.Born(b.Root), power, order)

	// When a company's model answers, none of these is the one in use.
	if s.Talk.Where == ModelKey || s.Talk.Where == ModelBlocked {
		work = ""
	}

	s.Models = ModelCards(installed, work, order, power)

	return s
}

func machineWords(p models.Power) MachineWords {
	const gb = 1 << 30

	round := func(bytes float64) int { return int(bytes/gb + 0.5) }

	return MachineWords{MemoryGB: round(float64(p.RAMBytes)), CardGB: round(float64(p.VRAMBytes)), Accelerated: p.Accelerated,
		MemoryUnread: p.MemoryUnread()}
}

// privacyInForceWords is privacyWords as this computer works now: private
// while its office says so, with the person's own setting beside it.
func (b *Brain) privacyInForceWords(cfg config.Config) PrivacyWords {
	out := privacyWords(cfg)

	if b.OfficeKeepsPrivate() {
		out.Own, out.ByOffice = out.Mode, true
		out.Mode, out.Private, out.Cloud = string(llm.ModePrivate), true, false
	}

	return out
}

func privacyWords(cfg config.Config) PrivacyWords {
	mode := llm.ParseMode(cfg.Privacy)

	out := PrivacyWords{Mode: string(mode), Private: mode == llm.ModePrivate, Cloud: mode == llm.ModeOpen}

	for _, key := range []string{cfg.AnthropicKey, cfg.OpenAIKey, cfg.OpenRouterKey} {
		if strings.TrimSpace(key) != "" {
			out.Services++
		}
	}

	for _, key := range cfg.ProviderKeys {
		if strings.TrimSpace(key) != "" {
			out.Services++
		}
	}

	return out
}

func voiceWords(cfg config.Config) VoiceWords {
	current := speech.CurrentVoice()

	kind := ""
	if current.ID != "" {
		kind = speech.VoiceKind(current.ID)
	}

	// VoiceKind answers a voice's own name when it has no word for it.
	if kind != "robot" && kind != "woman" && kind != "man" {
		kind = ""
	}

	return VoiceWords{
		WakeWord:     strings.TrimSpace(cfg.WakeWord),
		Kind:         kind,
		Language:     strings.ToLower(strings.TrimSpace(cfg.Language)),
		Pace:         speech.Pace(),
		Installed:    current.ID != "",
		AlwaysSpeak:  cfg.AlwaysSpeak,
		AlwaysListen: cfg.AlwaysListen,
	}
}

/*
 * ModelCards are the cards: the model in use, the one this computer is best
 * served by when it is another, then what else is installed (the ones that
 * fit comfortably first, smallest first), three at most. When nothing
 * larger is here and one of the preferred larger models fits this
 * computer's memory, the last card offers it, said as slower.
 *
 * order is the machine's own order of preference (llm.ForMachine).
 */
func ModelCards(installed []models.Model, inUse string, order []string, power models.Power) []ModelCard {
	const most = 3

	have := map[string]models.Model{}
	for _, m := range installed {
		have[m.Name] = m
	}

	names := make([]string, 0, len(installed))
	for _, m := range installed {
		if !embeds(m.Name) {
			names = append(names, m.Name)
		}
	}

	recommended := ""

	card := func(name, kind string) ModelCard {
		m, here := have[name]

		c := ModelCard{Name: name, Kind: kind, Installed: here, InUse: name == inUse && here, Recommended: name == recommended}

		if here && m.Bytes > 0 {
			c.DiskGB = roundTenth(float64(m.Bytes) / 1e9)
		}

		c.NeedsGB = roundTenth(memoryFor(name, m.Bytes))

		if c.NeedsGB > 0 {
			fits, comfortable, _, key := power.Judge(c.NeedsGB, false)

			switch {
			case !fits:
				c.Fit = FitsNot
			case key == "unread":
				// Nothing is known of how it would run.
				c.Unsure = true
			case key == "notCard":
				// More than the card was seen to hold, less than the
				// memory: the card may well be larger than what was seen.
				c.Unsure = true
			case !comfortable:
				c.Fit, c.Speed = FitsSlow, "slow"
			case key == "usable":
				c.Fit, c.Speed = FitsWell, "steady"
			default:
				c.Fit, c.Speed = FitsWell, "quick"
			}
		}

		return c
	}

	/*
	 * Recommended is the first of the order that is here and not known to
	 * be slow or too large (what the program itself chooses at its start);
	 * with none here, the first of the order known to fit comfortably,
	 * to download. None of either: nothing is recommended, rather than a
	 * card that says "recommended" and "too large" at once (review of
	 * step 9).
	 */
	for _, want := range order {
		here := llm.PickFor([]string{want}, names)
		if here == "" {
			continue
		}

		c := card(here, "")

		// The memory unread, only a small one is recommended.
		if power.MemoryUnread() {
			if _, small, _, _ := power.Judge(c.NeedsGB, false); !small {
				continue
			}
		}

		if c.Fit == FitsWell || c.Unsure {
			recommended = here

			break
		}
	}

	for _, want := range order {
		if recommended == "" && card(want, "").Fit == FitsWell {
			recommended = want
		}
	}

	// The memory unread, nothing is known to fit: the one setup suggests
	// blind, which runs on most computers.
	if recommended == "" && power.MemoryUnread() {
		recommended = modeldefaults.Unknown().Chat
	}

	var out []ModelCard

	shown := map[string]bool{}
	add := func(c ModelCard) {
		if len(out) < most && !shown[c.Name] {
			shown[c.Name] = true
			out = append(out, c)
		}
	}

	if _, here := have[inUse]; here && inUse != "" {
		add(card(inUse, CardInUse))
	}

	if recommended != "" {
		add(card(recommended, CardRecommended))
	}

	var rest []ModelCard
	for _, name := range names {
		if !shown[name] {
			c := card(name, CardLight)

			switch {
			case c.Fit == FitsWell:
			case c.Unsure:
				c.Kind = CardLarge
			case c.Fit == "":
				c.Kind = CardOther
			default:
				c.Kind = CardLarge
			}

			rest = append(rest, c)
		}
	}

	sort.SliceStable(rest, func(i, j int) bool {
		if (rest[i].Kind == CardLight) != (rest[j].Kind == CardLight) {
			return rest[i].Kind == CardLight
		}

		if (rest[i].Kind == CardOther) != (rest[j].Kind == CardOther) {
			return rest[j].Kind == CardOther
		}

		return rest[i].NeedsGB < rest[j].NeedsGB
	})

	for _, c := range rest {
		add(c)
	}

	// Something larger to grow into, when nothing here is.
	large := false
	for _, c := range out {
		large = large || c.Fit == FitsSlow || c.Unsure || c.Kind == CardLarge
	}

	if !large {
		for _, name := range append(append([]string{}, llm.CapableWork...), llm.GenerousWork...) {
			c := card(name, CardLarge)

			if !shown[name] && !c.Installed && (c.Fit == FitsSlow || c.Unsure) {
				add(c)

				break
			}
		}
	}

	return out
}

// memoryFor is what a model wants while it answers, in gigabytes: from the
// size in its name, else from its file (the file, and the runtime's share).
func memoryFor(name string, bytes int64) float64 {
	if _, size, found := strings.Cut(name, ":"); found {
		if gb := catalogue.MemoryFor(size); gb > 0 {
			return gb
		}
	}

	if bytes > 0 {
		return float64(bytes)/(1<<30) + 1.2
	}

	return 0
}

func embeds(name string) bool { return modeldefaults.Embeds(name) }

func roundTenth(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}
