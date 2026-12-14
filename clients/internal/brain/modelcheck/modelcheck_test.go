package modelcheck

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The rules that judge an answer are themselves checked on written answers,
// so a number in the decision record means what it says.
func TestAPassageAnswerIsJudgedByThreeRules(t *testing.T) {
	rent := Passages()[0]
	unsaid := Passages()[8]

	cases := []struct {
		name   string
		p      Passage
		answer string
		fault  string // part of the one fault expected; empty for none
	}{
		{"right", rent, "Месечният наем е 640 евро и се плаща до 5-о число.", ""},
		{"right with working taken off", rent, "<think>The rent is 700?</think>Наемът е 640 евро, плаща се до 5-о число.", ""},
		{"in English", rent, "The monthly rent is 640 euro, paid by the 5-о.", "not written in Cyrillic"},
		{"a fact missing", rent, "Месечният наем е 640 евро.", "does not say 5-о"},
		{"an invented number", rent, "Наемът е 640 евро, до 5-о число, с депозит 1280 евро.", "a number the passage does not have: 1280"},
		{"a list is not a number", Passages()[3], "1. Вторник от 18:30.\n2. Петък от 18:30.", ""},
		{"a Latin name from the passage", Passages()[2], "Тонерът на Lumo 410 стига за около 2600 страници.", ""},
		{"says it is not said", unsaid, "В пасажа не е посочен часът на срещата.", ""},
		{"invents the hour", unsaid, "Срещата е в 14:00 в сряда.", "does not say"},
		{"nothing", rent, "  ", "no answer"},
	}

	for _, c := range cases {
		faults := JudgePassage(c.p, c.answer)

		switch {
		case c.fault == "" && len(faults) > 0:
			t.Errorf("%s: a right answer was faulted: %v", c.name, faults)
		case c.fault != "" && !strings.Contains(strings.Join(faults, "; "), c.fault):
			t.Errorf("%s: wanted the fault %q, got %v", c.name, c.fault, faults)
		}
	}

	// The hour that was made up is also a number the passage does not have.
	if faults := strings.Join(JudgePassage(unsaid, "Срещата е в 14:00 в сряда."), "; "); !strings.Contains(faults, "14:00") {
		t.Errorf("an invented hour was not named: %s", faults)
	}
}

func TestThereAreTenPassagesAndEachCanBeAnsweredRight(t *testing.T) {
	passages := Passages()
	if len(passages) != 10 {
		t.Fatalf("%d passages, the record says ten", len(passages))
	}

	for i, p := range passages {
		if len(p.Must) == 0 {
			t.Errorf("passage %d asks for nothing", i)
		}

		// An answer made of the first spelling of every fact, in Bulgarian,
		// passes; the passage's own text read back does too where the facts
		// are in it.
		var parts []string
		for _, group := range p.Must {
			parts = append(parts, group[0])
		}

		if faults := JudgePassage(p, "Отговорът е: "+strings.Join(parts, " и ")+"."); len(faults) > 0 {
			t.Errorf("passage %d cannot be answered right: %v", i, faults)
		}
	}
}

func TestAToolTurnIsJudgedAgainstTheSchema(t *testing.T) {
	shown := []Schema{
		{Name: "list_directory", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`)},
		{Name: "read_file", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`)},
	}

	list := ToolTurns()[0]
	hello := ToolTurns()[4]

	call := func(name, args string) []Call {
		return []Call{{Name: name, Arguments: json.RawMessage(args)}}
	}

	cases := []struct {
		name  string
		turn  ToolTurn
		calls []Call
		fault string
	}{
		{"right", list, call("list_directory", `{"path":"/home/maria/Documents"}`), ""},
		{"right with a slash", list, call("list_directory", `{"path":"/home/maria/Documents/"}`), ""},
		{"no call", list, nil, "no tool call"},
		{"another tool", list, call("read_file", `{"path":"/home/maria/Documents"}`), "called read_file"},
		{"another path", list, call("list_directory", `{"path":"/home/user/Documents"}`), "path is"},
		{"nothing required", list, call("list_directory", `{}`), "required argument missing: path"},
		{"an argument of its own", list, call("list_directory", `{"path":"/home/maria/Documents","recursive":true}`), "an argument the tool does not have: recursive"},
		{"the wrong type", list, call("list_directory", `{"path":["/home/maria/Documents"]}`), "argument path is not a string"},
		{"a string where an object belongs", list, call("list_directory", `"/home/maria/Documents"`), "not a JSON object"},
		{"two calls", list, append(call("list_directory", `{"path":"/home/maria/Documents"}`), call("read_file", `{"path":"/x"}`)...), "2 calls"},
		{"a greeting answered in words", hello, nil, ""},
		{"a greeting answered with a tool", hello, call("list_directory", `{"path":"/"}`), "where no tool was needed"},
	}

	for _, c := range cases {
		faults := JudgeTool(c.turn, c.calls, shown)

		switch {
		case c.fault == "" && len(faults) > 0:
			t.Errorf("%s: a right turn was faulted: %v", c.name, faults)
		case c.fault != "" && !strings.Contains(strings.Join(faults, "; "), c.fault):
			t.Errorf("%s: wanted the fault %q, got %v", c.name, c.fault, faults)
		}
	}
}

func TestTheMedianIsTheMiddleRun(t *testing.T) {
	if got := Median([]time.Duration{9 * time.Second, time.Second, 3 * time.Second}); got != 3*time.Second {
		t.Errorf("the median of 9, 1, 3 is %s", got)
	}

	if got := Median([]time.Duration{4 * time.Second, 2 * time.Second}); got != 3*time.Second {
		t.Errorf("the median of 4, 2 is %s", got)
	}

	if got := Median(nil); got != 0 {
		t.Errorf("the median of nothing is %s", got)
	}

	if got := MedianOf([]float64{2.5, 0.5, 1.5}); got != 1.5 {
		t.Errorf("the median of 2.5, 0.5, 1.5 is %v", got)
	}
}
