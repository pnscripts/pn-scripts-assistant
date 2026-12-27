package agent

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/tools"
)

// The table is the contract: run whole, with the program's own reading of
// each call and of how it ended. See testdata/contract.txt.
func TestTheContract(t *testing.T) {
	raw, err := os.ReadFile("testdata/contract.txt")
	if err != nil {
		t.Fatal(err)
	}

	cases := 0

	for _, block := range strings.Split(string(raw), "\n\n") {
		var (
			asked, reply, want string
			before, expects    bool
			tried              attempts
		)

		steps := []string{}

		for _, line := range strings.Split(strings.TrimSpace(block), "\n") {
			mark, rest, _ := strings.Cut(line, " ")
			rest = strings.ReplaceAll(rest, `\n`, "\n")

			switch mark {
			case ">":
				asked = rest
			case "<":
				reply = rest
			case "+":
				steps = append(steps, rest)
			case "before":
				before = true
			case "=":
				want, expects = rest, true
			case "#", "":
			default:
				t.Fatalf("not a line of the table: %q", line)
			}
		}

		if !expects {
			if asked != "" {
				t.Errorf("%q expects nothing", asked)
			}

			continue
		}

		cases++

		tried.lang = langOf(notdone.Bulgarian(asked, reply))

		for _, step := range steps {
			play(t, &tried, step)
		}

		l := &Loop{DoneBefore: func(int64, notdone.Kind) bool { return before }}
		result := Result{Reply: reply}

		l.account(1, Brief{Asked: asked}, nil, &tried, &result)

		if result.Account != want {
			t.Errorf("%q answered %q after %q\ngot  %q\nwant %q", asked, reply, steps, result.Account, want)
		}
	}

	if cases < 200 {
		t.Errorf("only %d cases were read", cases)
	}
}

// play is one step of a case: its deed as the program reads it from the call.
func play(t *testing.T, tried *attempts, step string) {
	t.Helper()

	name, rest, _ := strings.Cut(step, " ")
	end, given := "", rest

	if strings.HasPrefix(rest, `"`) {
		said, err := strconv.QuotedPrefix(rest)
		if err != nil {
			t.Fatal(err)
		}

		end, given = said, strings.TrimSpace(rest[len(said):])
	} else {
		end, given, _ = strings.Cut(rest, " ")
	}

	args := json.RawMessage(given)

	var tool tools.Tool

	if name == "run_command" {
		tool, args = tools.RunCommand{}, json.RawMessage(`{"argv":`+given+`}`)
	}

	if !json.Valid(args) {
		t.Fatalf("%q", step)
	}

	tried.begin(name, tool, args, nil)

	said, err := "done", error(nil)

	switch code, isCode := strconv.Atoi(end); {
	case isCode == nil && code != 0:
		said = "Exited with code " + end + ".\n\nwords"
	case strings.HasPrefix(end, `"`):
		why, _ := strconv.Unquote(end)
		said, err = "", errors.New(why)
	}

	if tool == nil {
		tried.end(name, said, nil, err)

		return
	}

	tried.end(name, said, tools.RunCommand{}.Evidence(args, said, err), err)
}
