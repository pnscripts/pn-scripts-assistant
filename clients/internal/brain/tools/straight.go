package tools

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

/*
 * Straight is a call's arguments the way the tool's own schema asks for them.
 *
 * A model of three billion parameters knows what it wants and writes it
 * nearly right. Measured with llama3.2:3b (27.12.2026): "days": "7" where a
 * number goes, in eleven of the calendar calls, each one a wasted round; and
 * the whole call put once more where only its arguments belong,
 * {"name": "draft_reply", "type": "function", "parameters": {"to": ...}}, for
 * which the tool answered that it had been given no text.
 *
 * Only the writing is put right, never the meaning: nothing is guessed, left
 * out or added, and what does not plainly read as the type that was asked for
 * stays as it came, to be refused by the tool in its own words. It is done
 * before anything judges the call, so the card, the rules and the record are
 * about what will run.
 */
func Straight(t Tool, raw json.RawMessage) json.RawMessage {
	if t == nil {
		return raw
	}

	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
		Any        json.RawMessage            `json:"additionalProperties"`
	}

	if json.Unmarshal(t.Parameters(), &schema) != nil || len(schema.Properties) == 0 {
		return raw
	}

	came, changed := raw, false

	// The object written as a text: "{\"days\": 7}".
	var text string
	if json.Unmarshal(raw, &text) == nil && isObject(text) {
		raw, changed = json.RawMessage(text), true
	}

	given := objectOf(raw)
	if given == nil {
		return raw
	}

	// A tool that takes arguments of any name may mean the outer ones.
	if closed := len(schema.Any) == 0 || string(schema.Any) == "false"; closed {
		for range 3 {
			inner := takenOut(t.Name(), given, schema.Properties)
			if inner == nil {
				break
			}

			given, changed = inner, true
		}

		// Wrapped round nothing of this tool's: the call of another one.
		if _, still := schema.Properties["name"]; changed && !still && callOfAnother(t.Name(), given) {
			return came
		}
	}

	for name, value := range given {
		want, known := schema.Properties[name]
		if !known {
			continue
		}

		// "days": "" is a number that was left out, where it may be.
		if blank(want, value) && !slices.Contains(schema.Required, name) {
			delete(given, name)

			changed = true

			continue
		}

		if put, is := typed(want, value); is {
			given[name], changed = put, true
		}
	}

	if !changed {
		return raw
	}

	if out, err := written(given); err == nil {
		return out
	}

	return raw
}

// written is JSON with "<" and "&" as they were: the card and the record
// show it to a person.
func written(v any) (json.RawMessage, error) {
	var b bytes.Buffer

	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)

	if err := e.Encode(v); err != nil {
		return nil, err
	}

	return bytes.TrimSpace(b.Bytes()), nil
}

// blank is an empty text where a number or a yes or no goes.
func blank(want, value json.RawMessage) bool {
	var (
		schema struct {
			Type string `json:"type"`
		}
		text *string
	)

	if json.Unmarshal(want, &schema) != nil || json.Unmarshal(value, &text) != nil || text == nil || strings.TrimSpace(*text) != "" {
		return false
	}

	return schema.Type == "integer" || schema.Type == "number" || schema.Type == "boolean"
}

// wrappings are the names under which the arguments of a call travel, and ofACall
// are the names that stand next to them there.
var (
	wrappings = []string{"arguments", "parameters", "args", "params", "input", "properties", "function"}
	ofACall   = map[string]bool{"name": true, "type": true, "id": true, "function": true, "tool": true, "description": true}
)

/*
 * takenOut is the object inside, when all there is outside it is the
 * wrapping: one name the arguments travel under (or the tool's own), beside
 * it at most the words of a call, and none of them an argument of this tool.
 * What is inside must name an argument, or be wrapped once more.
 */
func takenOut(tool string, given map[string]json.RawMessage, known map[string]json.RawMessage) map[string]json.RawMessage {
	if _, argument := known["name"]; !argument && callOfAnother(tool, given) {
		return nil
	}

	var inside map[string]json.RawMessage

	for name, value := range given {
		if _, argument := known[name]; argument && !ofACall[name] {
			return nil
		}

		wraps := name == tool
		for _, w := range wrappings {
			wraps = wraps || name == w
		}

		var object map[string]json.RawMessage

		if wraps {
			object = objectOf(value)

			var text string
			if object == nil && json.Unmarshal(value, &text) == nil && isObject(text) {
				object = objectOf(json.RawMessage(text))
			}
		}

		switch {
		case object != nil && inside == nil:
			inside = object
		case object == nil && ofACall[name]:
		default:
			return nil
		}
	}

	/*
	 * {"name": "remind_me", "parameters": {...}} for a tool that has a "name"
	 * of its own: it is a call only when the name is this tool's.
	 */
	for name := range given {
		if _, argument := known[name]; argument {
			var said string
			if name != "name" || json.Unmarshal(given[name], &said) != nil || said != tool {
				return nil
			}
		}
	}

	for name := range inside {
		if _, argument := known[name]; argument {
			return inside
		}

		for _, w := range wrappings {
			if name == w {
				return inside
			}
		}
	}

	return nil
}

// callOfAnother is {"name": "read_file", ...} given to a tool of another name.
func callOfAnother(tool string, given map[string]json.RawMessage) bool {
	for _, key := range []string{"name", "function", "tool"} {
		var said string
		if json.Unmarshal(given[key], &said) == nil && said != "" && said != tool {
			return true
		}
	}

	return false
}

// typed is a value as the type its schema asks for, when it is that already
// in all but the way it is written; false when nothing is to be changed.
func typed(want, value json.RawMessage) (json.RawMessage, bool) {
	var schema struct {
		Type       string                     `json:"type"`
		Items      json.RawMessage            `json:"items"`
		Properties map[string]json.RawMessage `json:"properties"`
	}

	if json.Unmarshal(want, &schema) != nil {
		return nil, false
	}

	var text string

	quoted := json.Unmarshal(value, &text) == nil && strings.HasPrefix(strings.TrimSpace(string(value)), `"`)
	text = strings.TrimSpace(text)

	switch schema.Type {
	case "integer":
		if !quoted {
			text = strings.TrimSpace(string(value))
		}

		// 7.0 is seven; 7.5 is not a whole number and is left to be refused.
		if n, _, _ := strings.Cut(text, "."); oneReading(text) && strings.Trim(text[len(n):], ".0") == "" {
			return json.RawMessage(n), n != text || quoted
		}

	case "number":
		if quoted && oneReading(text) {
			return json.RawMessage(text), true
		}

	case "boolean":
		if low := strings.ToLower(text); quoted && (low == "true" || low == "false") {
			return json.RawMessage(low), true
		}

	case "array":
		if quoted {
			if !strings.HasPrefix(text, "[") || !json.Valid([]byte(text)) {
				return nil, false
			}

			value = json.RawMessage(text)
		}

		var items []json.RawMessage
		if json.Unmarshal(value, &items) != nil {
			return nil, false
		}

		changed := quoted

		for i := range items {
			if put, is := typed(schema.Items, items[i]); is {
				items[i], changed = put, true
			}
		}

		if out, err := written(items); changed && err == nil {
			return out, true
		}

	case "object":
		if quoted {
			if !isObject(text) {
				return nil, false
			}

			value = json.RawMessage(text)
		}

		object, changed := objectOf(value), quoted
		if object == nil {
			return nil, false
		}

		for name := range object {
			if put, is := typed(schema.Properties[name], object[name]); is {
				object[name], changed = put, true
			}
		}

		if out, err := written(object); changed && err == nil {
			return out, true
		}
	}

	return nil, false
}

var (
	aNumber  = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$`)
	thousand = regexp.MustCompile(`^-?[1-9][0-9]{0,2}\.[0-9]{3}$`)
)

// oneReading is a number that can be read in one way only. "1.200" is not: a
// little over one in English, twelve hundred in Bulgarian. Nor is "0888", which
// is the start of a telephone's.
func oneReading(s string) bool { return aNumber.MatchString(s) && !thousand.MatchString(s) }

func isObject(s string) bool {
	s = strings.TrimSpace(s)

	return strings.HasPrefix(s, "{") && json.Valid([]byte(s))
}

func objectOf(raw json.RawMessage) map[string]json.RawMessage {
	var out map[string]json.RawMessage

	if json.Unmarshal(raw, &out) != nil {
		return nil
	}

	return out
}
