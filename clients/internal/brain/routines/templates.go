package routines

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Kind is what a routine does when it runs.
type Kind string

const (
	// Mail counts the new mail the way the Mail screen sorts it and the
	// replies waiting for a yes. Reads only; nothing is opened or sent.
	Mail Kind = "mail"

	// Backup refreshes the copies of the memory in the places its person
	// chose for them (package copies). Nothing leaves those places.
	Backup Kind = "backup"

	// Learn reads the folders and drives it looks after, as the reading in
	// the background does, until it is through or its time is up.
	Learn Kind = "learn"

	// Ask is work in its person's own words, done as a task: every step
	// that changes something waits for its card, as anywhere else.
	Ask Kind = "ask"
)

// Kinds are every kind there is.
func Kinds() []Kind { return []Kind{Mail, Backup, Learn, Ask} }

// Heavy is work that waits for the quiet hours when its person set them:
// reading folders and work done by a model take minutes of a processor
// somebody may be using.
func (k Kind) Heavy() bool { return k == Learn || k == Ask }

// Known says whether k is a kind there is.
func (k Kind) Known() bool {
	for _, x := range Kinds() {
		if x == k {
			return true
		}
	}

	return false
}

// MostTime is how long one run may take before it is stopped.
func (k Kind) MostTime() time.Duration {
	switch k {
	case Mail:
		return 2 * time.Minute
	case Backup:
		return 10 * time.Minute
	default:
		return 30 * time.Minute
	}
}

// Limits on what a person may set up.
const (
	MostRoutines       = 20   // routines at once
	MostTitle          = 80   // characters in a name
	MostInstruction    = 1000 // characters in what an Ask routine is to do
	MostRunsKept       = 30   // runs kept per routine, the newest
	MostRunsShown      = 12   // runs on the screen
	MostRunsInProgress = 1    // runs at once, all routines together
)

// Routine is what a person set up, as the engine and the page see it.
type Routine struct {
	ID          int64     `json:"id"`
	Kind        Kind      `json:"kind"`
	Template    string    `json:"template,omitempty"`
	Title       string    `json:"title"`
	Instruction string    `json:"instruction,omitempty"`
	Schedule    Schedule  `json:"schedule"`
	On          bool      `json:"on"`
	Made        time.Time `json:"made"`

	// Handled is the run it last took care of (ran, skipped or caught up).
	Handled time.Time `json:"handled,omitempty"`
}

// Check is the routine as it is kept, or the first thing about it that
// could not be meant.
func Check(r Routine) (Routine, error) {
	if !r.Kind.Known() {
		return Routine{}, problem("kind", "that is not something a routine can do")
	}

	r.Title = strings.Join(strings.Fields(r.Title), " ")
	if r.Title == "" {
		return Routine{}, problem("title", "a routine needs a name")
	}

	if utf8.RuneCountInString(r.Title) > MostTitle {
		return Routine{}, problem("titleLong", "a name is at most 80 characters")
	}

	r.Instruction = strings.TrimSpace(r.Instruction)

	if r.Kind == Ask {
		if r.Instruction == "" {
			return Routine{}, problem("instruction", "say what it is to do each time")
		}

		if utf8.RuneCountInString(r.Instruction) > MostInstruction {
			return Routine{}, problem("instructionLong", "what it is to do is at most 1000 characters")
		}
	} else {
		// The built-in kinds do what they do: no words of their own.
		r.Instruction = ""
	}

	s, err := r.Schedule.Clean()
	if err != nil {
		return Routine{}, err
	}

	r.Schedule = s

	return r, nil
}

// Template is a routine ready to be set up, in both languages.
type Template struct {
	ID       string   `json:"id"`
	Kind     Kind     `json:"kind"`
	Schedule Schedule `json:"schedule"`

	Title   string `json:"title"`
	TitleBG string `json:"title_bg"`

	// What is the one line the page shows under the name: what it does,
	// and what it will never do without a yes.
	What   string `json:"what"`
	WhatBG string `json:"what_bg"`

	// Instruction is what an Ask routine is given to do, in each language.
	Instruction   string `json:"instruction,omitempty"`
	InstructionBG string `json:"instruction_bg,omitempty"`

	// Pro marks a template that comes with PN Scripts Assistant Pro: one
	// is set up only while Pro is active (brain.AddRoutine), and a routine
	// made from one stays its person's when Pro ends.
	Pro bool `json:"pro,omitempty"`
}

// Templates are the routines ready to be set up, in the order shown.
func Templates() []Template {
	return []Template{
		{
			ID: "contract-renewals", Kind: Ask,
			Schedule: Schedule{Repeat: Weekly, Days: []int{1}, At: "09:00"},
			Title:    "Remind me of contract renewals", TitleBG: "Напомни за подновявания на договори",
			What:   "Looks through your contracts for ones that end or renew in the next 30 days and sets a reminder a week before each. It changes no document.",
			WhatBG: "Преглежда договорите ви за такива, които изтичат или се подновяват в следващите 30 дни, и записва напомняне седмица преди всеки. Не променя документи.",
			Instruction: "Look through my documents for contracts that end, renew or must be cancelled within the next 30 days. " +
				"For each one, name the contract, the date and what has to be done, and set a reminder a week before that date. " +
				"Change no document and send nothing.",
			InstructionBG: "Прегледай документите ми за договори, които изтичат, подновяват се или трябва да се прекратят в следващите 30 дни. " +
				"За всеки назови договора, датата и какво трябва да се направи и запиши напомняне една седмица преди датата. " +
				"Не променяй документи и не изпращай нищо.",
		},
		{
			ID: "memory-backup", Kind: Backup,
			Schedule: Schedule{Repeat: Weekly, Days: []int{0}, At: "20:00"},
			Title:    "Back up the memory every week", TitleBG: "Резервно копие на паметта всяка седмица",
			What:   "Refreshes the copies of the memory in the places you chose for them. They stay sealed.",
			WhatBG: "Обновява копията на паметта на местата, които сте избрали за тях. Остават запечатани.",
		},
		{
			ID: "learn-documents", Kind: Learn,
			Schedule: Schedule{Repeat: Daily, At: "21:00"},
			Title:    "Learn the new documents in the folders", TitleBG: "Научи новите документи в папките",
			What:   "Reads what is new in the folders it looks after. What it learns waits for you in Memory.",
			WhatBG: "Прочита новото в папките, които следи. Наученото чака вашето одобрение в „Памет“.",
		},
		{
			ID: "mail-summary", Kind: Mail,
			Schedule: Schedule{Repeat: Daily, At: "08:00"},
			Title:    "Morning mail summary", TitleBG: "Сутрешен преглед на пощата",
			What:   "A short count of the new mail and of the replies waiting for your yes. Nothing is sent.",
			WhatBG: "Кратко обобщение на новите писма и на отговорите, които чакат вашето „да“. Нищо не се изпраща.",
		},
	}
}

// AllTemplates are the free templates and then the Pro ones.
func AllTemplates() []Template { return append(Templates(), ProTemplates()...) }

// TemplateByID is the template with that id, free or Pro.
func TemplateByID(id string) (Template, bool) {
	for _, t := range AllTemplates() {
		if t.ID == id {
			return t, true
		}
	}

	return Template{}, false
}

// FromTemplate is a routine made from a template in a language.
func FromTemplate(t Template, lang string) Routine {
	r := Routine{Kind: t.Kind, Template: t.ID, Title: t.Title, Instruction: t.Instruction, Schedule: t.Schedule, On: true}

	if lang == "bg" {
		r.Title, r.Instruction = t.TitleBG, t.InstructionBG
	}

	if r.Kind != Ask {
		r.Instruction = ""
	}

	return r
}

// WhatOf is the line under a routine's name: its template's, or for work in
// a person's own words, those words.
func WhatOf(r Routine, lang string) string {
	if t, ok := TemplateByID(r.Template); ok && t.Kind == r.Kind && r.Kind != Ask {
		if lang == "bg" {
			return t.WhatBG
		}

		return t.What
	}

	for _, t := range AllTemplates() {
		if t.Kind == r.Kind && r.Kind != Ask {
			if lang == "bg" {
				return t.WhatBG
			}

			return t.What
		}
	}

	return r.Instruction
}
