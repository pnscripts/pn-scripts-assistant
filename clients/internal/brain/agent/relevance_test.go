package agent

import (
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
)

func allTools() []llm.ToolSpec {
	names := []string{
		"read_file", "write_file", "list_directory", "search_files",
		"web_search", "fetch_url", "run_command", "remind_me",
		"list_models", "look_at_screen", "list_windows", "set_appearance",
		"set_device", "list_devices", "set_wake_word",
	}

	out := make([]llm.ToolSpec, 0, len(names))
	for _, n := range names {
		out = append(out, llm.ToolSpec{Name: n})
	}

	return out
}

func offered(specs []llm.ToolSpec) map[string]bool {
	got := map[string]bool{}
	for _, s := range specs {
		got[s.Name] = true
	}

	return got
}

/*
 * A question about a website is not offered the tools for reading a screen or
 * listing models.
 *
 * How well a model chooses among tools falls off sharply with its size, and
 * thirty-one is a lot to choose between. Asked what it thought of a website,
 * the small model here called list_models — not a near miss — and before that
 * look_at_screen, which spent seven minutes reading a desktop that could never
 * have held the answer.
 */
func TestAWebsiteQuestionIsNotOfferedTheScreen(t *testing.T) {
	got := offered(Choosing{}.choose(allTools(), "what do you think about pnscripts.com?", nil))

	for _, wrong := range []string{"look_at_screen", "list_models", "list_windows", "set_device"} {
		if got[wrong] {
			t.Errorf("%s was offered for a question about a website", wrong)
		}
	}

	// And the ones that can actually answer it are still there.
	for _, needed := range []string{"web_search", "fetch_url"} {
		if !got[needed] {
			t.Errorf("%s was withheld, so the site cannot be looked at", needed)
		}
	}
}

// Asked for directly, a housekeeping tool is offered as normal.
func TestHousekeepingToolsAppearWhenAskedFor(t *testing.T) {
	got := offered(Choosing{}.choose(allTools(), "which models are installed?", nil))

	if !got["list_models"] {
		t.Error("list_models was withheld from a question about models")
	}

	screen := offered(Choosing{}.choose(allTools(), "what is on my screen right now?", nil))

	if !screen["look_at_screen"] {
		t.Error("look_at_screen was withheld from a question about the screen")
	}
}

/*
 * The tools that only look are never filtered.
 *
 * Guessing wrongly here produces the worse failure: the right tool was never
 * offered, and the brain reports it cannot do something it can do perfectly
 * well. Reading, listing and searching therefore stay on the list whatever was
 * asked — none of them changes anything, so offering one needlessly costs a
 * moment and nothing else.
 *
 * Writing a file and running a command used to be on this list, and that was
 * wrong. They change the machine, they stop the turn for approval, and a small
 * model reaches for them unprompted: "say hello in four words" produced a
 * request to create a file, and the greeting was never answered. Those are
 * offered when somebody asks for them, and tested separately.
 */
func TestTheToolsThatOnlyLookAreAlwaysOffered(t *testing.T) {
	for _, message := range []string{
		"what do you think about pnscripts.com?",
		"good morning",
		"which models are installed?",
	} {
		got := offered(Choosing{}.choose(allTools(), message, nil))

		for _, always := range []string{
			"read_file", "list_directory", "search_files",
			"web_search", "fetch_url", "remind_me",
		} {
			if !got[always] {
				t.Errorf("%s was withheld for %q", always, message)
			}
		}
	}
}

/*
 * Nothing offers to drive the keyboard unless somebody asked it to.
 *
 * Asked "do you listen every time that I call you", the small model proposed
 * typing "Press Return" into whatever window happened to be focused. Nothing
 * in that question implies touching the keyboard, and the approval prompt it
 * produced is worse than no prompt at all: a stream of confirmations for
 * things nobody asked for teaches its owner to approve without reading, which
 * is the one habit these confirmations exist to prevent.
 */
func TestNothingOffersToTypeUnlessAsked(t *testing.T) {
	driving := []string{"type_text", "click", "scroll", "open_app"}

	all := append(allTools(), llm.ToolSpec{Name: "type_text"},
		llm.ToolSpec{Name: "click"}, llm.ToolSpec{Name: "scroll"})

	for _, innocent := range []string{
		"do you listen every time that I call you",
		"what do you think about that",
		"how are you today",
		"what is the weather in Sofia",
	} {
		got := offered(Choosing{}.choose(all, innocent, nil))

		for _, risky := range driving {
			if got[risky] {
				t.Errorf("%s was offered for %q, which asks for nothing of the sort",
					risky, innocent)
			}
		}
	}

	// And when somebody does ask, it is there.
	if !offered(Choosing{}.choose(all, "type my email address into that box", nil))["type_text"] {
		t.Error("type_text was withheld from somebody asking it to type")
	}

	if !offered(Choosing{}.choose(all, "click the save button", nil))["click"] {
		t.Error("click was withheld from somebody asking it to click")
	}
}

/*
 * A greeting is not offered the tools for changing the machine.
 *
 * "Say hello in four words" made the small model propose creating
 * /home/alex/greetings.txt, and the turn ended in an approval prompt instead
 * of an answer — so the question was never answered at all. Not a wrong answer
 * but no answer, arrived at by way of a confirmation nobody asked for.
 *
 * A model with thirty tools and a greeting in front of it will find something
 * to do with them. The prompt asks it not to; a three-billion-parameter model
 * does not reliably listen, and the list it is shown is the part that can be
 * relied on.
 */
func TestConversationIsNotOfferedTheToolsForChangingThings(t *testing.T) {
	all := append(allTools(),
		llm.ToolSpec{Name: "do_in_background"},
		llm.ToolSpec{Name: "list_background"},
		llm.ToolSpec{Name: "stop_background"},
		llm.ToolSpec{Name: "edit_file"})

	changing := []string{"write_file", "edit_file", "run_command",
		"do_in_background", "list_background", "stop_background"}

	for _, chat := range []string{
		"Say hello in four words.",
		"In two sentences, what can you help me with?",
		"good evening",
		"how are you today",
	} {
		got := offered(Choosing{}.choose(all, chat, nil))

		for _, risky := range changing {
			if got[risky] {
				t.Errorf("%s was offered for %q, which asks for nothing of the sort",
					risky, chat)
			}
		}
	}

	// Asked for plainly, they are there.
	for _, c := range []struct{ asked, want string }{
		{"write that down in a file", "write_file"},
		{"run the tests for me", "run_command"},
		{"what is still running in the background?", "list_background"},
	} {
		if !offered(Choosing{}.choose(all, c.asked, nil))[c.want] {
			t.Errorf("%s was withheld from %q, which plainly asks for it",
				c.want, c.asked)
		}
	}
}

// noCues is the ordinary case: nothing built in names its own cues, so every
// test here is about the housekeeping list rather than about skills.
func noCues(string) []string { return nil }

// machineTools is every tool that changes the machine or acts in another
// program, beside the ones that only look.
func machineTools() []llm.ToolSpec {
	out := allTools()
	for _, n := range []string{
		"edit_file", "type_text", "click", "scroll", "open_app",
		"do_in_background", "list_background", "stop_background",
		"decide_waiting", "list_waiting",
	} {
		out = append(out, llm.ToolSpec{Name: n})
	}

	return out
}

/*
 * Asked in Bulgarian, the tools for changing the machine are offered too.
 *
 * Their cues were English words only, so „Запиши файл notes.txt с
 * покупките" was offered no tool at all and the assistant could only say it
 * cannot write files, while the same request in English was offered
 * write_file. Each request here was offered nothing before the Bulgarian cues.
 */
func TestABulgarianRequestIsOfferedTheToolItAsksFor(t *testing.T) {
	for _, c := range []struct{ asked, want string }{
		{"Запиши файл notes.txt с покупките", "write_file"},
		{"Запази това в бележки.txt", "write_file"},
		{"Редактирай notes.txt и махни млякото", "edit_file"},
		{"Поправи грешката в config.yaml", "edit_file"},
		{"Изпълни командата ls в терминала", "run_command"},
		{"Пусни тестовете", "run_command"},
		{"Прави го на заден план, докато аз чета", "do_in_background"},
		{"Какво още върви на заден план?", "list_background"},
		{"Спри задачата, която върви", "stop_background"},
		{"Въведи имейла ми в това поле", "type_text"},
		{"Попълни формуляра с името ми", "type_text"},
		{"Щракни върху Изпрати", "click"},
		{"Натисни бутона Запази", "click"},
		{"Превърти страницата надолу", "scroll"},
		{"Отвори Firefox", "open_app"},
		{"Стартирай калкулатора", "open_app"},
		{"ОТВОРИ FIREFOX", "open_app"},
		{"Одобри това, което чака", "decide_waiting"},
		{"Какво чака одобрение от мен?", "list_waiting"},
		{"Одобрявам го", "decide_waiting"},
		{"Покажи чакащите решения", "list_waiting"},
		{"Отвори Firefox, моля.", "open_app"},
		{"Спри!", "stop_background"},
		{"Изпълни ls в командния ред", "run_command"},
		{"Пусни го в терминала", "run_command"},
		{"Обнови README.md", "edit_file"},
	} {
		if !offered(Choosing{}.choose(machineTools(), c.asked, nil))[c.want] {
			t.Errorf("%s was withheld from %q, which plainly asks for it", c.want, c.asked)
		}
	}
}

/*
 * A Bulgarian greeting is not offered them either.
 *
 * The same guard as „Say hello in four words": Bulgarian cue words are stems
 * matched inside words, so a stem that is too short would offer a file write
 * or a click to a conversation, and the turn would end in an approval nobody
 * asked for instead of an answer.
 */
func TestBulgarianConversationIsNotOfferedTheToolsForChangingThings(t *testing.T) {
	changing := []string{"write_file", "edit_file", "run_command",
		"do_in_background", "list_background", "stop_background",
		"type_text", "click", "scroll", "open_app", "decide_waiting", "list_waiting"}

	for _, chat := range []string{
		"Кажи здравей с четири думи.",
		"С две изречения, с какво можеш да ми помогнеш?",
		"Добър вечер",
		"Как си днес?",
		"Слушаш ли всеки път, когато те повикам?",
		"Какво мислиш за това?",
		"Какво е времето в София?",
		"Здравей, разкажи ми виц",
		"Благодаря, това е всичко",
		// Each of these holds a form of a word a cue was cut from (review of 1.3.1).
		"Почакай малко, ще помисля.",
		"Чакам автобуса.",
		"Утре съм в командировка.",
		"Купих си нова конзола.",
		"Кой е изпълнителят на тази песен?",
		"Стигнахме на летищен терминал 2.",
		"Какво мислиш за промените в климата?",
		"Оправих се от настинката.",
		"Запазих маса в ресторанта.",
		"Ще ти пиша по-късно.",
		"Отворих прозореца, горещо е.",
		"Отменихме срещата.",
		"Редактирах снимките от почивката.",
		"Попълних анкетата вчера.",
		"Отборът ни е страхотна команда.",
	} {
		got := offered(Choosing{}.choose(machineTools(), chat, nil))

		for _, risky := range changing {
			if got[risky] {
				t.Errorf("%s was offered for %q, which asks for nothing of the sort",
					risky, chat)
			}
		}
	}
}

// housekeepingTools is every tool about the program itself and the
// organisation's own, besides the ones that only look.
func housekeepingTools() []llm.ToolSpec {
	out := allTools()
	for _, n := range []string{
		"hire_agent", "confirm_hire", "plan_project", "start_project", "inspect_project",
		"check_requirements", "install_requirement", "game_engines", "game_docs",
		"game_check", "game_build", "list_integrations", "activate_integration",
		"read_integration", "acquire_integration",
	} {
		out = append(out, llm.ToolSpec{Name: n})
	}

	return out
}

/*
 * Asked in Bulgarian, the tools about the program itself are offered too.
 *
 * After the machine tools learnt Bulgarian, these still had English cues
 * only: „Какво има на екрана ми?" was offered no look_at_screen and the
 * assistant could only say it cannot see the screen, while "what is on my
 * screen?" was offered it. Each request here was withheld its tool before
 * the Bulgarian cues, but three the lists already knew („наеми",
 * „постоянно", „инсталирай"), kept so they stay known.
 */
func TestABulgarianRequestIsOfferedTheHousekeepingToolItAsksFor(t *testing.T) {
	for _, c := range []struct{ asked, want string }{
		{"Какви модели са инсталирани?", "list_models"},
		{"Кой модел ползваш?", "list_models"},
		{"Смени цвета на тъмна тема", "set_appearance"},
		{"Включи тъмния режим", "set_appearance"},
		{"Искам друг външен вид", "set_appearance"},
		{"Искам да те наричам Мира", "set_wake_word"},
		{"Как се казваш?", "set_wake_word"},
		{"Включи лампата в хола", "set_device"},
		{"Изгаси осветлението", "set_device"},
		{"Включи светлината в кухнята", "set_device"},
		{"Кои устройства имам вкъщи?", "list_devices"},
		{"Какво има на екрана ми?", "look_at_screen"},
		{"Погледни този прозорец", "look_at_screen"},
		{"КАКВО ИМА НА ЕКРАНА?", "look_at_screen"},
		{"Кои прозорци са отворени?", "list_windows"},
		{"Наеми специалист по счетоводство", "hire_agent"},
		{"Нужен ми е експерт по Godot", "hire_agent"},
		{"Само за тази задача, не постоянно", "confirm_hire"},
		{"Направи ми игра за космоса", "plan_project"},
		{"Напиши роман за дракони", "plan_project"},
		{"Започни проекта", "start_project"},
		{"Разгледай папката на проекта", "inspect_project"},
		{"Какво е нужно, за да тръгне това?", "check_requirements"},
		{"Инсталирай Godot", "install_requirement"},
		{"Кои двигатели за игри имам?", "game_engines"},
		{"Покажи документацията за играта", "game_docs"},
		{"Провери играта", "game_check"},
		{"Изнеси играта за Windows", "game_build"},
		{"Кои интеграции имам?", "list_integrations"},
		{"Включи интеграцията за пощата", "activate_integration"},
		{"Прочети от интеграцията", "read_integration"},
		{"Намери ми приставка за календара", "acquire_integration"},
	} {
		if !offered(Choosing{}.choose(housekeepingTools(), c.asked, nil))[c.want] {
			t.Errorf("%s was withheld from %q, which plainly asks for it", c.want, c.asked)
		}
	}
}

/*
 * A Bulgarian conversation is not offered them either.
 *
 * The same guard as for the machine tools: the Bulgarian cues are stems
 * matched inside words, so each conversation here holds a word one of them
 * could hide in if it were cut too short („системата" holds „тема",
 * „изключително" holds „изключи", „показваш" holds „казваш", „романтичен"
 * holds „роман", „повикам" holds „викам").
 */
func TestBulgarianConversationIsNotOfferedTheHousekeepingTools(t *testing.T) {
	quiet := []string{"list_models", "set_appearance", "set_wake_word", "set_device",
		"list_devices", "look_at_screen", "list_windows",
		"hire_agent", "confirm_hire", "plan_project", "start_project", "inspect_project",
		"check_requirements", "install_requirement", "game_engines", "game_docs",
		"game_check", "game_build", "list_integrations", "activate_integration",
		"read_integration", "acquire_integration"}

	for _, chat := range []string{
		"Кажи здравей с четири думи.",
		"С две изречения, с какво можеш да ми помогнеш?",
		"Добър вечер",
		"Как си днес?",
		"Слушаш ли всеки път, когато те повикам?",
		"Какво мислиш за това?",
		"Какво е времето в София?",
		"Здравей, разкажи ми виц",
		"Благодаря, това е всичко",
		"Как работи системата на гласуване?",
		"Това е изключително интересно!",
		"Показваш ли ми как се прави баница?",
		"Обичам романтичните филми",
		"Цветята в градината цъфтят",
		"Мога ли да те попитам нещо?",
		"Колко е часът?",
		"Давай да поговорим за нещо друго",
		"Светлината днес е прекрасна.",
	} {
		got := offered(Choosing{}.choose(housekeepingTools(), chat, nil))

		for _, tool := range quiet {
			if got[tool] {
				t.Errorf("%s was offered for %q, which asks for nothing of the sort",
					tool, chat)
			}
		}
	}
}

/*
 * A cue written with a space on both sides is a whole word.
 *
 * The Bulgarian imperative is the stem of the past tense: „оправи" sits in
 * „оправих", so those cues match the word alone, whatever stands beside it.
 */
func TestAWholeWordCueMatchesOnlyTheWord(t *testing.T) {
	cue := []string{" оправи "}
	for _, text := range []string{"оправи го!", "моля, оправи.", "оправи", "„оправи“ това", "оправи\nфайла"} {
		if !mentions(text, cue) {
			t.Errorf("%q holds the word оправи and was not matched", text)
		}
	}
	for _, text := range []string{"оправих се", "поправи го", "оправията", ""} {
		if mentions(text, cue) {
			t.Errorf("%q was matched by the whole word оправи", text)
		}
	}
	if !mentions("запазих", []string{"запаз"}) {
		t.Error("a cue without spaces stopped matching inside words")
	}
}
