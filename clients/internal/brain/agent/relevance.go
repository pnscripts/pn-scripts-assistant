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
	 * word only (see mentions). „команд" and „конзол" are gone: „команда" is
	 * also a team, „конзола" a games console; the command line and the
	 * terminal are named by what is said about them.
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
		" запиши ", " запишете ", " запази ", " запазете ", " съхрани ", " създай ", "файл"},
	"edit_file": {"edit", "change", "replace", "fix", "update", "modify",
		" редактирай ", " редактирайте ", " промени ", " смени ", " замени ", " поправи ", " оправи ",
		" обнови ", " актуализирай "},
	"run_command": {"run", "execute", "command", "terminal", "shell", "install",
		" изпълни ", " изпълнете ", " пусни ", "командния ред", "команден ред", "в терминала", "в конзолата",
		" инсталирай "},

	"do_in_background": {"background", "meanwhile", "while you", "later", "keep going",
		"заден план", "фонов", "междувременно", "докато ти", "докато аз", " продължавай "},
	"list_background": {"background", "running", "jobs", "still going", "progress",
		"заден план", "фонов", "още върви", "върви още", "още работи", "напредък", "прогрес"},
	"stop_background": {"stop", "cancel", "abort", "kill",
		" спри ", " отмени ", " прекрати ", " прекъсни "},

	"type_text": {"type", "typing", "write in", "enter", "fill in", "input",
		" въведи ", " впиши ", " попълни ", " напиши в ", " напечатай "},
	"click": {"click", "press", "button", "tap", "select",
		" кликни ", " щракни ", " цъкни ", " натисни ", "бутон", " докосни "},
	"scroll": {"scroll", "page down", "page up", "scroll down", "scroll up",
		" превърти ", "скрол", "страница надолу", "страница нагоре"},
	"open_app": {"open", "launch", "start ", "run ",
		" отвори ", " стартирай ", " пусни "},
	"decide_waiting": {"waiting", "approve", "decision", "чакащ", " одобри ", " одобрявам "},
	"list_waiting":   {"waiting", "approve", "decision", "чакащ", " чака ", "одобр"},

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
 * mentions reports whether any of the cues appears in the message.
 *
 * A cue with a space on both sides, " оправи ", is a whole word: it is
 * looked for in the message with every character that is not a letter or a
 * digit turned into a space and a space added at both ends, so „Оправи
 * го!" and „оправи." match it and „Оправих" does not. Any other cue is
 * looked for as it is written, inside words too.
 */
func mentions(text string, cues []string) bool {
	words := ""

	for _, cue := range cues {
		if cue == "" {
			continue
		}

		if len(cue) > 2 && strings.HasPrefix(cue, " ") && strings.HasSuffix(cue, " ") {
			if words == "" {
				words = " " + strings.Map(func(r rune) rune {
					if unicode.IsLetter(r) || unicode.IsDigit(r) {
						return r
					}

					return ' '
				}, text) + " "
			}

			if strings.Contains(words, cue) {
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
