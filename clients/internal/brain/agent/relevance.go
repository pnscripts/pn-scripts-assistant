package agent

import (
	"regexp"
	"strings"
	"unicode"
)

/*
 * Offering a small model a short list of tools rather than every one.
 *
 * Thirty-one tools is a lot to choose between, and how well a model chooses
 * falls off sharply with size. Asked what it thought of a website, a
 * three-billion-parameter model here called list_models — not a near miss, a
 * tool with nothing to do with the question — and earlier the same question
 * produced look_at_screen, seven minutes of reading a desktop that could not
 * have held the answer.
 *
 * Sharpening the descriptions helped and did not fix it, because the problem
 * is not that any one description is unclear. It is that thirty-one plausible
 * options is a harder problem than the model can reliably solve, and every
 * irrelevant one is another chance to go wrong.
 *
 * So the obvious mismatches are dropped before the model ever sees them. Only
 * the obvious ones: a filter that guesses too confidently produces the worse
 * failure, where the right tool was never offered and the brain says it cannot
 * do something it can. When in doubt the tool stays.
 */

// mentionsSomewhere matches a domain or URL named in the message.
var mentionsSomewhere = regexp.MustCompile(
	`\b(?:[a-zA-Z0-9][a-zA-Z0-9-]*\.)+(?:com|net|org|io|dev|local|bg|co|uk|app|sh|me|ai)\b`)

/*
 * housekeeping are tools about the program itself.
 *
 * Nobody asks after these in passing; they are the subject of a request or
 * they are not wanted. Offered to every turn they are pure distraction, and
 * list_models was picked for a question about a website.
 */
var housekeeping = map[string][]string{
	/*
	 * These carry Bulgarian too, by the same rule as the machine tools below:
	 * stems that never sit inside an ordinary word. Not „тема", which is in
	 * „системата"; not „изключи", which is in „изключително"; not „казваш"
	 * alone, which is in „показваш"; not „викам", which is in „повикам".
	 */
	"list_models": {"model", "models", "llm", "ollama", "модел"},
	"set_appearance": {"colour", "color", "theme", "appearance", "look",
		"цвят", "цвета", "цветов", "тъмн", "светла тема", "светлата тема", "светъл режим",
		"светлия режим", "външен вид", "външния вид", "изглед", "оформлени"},
	"set_wake_word": {"wake", "name", "call you", "called",
		"наричам", "се казваш", "името ти", "да те викам", "събужд"},
	"set_device": {"device", "light", "lamp", "switch", "plug",
		"устройств", "ламп", "крушк", "осветлени", "щепсел",
		"включи светлината", "изгаси светлината", "загаси светлината", "пусни светлината", "светлината в"},
	"list_devices": {"device", "light", "lamp", "switch", "plug",
		"устройств", "ламп", "крушк", "осветлени", "щепсел",
		"включи светлината", "изгаси светлината", "загаси светлината", "пусни светлината", "светлината в"},
	"look_at_screen": {"screen", "window", "showing", "display", "see this", "on my",
		"екран", "прозор", "дисплей", "монитор", "какво виждаш"},
	"list_windows": {"screen", "window", "open", "showing",
		"екран", "прозор", "отворен"},

	/*
	 * Driving the machine — the riskiest tools here, and the ones a small
	 * model reaches for most carelessly.
	 *
	 * Asked "do you listen every time that I call you", it proposed typing
	 * "Press Return" into whatever happened to be focused. Nothing about that
	 * question implies touching the keyboard, and the approval prompt it
	 * produced is worse than useless: it trains its owner to approve things
	 * without reading them.
	 *
	 * These are offered only when the request plainly asks for them, which is
	 * how somebody actually asks for them — "type this", "click that", "open
	 * Firefox". Never as a guess.
	 *
	 * Each list carries its Bulgarian words as well: through 1.3.0 it held
	 * English only, and „Запиши файл notes.txt с покупките" was offered no
	 * tool at all. The Bulgarian words are stems matched inside words, as
	 * strings.Contains on the lowered message matches them (never a regexp
	 * with \b, which is ASCII only), so each is long enough not to appear
	 * inside an ordinary word of conversation: "пиш" would offer a file write
	 * to „пишеш ли ми", "чет" to every „четири".
	 *
	 * A Bulgarian command is mostly an imperative, and the imperative is the
	 * stem of the past tense and of the nouns made from it: „оправи" sits in
	 * „Оправих се от настинката", „изпълни" in „изпълнителят", „запази" in
	 * „Запазих маса", „чака" in „Почакай малко" (review of 1.3.1). Those are
	 * written with a space on both sides, " оправи ", and match the whole
	 * word only (see mentions). „оправи" is also "he fixed": „Той оправи
	 * колата" tells of the past, so a word that is a past tense as well
	 * (pastAlike) counts only where a command stands. Words that named the
	 * subject loosely went too (review of 1.3.1): „фонов" was in „фонова
	 * музика", „бутон" in „бутона на асансьора", „файл" in „профайла";
	 * „междувременно" and „докато аз" tell a story as readily as they ask for
	 * one, and every Bulgarian click is asked for with its verb. „чакащ" was
	 * in „много чакащи": decide_waiting is asked for with a decision.
	 * „команд" and „конзол" are gone: „команда" is also a team, „конзола" a
	 * games console; the command line and the terminal are named by what is
	 * said about them.
	 */
	/*
	 * Changing things on the machine, which nothing conversational needs.
	 *
	 * "Say hello in four words" made the small model propose creating
	 * /home/alex/greetings.txt, and the turn ended in an approval prompt
	 * instead of an answer — so the question was never answered at all. That
	 * is the worst version of this fault: not a wrong answer but no answer,
	 * reached by way of a confirmation nobody asked for.
	 *
	 * A model with thirty tools and a greeting in front of it will find
	 * something to do with them. The prompt asks it not to; a
	 * three-billion-parameter model does not reliably listen, and the list it
	 * is shown is the part that can be relied on.
	 */
	"write_file": {"write", "save", "create", "file", "note down", "put that in",
		" запиши ", " запишете ", " запази ", " запазете ", " съхрани ", " създай ",
		" файл ", " файла ", " файлът ", " файлове ", " файловете "},
	"edit_file": {"edit", "change", "replace", "fix", "update", "modify",
		" редактирай ", " редактирайте ", " промени ", " смени ", " замени ", " поправи ", " оправи ",
		" обнови ", " актуализирай "},
	"run_command": {"run", "execute", "command", "terminal", "shell", "install",
		" изпълни ", " изпълнете ", " пусни ", "командния ред", "команден ред", "в терминала", "в конзолата",
		" инсталирай "},

	"do_in_background": {"background", "meanwhile", "while you", "later", "keep going",
		"заден план", "фонов режим", " фоново ", "докато ти", " продължавай "},
	"list_background": {"background", "running", "jobs", "still going", "progress",
		"заден план", "фонов режим", " фоново ", "още върви", "върви още", "още работи", "напредък", "прогрес"},
	"stop_background": {"stop", "cancel", "abort", "kill",
		" спри ", " отмени ", " прекрати ", " прекъсни "},

	"type_text": {"type", "typing", "write in", "enter", "fill in", "input",
		" въведи ", " впиши ", " попълни ", " напиши в ", " напечатай "},
	"click": {"click", "press", "button", "tap", "select",
		" кликни ", " щракни ", " цъкни ", " натисни ", " докосни "},
	"scroll": {"scroll", "page down", "page up", "scroll down", "scroll up",
		" превърти ", "скрол", "страница надолу", "страница нагоре"},
	"open_app": {"open", "launch", "start ", "run ",
		" отвори ", " стартирай ", " пусни "},
	"use_program": {"resize", "convert", "pixels", "imagemagick", "ffmpeg", "gimp", "libreoffice",
		"as a pdf", "to pdf", "as pdf", "as an mp3", "to mp3",
		" преоразмери ", " преоразмерете ", " конвертирай ", " конвертирайте ", " преобразувай ", " преобразувайте ",
		" пиксела ", " пиксели ", "като pdf", "в pdf", "като mp3", "в mp3"},
	"decide_waiting": {"waiting", "approve", "decision", " одобри ", " одобрявам ",
		" отхвърли чакащото ", " отхвърли чакащите ", " откажи чакащото ", " откажи чакащите "},
	"list_waiting": {"waiting", "approve", "decision", " чакащо ", " чакащото ", " чакащите ", " чака ",
		"одобрени", " одобря ", " одобриш "},

	/*
	 * The organisation's own: hiring, projects, engines, integrations.
	 *
	 * Each named by its own name as well, because a task's step is written
	 * as "check it with game_check" and that has to be enough to offer it.
	 */
	"hire_agent": {"hire", "expert", "specialist", "someone who", "somebody who", "hire_agent",
		"наеми", "назначи", "експерт", "специалист"},
	"confirm_hire": {"hire", "permanent", "one task", "task only", "confirm_hire",
		"постоянно", "само за задачата", "за тази задача", "за една задача"},
	"plan_project": {"make me", "build me", "create a", "make a", "build a", "game", "project", "novel", "book", " api", "website", "plan the", "plan_project",
		"игр", "проект", "роман ", "романа", "романи", "книг", "сайт", "приложение", "планирай"},
	"start_project": {"start", "go ahead", "project", "start_project",
		"започни", "започвай", "проект"},
	"inspect_project": {"folder", "project", "directory", "inspect", "inspect_project",
		"папк", "проект", "директори", "разгледай"},
	"check_requirements": {"need", "install", "requirement", "installed", "version", "engine", "check_requirements",
		"нужн", "изискван", "инсталир", "верси", "енджин", "двигател"},
	"install_requirement": {"install", "install_requirement",
		"инсталирай", "инсталирам", "инсталиране"},
	"game_engines": {"game", "engine", "godot", "unity", "unreal", "three", "game_engines",
		"игр", "енджин", "двигател"},
	"game_docs": {"game", "godot", "three", "unity", "unreal", "documentation", "docs", "game_docs",
		"игр", "документаци"},
	"game_check": {"game", "godot", "three", "unity", "unreal", "game_check",
		"игр"},
	"game_build": {"game", "export", "smoke", "game_build",
		"игр", "експорт", "изнеси", "билд"},
	"list_integrations": {"integration", "mcp", "list_integrations",
		"интеграци", "конектор"},
	"activate_integration": {"integration", "mcp", "activate_integration",
		"интеграци", "конектор"},
	"read_integration": {"integration", "mcp", "read_integration",
		"интеграци"},
	"acquire_integration": {"integration", "mcp", "connector", "plugin", "acquire_integration",
		"интеграци", "конектор", "плъгин", "приставк"},
}

/*
 * pastAlike are the imperatives a cue names that are also a past tense.
 *
 * „Оправи" asks for a fix and „той оправи" says that he made one; „одобри"
 * is "approve" and "approved". Such a word is read as a command only where a
 * command stands (see heard.commands); everywhere else it tells of somebody
 * else, and the tool for changing things is not offered.
 */
var pastAlike = map[string]bool{
	"оправи": true, "поправи": true, "промени": true, "смени": true, "замени": true,
	"обнови": true, "одобри": true, "отхвърли": true, "запази": true, "съхрани": true,
	"изпълни": true, "отвори": true, "отмени": true, "прекрати": true, "попълни": true,
	"превърти": true,
}

/*
 * leads are the words a command may stand behind: „моля, оправи", „сега
 * оправи", „хайде оправи". Only words that ask: „веднага", „пак",
 * „отново", „също", „просто" and „първо" tell a story just as well („Шефът
 * веднага одобри", „Той отново оправи колата"), so they are not leads
 * (review of 1.3.2).
 */
var leads = map[string]bool{
	"моля": true, "сега": true, "хайде": true, "айде": true, "ей": true,
}

// joiners join a command to the one before it: „отвори файла и оправи
// грешката". Behind one of them a word is a command only when a command
// came first; „Тя отвори вратата и оправи леглото" has none.
var joiners = map[string]bool{"и": true, "после": true, "тогава": true, "а": true, "или": true}

/*
 * imperatives are the first words of the whole-word cues that are
 * imperatives, by their Bulgarian endings (-и, -й, -ете, -йте): what a
 * joiner looks back for.
 */
var imperatives = func() map[string]bool {
	out := map[string]bool{}

	for _, cues := range housekeeping {
		for _, cue := range cues {
			if !whole(cue) {
				continue
			}

			first := strings.Fields(cue)[0]
			if strings.HasSuffix(first, "и") || strings.HasSuffix(first, "й") ||
				strings.HasSuffix(first, "ете") || strings.HasSuffix(first, "йте") {
				out[first] = true
			}
		}
	}

	return out
}()

/*
 * mentions reports whether any of the cues appears in the message.
 *
 * A cue with a space on both sides, " оправи ", is a whole word: „Оправи
 * го!" and „оправи." match it and „Оправих" does not. A whole word that is
 * a past tense as well matches only where it is read as a command. Any
 * other cue is looked for as it is written, inside words too.
 */
func mentions(text string, cues []string) bool {
	var said *heard

	for _, cue := range cues {
		if cue == "" {
			continue
		}

		if whole(cue) {
			if said == nil {
				said = hear(text)
			}

			if said.holds(strings.Fields(cue)) {
				return true
			}

			continue
		}

		if strings.Contains(text, cue) {
			return true
		}
	}

	return false
}

// whole reports whether a cue is a whole word or words: a space on both
// sides.
func whole(cue string) bool {
	return len(cue) > 2 && strings.HasPrefix(cue, " ") && strings.HasSuffix(cue, " ")
}

/*
 * heard is a message as its words: for each, whether a clause begins before
 * it (the start, a line break, any punctuation but a hyphen or an
 * apostrophe) and whether it is read as a command.
 */
type heard struct {
	words   []string
	begins  []bool
	command []bool
}

func hear(text string) *heard {
	h := &heard{}

	var word []rune

	begins := true

	keep := func() {
		if len(word) == 0 {
			return
		}

		h.words = append(h.words, string(word))
		h.begins = append(h.begins, begins)
		word = word[:0]
		begins = false
	}

	for _, r := range text {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			word = append(word, r)
		case r == '\n' || r == '\r':
			keep()
			begins = true
		case unicode.IsSpace(r):
			keep()
		default:
			keep()

			if r != '-' && r != '\'' && r != '’' {
				begins = true
			}
		}
	}

	keep()

	h.command = h.commands()

	return h
}

/*
 * commands reads each imperative as a command or not.
 *
 * One that is not a past tense as well is always a command. One that is, is
 * a command at the start of a clause (and not asked about: „Оправи ли
 * колата?" is "did he fix the car?"), behind a lead word, or behind a joiner
 * when a command came before it. „Той оправи колата", „Кой промени
 * паролата?" and „Вчера майка ми попълни декларацията" are not.
 */
func (h *heard) commands() []bool {
	out := make([]bool, len(h.words))
	before := false

	for i, w := range h.words {
		if !imperatives[w] && !pastAlike[w] {
			continue
		}

		is := true

		if pastAlike[w] {
			asked := i+1 < len(h.words) && h.words[i+1] == "ли" && !h.begins[i+1]

			joined := !h.begins[i] && i > 0 && (joiners[h.words[i-1]] ||
				h.words[i-1] == "това" && i > 1 && h.words[i-2] == "след" && !h.begins[i-1])

			is = !asked && (h.begins[i] ||
				!h.begins[i] && i > 0 && leads[h.words[i-1]] ||
				joined && before)
		}

		if is {
			out[i] = true
			before = true
		}
	}

	return out
}

// holds reports whether the words appear one after the other, the first
// read as a command when it is a past tense as well.
func (h *heard) holds(cue []string) bool {
	if len(cue) == 0 {
		return false
	}

	for i := 0; i+len(cue) <= len(h.words); i++ {
		match := true

		for j, part := range cue {
			if h.words[i+j] != part {
				match = false

				break
			}
		}

		if match && (!pastAlike[cue[0]] || h.command[i]) {
			return true
		}
	}

	return false
}
