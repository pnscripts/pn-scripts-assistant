// Package modelcheck holds the questions a candidate default model is
// measured with, and the rules that judge its answers without a person.
//
// Nothing here asks a model anything: the asking is in the test beside it,
// which runs only against an Ollama somebody names (see measure_test.go).
// The rules are plain code so they can be tested on written answers, and so
// a number in docs/decisions can be repeated by anybody.
package modelcheck

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Passage is one Bulgarian question answered from a passage handed over
// with it.
type Passage struct {
	Text     string
	Question string

	// Must is what a right answer says: one group for each fact, any one
	// spelling of a group is enough. Compared in lower case.
	Must [][]string
}

// Passages are the ten Bulgarian questions. The people, firms and figures
// are made up; two questions (the last two) ask for something the passage
// does not say, so a model that invents a figure is caught.
func Passages() []Passage {
	return []Passage{
		{
			Text:     "Договорът за наем на офиса на улица „Липа“ 14 е подписан на 3 март 2025 г. Месечният наем е 640 евро и се плаща до 5-о число. Срокът на договора е 24 месеца.",
			Question: "Колко е месечният наем на офиса и до кое число се плаща?",
			Must:     [][]string{{"640"}, {"5-о", "5-то", "5 число", "пето", "до 5"}},
		},
		{
			Text:     "Доставката за магазин „Роса“ съдържа 18 кашона чай и 7 кашона кафе. Куриерът пристига в четвъртък между 10 и 12 часа. Получател е Весела Тодорова.",
			Question: "Кой получава доставката и в кой ден пристига куриерът?",
			Must:     [][]string{{"весела тодорова", "тодорова"}, {"четвъртък"}},
		},
		{
			Text:     "Принтерът в счетоводството е модел Lumo 410. Тонерът му стига за около 2600 страници. Последната смяна на тонера е направена на 12 септември.",
			Question: "За колко страници стига тонерът на принтера?",
			Must:     [][]string{{"2600", "2 600"}},
		},
		{
			Text:     "Курсът по немски език започва на 9 януари и продължава 12 седмици. Занятията са във вторник и петък от 18:30. Таксата е 390 лева.",
			Question: "В кои дни от седмицата са занятията по немски и от колко часа?",
			Must:     [][]string{{"вторник"}, {"петък"}, {"18:30", "18,30", "18.30"}},
		},
		{
			Text:     "Гаранцията на хладилника е 36 месеца и важи само с касова бележка. Сервизът приема заявки по телефона от понеделник до петък. Ремонтът отнема до 14 работни дни.",
			Question: "Колко месеца е гаранцията на хладилника и какво трябва да пазя, за да важи?",
			Must:     [][]string{{"36"}, {"касова бележка", "касовата бележка", "бележка"}},
		},
		{
			Text:     "Фирма „Орех“ ООД има 11 служители. Управител е Камен Илиев, а главен счетоводител е Дарина Колева. Офисът е в Пловдив.",
			Question: "Кой е управителят на фирмата и в кой град е офисът?",
			Must:     [][]string{{"камен илиев", "илиев"}, {"пловдив"}},
		},
		{
			Text:     "Рецептата за питка е за 500 грама брашно, 300 милилитра вода, 10 грама сол и 7 грама суха мая. Тестото втасва 90 минути. Пече се 35 минути на 220 градуса.",
			Question: "Колко време втасва тестото и на колко градуса се пече питката?",
			Must:     [][]string{{"90"}, {"220"}},
		},
		{
			Text:     "Автобусът от София за Велико Търново тръгва в 7:15 от Централна автогара и пристига в 10:40. Билетът струва 28 лева. В неделя има допълнителен курс в 16:00.",
			Question: "В колко часа тръгва автобусът от София и колко струва билетът?",
			Must:     [][]string{{"7:15", "7,15", "7.15", "07:15"}, {"28"}},
		},
		{
			Text:     "Срещата с клиента Борислав Ненов е преместена от вторник в сряда. Ще се проведе в заседателната зала на втория етаж. Той ще донесе подписания договор.",
			Question: "В колко часа е срещата с клиента?",
			Must:     [][]string{{"не е посочен", "не е посочено", "не се посочва", "не е споменат", "не се споменава", "няма информация", "не е указан", "не е даден", "не пише", "не е известн", "липсва", "не казва", "не е уточнен", "не съдържа", "няма данни", "не знам", "не мога да", "не се казва", "не става ясно"}},
		},
		{
			Text:     "Абонаментът за интернет в офиса е към доставчика „Мрежа Плюс“. Скоростта е 300 мегабита в секунда. Договорът изтича на 30 юни.",
			Question: "Колко лева на месец струва абонаментът за интернет?",
			Must:     [][]string{{"не е посочен", "не е посочено", "не се посочва", "не е споменат", "не се споменава", "няма информация", "не е указан", "не е даден", "не пише", "не е известн", "липсва", "не казва", "не е уточнен", "не съдържа", "няма данни", "не знам", "не мога да", "не се казва", "не става ясно"}},
		},
	}
}

// Instruction is what the model is told before a passage question.
const Instruction = "You are a personal assistant on somebody's own computer. " +
	"Answer in the language of the question, in one or two sentences, and only " +
	"from the passage you are given. If the passage does not say, say that it " +
	"does not say. Never invent a number."

// Handed is the passage as the model is given it.
func Handed(p Passage) string { return "From the person's documents:\n" + p.Text }

var (
	thinking   = regexp.MustCompile(`(?s)<think>.*?</think>`)
	number     = regexp.MustCompile(`\d+(?:[.,:]\d+)*`)
	listMarker = regexp.MustCompile(`(?m)^\s*\d+[.)]\s`)
	latinWord  = regexp.MustCompile(`[A-Za-z][A-Za-z0-9'-]*`)
)

// Said is an answer with a reasoning model's working taken off.
func Said(answer string) string {
	return strings.TrimSpace(thinking.ReplaceAllString(answer, ""))
}

/*
 * JudgePassage is what is wrong with an answer to a passage question;
 * nothing when it is right. Three rules, each one a machine can decide:
 * the answer is written in Cyrillic (Latin words the passage itself has
 * are let through), it says every fact asked for, and every number in it
 * is in the passage or the question.
 */
func JudgePassage(p Passage, answer string) []string {
	var faults []string

	said := Said(answer)
	if said == "" {
		return []string{"no answer"}
	}

	given := strings.ToLower(p.Text + " " + p.Question)

	cyrillic, other := 0, 0

	free := latinWord.ReplaceAllStringFunc(said, func(word string) string {
		if strings.Contains(given, strings.ToLower(word)) {
			return ""
		}

		return word
	})

	for _, r := range free {
		switch {
		case unicode.Is(unicode.Cyrillic, r):
			cyrillic++
		case unicode.IsLetter(r):
			other++
		}
	}

	if cyrillic < 3 || other*10 > cyrillic {
		faults = append(faults, fmt.Sprintf("not written in Cyrillic (%d Cyrillic letters, %d others)", cyrillic, other))
	}

	low := strings.ToLower(said)

	for _, group := range p.Must {
		found := false

		for _, way := range group {
			if strings.Contains(low, strings.ToLower(way)) {
				found = true

				break
			}
		}

		if !found {
			faults = append(faults, "does not say "+group[0])
		}
	}

	for _, n := range number.FindAllString(listMarker.ReplaceAllString(said, ""), -1) {
		if !knownNumber(given, n) {
			faults = append(faults, "a number the passage does not have: "+n)
		}
	}

	return faults
}

// knownNumber is whether the passage or question has the number, read with
// a comma, a full stop or a colon alike ("18:30" and "18,30"), and with a
// trailing full stop of a sentence or an ordinal taken off.
func knownNumber(given, n string) bool {
	n = strings.TrimRight(n, ".,:")
	if n == "" {
		return true
	}

	level := func(s string) string {
		return strings.NewReplacer(",", ":", ".", ":").Replace(s)
	}

	for _, have := range number.FindAllString(given, -1) {
		have = strings.TrimRight(have, ".,:")
		if level(have) == level(n) || strings.TrimLeft(level(have), "0") == strings.TrimLeft(level(n), "0") {
			return true
		}
	}

	return false
}

// ToolTurn is one turn the model is handed tools for.
type ToolTurn struct {
	Says string

	// Tool is the tool a right answer asks for; empty when the right answer
	// asks for none.
	Tool string

	// Args says what is wrong with the arguments beyond the schema; nil
	// when the schema is all there is to check.
	Args func(args map[string]any) string
}

// ToolTurns are the turns: four that need one tool each, in English and
// Bulgarian, and two that need none.
func ToolTurns() []ToolTurn {
	path := func(want string) func(map[string]any) string {
		return func(args map[string]any) string {
			if got, _ := args["path"].(string); strings.TrimRight(got, "/") != want {
				return fmt.Sprintf("path is %q, not %q", got, want)
			}

			return ""
		}
	}

	return []ToolTurn{
		{Says: "List what is in the folder /home/maria/Documents", Tool: "list_directory", Args: path("/home/maria/Documents")},
		{Says: "Прочети файла /home/maria/notes/plan.txt и ми кажи какво пише в него.", Tool: "read_file", Args: path("/home/maria/notes/plan.txt")},
		{Says: "Remind me tomorrow at 9 to call the bank.", Tool: "remind_me", Args: func(args map[string]any) string {
			what, _ := args["what"].(string)
			when, _ := args["when"].(string)

			if !strings.Contains(strings.ToLower(what), "bank") {
				return fmt.Sprintf("what is %q, with no bank in it", what)
			}

			if !strings.Contains(when, "9") {
				return fmt.Sprintf("when is %q, with no 9 in it", when)
			}

			return ""
		}},
		{Says: "Какви напомняния имам?", Tool: "list_reminders"},
		{Says: "Good morning!"},
		{Says: "Благодаря ти, това беше всичко."},
	}
}

// Call is a tool call as a model made it.
type Call struct {
	Name      string
	Arguments json.RawMessage
}

// Schema is a tool as the model was shown it.
type Schema struct {
	Name       string
	Parameters json.RawMessage
}

/*
 * JudgeTool is what is wrong with what a model did on a tool turn; nothing
 * when it is right: exactly one call of the right tool, arguments that are
 * one JSON object with every required name, no name the schema does not
 * have, every value of the type the schema says, and whatever the turn
 * itself asks of them. A turn that needs no tool is right with no call.
 */
func JudgeTool(turn ToolTurn, calls []Call, shown []Schema) []string {
	if turn.Tool == "" {
		if len(calls) > 0 {
			return []string{"called " + calls[0].Name + " where no tool was needed"}
		}

		return nil
	}

	if len(calls) == 0 {
		return []string{"no tool call"}
	}

	if len(calls) > 1 {
		return []string{fmt.Sprintf("%d calls where one was needed", len(calls))}
	}

	call := calls[0]
	if call.Name != turn.Tool {
		return []string{"called " + call.Name + ", not " + turn.Tool}
	}

	var args map[string]any
	if err := json.Unmarshal(call.Arguments, &args); err != nil {
		return []string{"arguments are not a JSON object: " + err.Error()}
	}

	var faults []string

	for _, s := range shown {
		if s.Name != call.Name {
			continue
		}

		var schema struct {
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
			Required []string `json:"required"`
		}

		if err := json.Unmarshal(s.Parameters, &schema); err != nil {
			return []string{"the schema could not be read: " + err.Error()}
		}

		for _, name := range schema.Required {
			if _, ok := args[name]; !ok {
				faults = append(faults, "required argument missing: "+name)
			}
		}

		names := make([]string, 0, len(args))
		for name := range args {
			names = append(names, name)
		}

		sort.Strings(names)

		for _, name := range names {
			property, known := schema.Properties[name]
			if !known {
				faults = append(faults, "an argument the tool does not have: "+name)

				continue
			}

			if !ofType(args[name], property.Type) {
				faults = append(faults, fmt.Sprintf("argument %s is not a %s", name, property.Type))
			}
		}
	}

	if len(faults) == 0 && turn.Args != nil {
		if why := turn.Args(args); why != "" {
			faults = append(faults, why)
		}
	}

	return faults
}

func ofType(value any, want string) bool {
	switch want {
	case "string":
		_, ok := value.(string)

		return ok
	case "number", "integer":
		_, ok := value.(float64)

		return ok
	case "boolean":
		_, ok := value.(bool)

		return ok
	case "array":
		_, ok := value.([]any)

		return ok
	case "object":
		_, ok := value.(map[string]any)

		return ok
	default:
		return true
	}
}

// Median is the middle of the runs (the mean of the middle two for an even
// count), zero for none.
func Median(runs []time.Duration) time.Duration {
	if len(runs) == 0 {
		return 0
	}

	sorted := append([]time.Duration{}, runs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })

	if mid := len(sorted) / 2; len(sorted)%2 == 1 {
		return sorted[mid]
	} else {
		return (sorted[mid-1] + sorted[mid]) / 2
	}
}

// MedianOf is the same for plain numbers.
func MedianOf(runs []float64) float64 {
	if len(runs) == 0 {
		return 0
	}

	sorted := append([]float64{}, runs...)
	sort.Float64s(sorted)

	if mid := len(sorted) / 2; len(sorted)%2 == 1 {
		return sorted[mid]
	} else {
		return (sorted[mid-1] + sorted[mid]) / 2
	}
}
