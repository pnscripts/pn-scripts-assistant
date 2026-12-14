package speech

import (
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/exe"
	"pn-scripts-assistant/internal/preflight"
	"sort"
	"strings"
	"sync"
)

// Voice is something the brain can be read aloud by.
type Voice struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Engine string `json:"engine"`
	Path   string `json:"-"`

	// Sex is "woman", "man" or empty when it is not known.
	//
	// Here because "would you like a woman's voice or a man's" is the question
	// people actually have, and "alba, amy, lessac, northern_english_male" is
	// not an answer to it — it is a list of names that has to be researched
	// before it can be chosen from.
	Sex string `json:"sex,omitempty"`

	/*
	 * Style is how a system voice is spoken: which espeak variant, how fast
	 * and at what pitch. Nil for a neural voice, whose delivery is the model's
	 * own, and nil for the three by-kind entries, which resolve to whichever
	 * variant this machine has.
	 *
	 * Set on a voice somebody picked by name, and it has to be carried here
	 * rather than looked up from the kind: "A robot · klatt2" and "A robot ·
	 * klatt5" are both robots, and asking StyleFor("robot") for either of them
	 * gives back the default and neither of the two.
	 */
	Style *Delivery `json:"-"`
}

/*
 * voiceSex is who each of the known voices sounds like.
 *
 * A list rather than a rule, because the names carry no pattern: alba and amy
 * are women, lessac and thorsten are men, and nothing about the words says so.
 * Anything not named here is offered without a description rather than guessed
 * at.
 */
var voiceSex = map[string]string{
	"en_GB-cori-medium":                 "woman",
	"en_GB-cori-high":                   "woman",
	"en_US-ljspeech-medium":             "woman",
	"en_US-ljspeech-high":               "woman",
	"en_US-kristin-medium":              "woman",
	"en_GB-alba-medium":                 "woman",
	"en_US-amy-medium":                  "woman",
	"en_US-kathleen-low":                "woman",
	"en_GB-jenny_dioco-medium":          "woman",
	"en_GB-southern_english_female-low": "woman",
	"it_IT-paola-medium":                "woman",
	"fr_FR-siwis-medium":                "woman",

	"en_US-norman-medium":                "man",
	"en_US-john-medium":                  "man",
	"en_US-lessac-medium":                "man",
	"en_GB-northern_english_male-medium": "man",
	"en_US-ryan-medium":                  "man",
	"en_US-joe-medium":                   "man",
	"de_DE-thorsten-medium":              "man",
	"bg_BG-dimitar-medium":               "man",
	"ru_RU-dmitri-medium":                "man",
	"es_ES-davefx-medium":                "man",
}

/*
 * PickVoice returns the best installed voice of the kind asked for.
 *
 * Preferring one that matches the spoken language, because a British voice
 * reading Bulgarian is worse than either. Empty when there is none of that
 * kind, which the caller reports rather than silently substituting the other.
 */
func PickVoice(sex, language string) string {
	var fallback string

	for _, v := range Voices() {
		if v.Sex != sex {
			continue
		}

		if language != "" && strings.HasPrefix(strings.ToLower(v.ID), strings.ToLower(language)+"_") {
			return v.ID
		}

		if fallback == "" {
			fallback = v.ID
		}
	}

	return fallback
}

// chosenVoice is the one the owner picked, by ID. Empty means whatever the
// machine offers first.
var (
	chosenVoice string
	chosenMu    sync.RWMutex
)

// SetVoice chooses which voice speaks.
//
// Unknown ids are ignored rather than rejected: a voice can be deleted between
// the settings being written and the brain starting, and refusing to speak
// because a file moved would be a worse answer than using another one.
func SetVoice(id string) {
	chosenMu.Lock()
	chosenVoice = id
	chosenMu.Unlock()
}

// CurrentVoice reports which voice is in use.
const (
	// RobotVoice is the system speech engine speaking as a machine.
	RobotVoice = "system"

	// WomanVoice and ManVoice are the same engine speaking as a woman and as
	// a man. Three choices, three sounds — which is what the three buttons
	// have always promised and did not deliver on a machine with no neural
	// voices installed.
	WomanVoice = "system:woman"
	ManVoice   = "system:man"
)

/*
 * RobotModel is the voice the robot is built out of, and RobotID is what the
 * robot is called in the list.
 *
 * The robot used to be espeak, which is genuinely a machine talking and is
 * also the reason nobody could make out what it said. Its owner asked for a
 * robot that is clear, and those are not opposites: the words and the timbre
 * come from different places. So the words come from the clearest neural voice
 * on the machine and the machine timbre is put on afterwards — see robot.go.
 *
 * espeak is still here, and still called a robot, for the machine that has no
 * neural voice installed. It is a worse robot, not a different kind of thing.
 */
const RobotID = "robot"

/*
 * RobotModels is which voice the robot is built out of, in order of
 * preference.
 *
 * A woman's voice, and the list is women's voices, because that is what was
 * asked for and because it is the one thing about the robot that is a matter
 * of taste rather than of clarity — the machine quality comes from the
 * delivery, so the underlying voice is free to be whichever one somebody wants
 * to listen to.
 *
 * An ordered list rather than one name, because a single hard-coded model
 * means a machine that happens not to have that one file gets no neural robot
 * at all and falls back to formant synthesis from 1985. The last entry is a
 * man's voice on purpose: a robot that sounds like the wrong person is still
 * far better than no robot, and the interface says whose voice it is.
 *
 * The woman setup installs (ljspeech) is deliberately absent, and it is the
 * trap this list exists to avoid. The model the robot is made of is hidden
 * from the list of voices (offering both would be offering a choice about
 * whether an effect is applied), so a robot built from the offered woman would
 * silently remove the woman's voice somebody could otherwise have picked. The
 * robot gets a model of its own: Cori, a British woman.
 *
 * Every voice here may be used for anything: each was trained from scratch on
 * recordings in the public domain (john was fine-tuned from kristin, which
 * was). Until 1.0 the list was Jenny (Dioco), amy, kathleen,
 * southern_english_female and lessac, every one of them fine-tuned from or
 * trained on recordings licensed for research or non-commercial use only.
 */
var RobotModels = []string{
	"en_GB-cori-medium",
	"en_GB-cori-high",
	"en_US-kristin-medium",
	"en_US-john-medium",
}

// RobotModel is the one this machine will actually use, given what is
// installed. Empty when none of them is.
func RobotModel(installed map[string]string) string {
	for _, want := range RobotModels {
		if installed[want] != "" {
			return want
		}
	}

	return ""
}

func CurrentVoice() Voice {
	available := Voices()

	if len(available) == 0 {
		return Voice{}
	}

	chosenMu.RLock()
	want := chosenVoice
	chosenMu.RUnlock()

	for _, v := range available {
		if v.ID == want {
			return v
		}
	}

	/*
	 * The robot, unless somebody has chosen otherwise.
	 *
	 * Falling through to the first voice in the list meant the default was
	 * whichever neural voice sorted first by name — alba, a woman, picked by
	 * the alphabet rather than by anybody. A machine voice is the honest
	 * default for a machine: it never pretends to be a person nobody chose,
	 * and the two human voices are one press away.
	 */
	for _, v := range available {
		if v.ID == RobotID || v.ID == RobotVoice {
			return v
		}
	}

	return available[0]
}

// Voices lists everything installed that can speak.
//
// Piper models first, because they are neural and sound it. espeak-ng appears
// last and only as a single entry rather than its hundreds of language
// variants, which would bury four good voices in a list nobody would read.
func Voices() []Voice {
	var out []Voice

	var robotBuiltFrom string

	if p := FindPiper(); p != nil {
		files := piperVoiceFiles(p)

		// Which voice the robot is made of depends on what is installed, so
		// it is settled before the list is built rather than while walking it.
		byID := map[string]string{}

		for _, path := range files {
			byID[strings.TrimSuffix(filepath.Base(path), ".onnx")] = path
		}

		robotModel := RobotModel(byID)

		for _, path := range files {
			id := strings.TrimSuffix(filepath.Base(path), ".onnx")

			/*
			 * The model the robot is made of is not offered under its own
			 * name.
			 *
			 * It would sit in the list as a third human voice while the robot
			 * built from it sat two rows below, and choosing between them
			 * would be choosing whether an effect is applied — which is not
			 * what the question "whose voice" is asking.
			 */
			if robotModel != "" && id == robotModel {
				robotBuiltFrom = path

				continue
			}

			out = append(out, Voice{
				Sex:    voiceSex[id],
				ID:     id,
				Name:   humaniseVoice(id),
				Engine: "piper",
				Path:   path,
			})
		}
	}

	// The robot first in the list, since it is the one this answers in unless
	// somebody has said otherwise.
	if robotBuiltFrom != "" {
		out = append([]Voice{{
			ID:     RobotID,
			Sex:    "robot",
			Name:   "A robot",
			Engine: "piper",
			Path:   robotBuiltFrom,
		}}, out...)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	/*
	 * The system voice is a kind of voice, not the absence of one.
	 *
	 * espeak-ng is formant synthesis and sounds like a machine from 1985,
	 * which was treated here as a shortcoming to fall back to. It is also
	 * exactly what somebody means by "a robot voice", and for an assistant
	 * that is a choice rather than a consolation — so it is named for what it
	 * is and offered alongside the others.
	 */
	if e := fallbackEngine(); e != nil {
		name := "A robot (" + e.Name + ")"

		// Named for what it is when there is a better robot above it: the old
		// one, kept because it works where nothing else does.
		if robotBuiltFrom != "" {
			name = "An older robot (" + e.Name + ")"
		}

		/*
		 * Named for what it is, which is now a machine.
		 *
		 * This used to say "A woman, and plainly a machine", honestly: the
		 * robot was built from a woman's voice spoken flat, and calling that
		 * "a robot" would have told nobody what they were choosing. Its owner
		 * decided the three choices should mean what they say — a woman for
		 * the woman, a man for the man, and a machine for the robot — so the
		 * robot is the formant synthesiser, which belongs to nobody, and the
		 * name is true again.
		 */
		if v := Variant(); v != "" {
			name = "A robot (" + e.Name + " " + v + ")"
		}

		robot := Style()

		out = append(out, Voice{
			ID:     RobotVoice,
			Sex:    "robot",
			Name:   name,
			Engine: e.Name,
			Style:  &robot,
		})

		/*
		 * And a woman and a man from the same engine.
		 *
		 * Three choices that all made one sound was the state of this on any
		 * machine with no neural voices — which is most of them, and is this
		 * one. espeak has women's and men's variants; they were never
		 * offered because the single system voice took the whole list.
		 */
		if style := StyleFor("woman"); style.Variant != "" {
			out = append(out, Voice{
				ID:     WomanVoice,
				Sex:    "woman",
				Name:   "A woman (" + e.Name + " " + style.Variant + ")",
				Engine: e.Name,
				Style:  &style,
			})
		}

		if style := StyleFor("man"); style.Variant != "" {
			out = append(out, Voice{
				ID:     ManVoice,
				Sex:    "man",
				Name:   "A man (" + e.Name + " " + style.Variant + ")",
				Engine: e.Name,
				Style:  &style,
			})
		}

		/*
		 * And every variant under its own name, below those three.
		 *
		 * Below them rather than instead of them: "a robot, a woman or a man"
		 * is what most people are choosing between, and "klatt2 or klatt5" is
		 * a question only somebody who has heard both can answer — which is
		 * why these are here at all, and why picking one in the panel speaks
		 * a line immediately. See eachvoice.go.
		 */
		out = append(out, EachVoice()...)
	}

	return out
}

/*
 * piperVoiceFiles finds every model beside a piper installation.
 *
 * Beside the real binary, not beside the name it was reached by. A piper
 * unpacked into ~/.local/share/piper and linked from ~/.local/bin is found
 * through the link, and the voices sit next to the target — so looking only
 * beside the link searched ~/.local/bin/voices, which does not exist, found
 * nothing, and left the system voice as the only one on offer. The neural
 * voice was installed, listed as installed by setup, and unreachable: the
 * assistant answered in the robotic fallback with nothing anywhere saying why.
 *
 * The standard locations are searched too, so a piper on PATH from a package
 * still finds voices downloaded into the usual place.
 */
func piperVoiceFiles(p *Piper) []string {
	dirs := []string{
		filepath.Join(filepath.Dir(p.Binary), "voices"),
		filepath.Dir(p.Binary),
	}

	if real, err := filepath.EvalSymlinks(p.Binary); err == nil {
		dirs = append(dirs, filepath.Join(filepath.Dir(real), "voices"), filepath.Dir(real))
	}

	if home, err := account.Home(); err == nil {
		for _, dir := range piperSearch(home) {
			dirs = append(dirs, filepath.Join(dir, "voices"), dir)
		}
	}

	seen := map[string]bool{}

	var out []string

	for _, dir := range dirs {
		matches, _ := filepath.Glob(filepath.Join(dir, "*.onnx"))

		for _, m := range matches {
			// The companion json holds the sample rate; piper cannot load a
			// model without it, so one without it is not a usable voice.
			if _, err := os.Stat(m + ".json"); err != nil {
				continue
			}

			if seen[filepath.Base(m)] {
				continue
			}

			// A voice an older release installed and this one withdrew is
			// left on the disk and never spoken with.
			if preflight.Withdrawn(m) {
				continue
			}

			seen[filepath.Base(m)] = true
			out = append(out, m)
		}
	}

	return out
}

/*
 * voiceNames are the names a voice goes by where its file name would be
 * spelt wrong: "Ljspeech" is how the model's name comes out otherwise, and
 * the dataset is called LJ Speech.
 */
var voiceNames = map[string]string{
	"en_US-ljspeech-medium": "LJ Speech",
	"en_US-ljspeech-high":   "LJ Speech",
}

/*
 * Replacing is the voice setting to keep in place of one an older release
 * wrote.
 *
 * A voice that release installed and this one withdrew (see
 * preflight.Withdrawn) becomes the robot, the default; anything else somebody
 * chose is theirs and is kept as it is. brain.New moves the setting with it
 * when the brain opens.
 */
func Replacing(voice string) string {
	if voice != "" && preflight.Withdrawn(voice) {
		return RobotID
	}

	return voice
}

// localeNames give a voice a place rather than a code.
var localeNames = map[string]string{
	"en_GB": "British", "en_US": "American", "en_AU": "Australian",
	"en_IE": "Irish", "en_IN": "Indian",
	"bg_BG": "Bulgarian", "ru_RU": "Russian", "uk_UA": "Ukrainian",
	"sr_RS": "Serbian", "mk_MK": "Macedonian",
	"de_DE": "German", "fr_FR": "French", "es_ES": "Spanish",
	"it_IT": "Italian", "pt_BR": "Brazilian", "pl_PL": "Polish",
	"nl_NL": "Dutch", "tr_TR": "Turkish", "ro_RO": "Romanian",
	"el_GR": "Greek", "cs_CZ": "Czech", "hu_HU": "Hungarian",
}

// humaniseVoice turns en_GB-northern_english_male-medium into something a
// person would pick from a list.
func humaniseVoice(id string) string {
	parts := strings.SplitN(id, "-", 3)

	if len(parts) < 2 {
		return id
	}

	if named, ok := voiceNames[id]; ok {
		locale, known := localeNames[parts[0]]
		if !known {
			locale = parts[0]
		}

		return named + " · " + locale
	}

	locale, known := localeNames[parts[0]]
	if !known {
		// Better an unfamiliar code than a mangled one: "bg_BG" is at least
		// recognisable, where the previous fallback turned it into "bg BG".
		locale = parts[0]
	}

	name := strings.ReplaceAll(parts[1], "_", " ")
	name = strings.ToUpper(name[:1]) + name[1:]

	return name + " · " + locale
}

// fallbackEngine is whatever can speak without piper.
func fallbackEngine() *Engine {
	for i := range engines {
		if !exe.Has(engines[i].Command) {
			continue
		}

		if engines[i].NeedsEngine && !anyVoiceInstalled() {
			continue
		}

		return &engines[i]
	}

	return nil
}

/*
 * VoiceKind says which of the three a voice id is: robot, man or woman.
 *
 * So that "what are you set to" can be answered in the words the choice was
 * made in. The stored setting is a file path or an engine's own name, which is
 * the right thing to store and the wrong thing to say out loud.
 */
func VoiceKind(id string) string {
	if id == "" {
		return ""
	}

	if id == RobotID {
		return "robot"
	}

	for _, v := range Voices() {
		if v.ID == id || v.Path == id {
			if v.Sex != "" {
				return v.Sex
			}

			return v.Name
		}
	}

	return ""
}
