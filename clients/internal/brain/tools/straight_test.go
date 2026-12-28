package tools

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// shaped is a tool with every type of argument.
type shaped struct{ name, schema string }

func (s shaped) Name() string                                           { return s.name }
func (shaped) Description() string                                      { return "x" }
func (s shaped) Parameters() json.RawMessage                            { return json.RawMessage(s.schema) }
func (shaped) Risk() Risk                                               { return Safe }
func (shaped) Summarize(json.RawMessage) string                         { return "x" }
func (shaped) Execute(context.Context, json.RawMessage) (string, error) { return "", nil }

const everyType = `{"type":"object","properties":{
	"to":{"type":"string"},"days":{"type":"integer"},"price":{"type":"number"},"all":{"type":"boolean"},
	"names":{"type":"array","items":{"type":"string"}},"rows":{"type":"array","items":{"type":"integer"}},
	"at":{"type":"object","properties":{"hour":{"type":"integer"}}},"count":{"type":"integer"}},"required":["count"]}`

// What llama3.2:3b wrote (walks of 2.0.9), and what is near it: the way it is
// written is put right, and what it says stays.
func TestACallIsReadTheWayItWasMeant(t *testing.T) {
	mail := shaped{"draft_reply", everyType}

	for given, want := range map[string]string{
		// Numbers, and yes and no, in quotes.
		`{"days":"7"}`:                        `{"days":7}`,
		`{"days":" 14 ","to":"Bob"}`:          `{"days":14,"to":"Bob"}`,
		`{"days":"-1"}`:                       `{"days":-1}`,
		`{"days":7.0}`:                        `{"days":7}`,
		`{"price":"49.50"}`:                   `{"price":49.50}`,
		`{"all":"True"}`:                      `{"all":true}`,
		`{"rows":["1","2"]}`:                  `{"rows":[1,2]}`,
		`{"names":"[\"a\",\"b\"]"}`:           `{"names":["a","b"]}`,
		`{"at":{"hour":"9"}}`:                 `{"at":{"hour":9}}`,
		`{"at":"{\"hour\":9}"}`:               `{"at":{"hour":9}}`,
		`{"days":"","to":"Bob"}`:              `{"to":"Bob"}`,
		`{"to":"a <b@c.example>","days":"7"}`: `{"to":"a <b@c.example>","days":7}`,

		// The call where only its arguments belong.
		`{"name":"draft_reply","type":"function","parameters":{"to":"mira","days":"7"}}`: `{"to":"mira","days":7}`,
		`{"arguments":{"to":"mira"}}`:   `{"to":"mira"}`,
		`{"draft_reply":{"to":"mira"}}`: `{"to":"mira"}`,
		`{"type":"function","function":{"name":"draft_reply","parameters":{"to":"mira"}}}`: `{"to":"mira"}`,
		`{"function":"draft_reply","parameters":"{\"to\":\"mira\"}"}`:                      `{"to":"mira"}`,
		`"{\"to\":\"mira\",\"days\":7}"`:                                                   `{"to":"mira","days":7}`,

		// Not a number, whatever else it is: left to be refused.
		`{"days":"seven"}`:   `{"days":"seven"}`,
		`{"days":"7 days"}`:  `{"days":"7 days"}`,
		`{"days":"7.5"}`:     `{"days":"7.5"}`,
		`{"days":7.5}`:       `{"days":7.5}`,
		`{"price":"1,500"}`:  `{"price":"1,500"}`,
		`{"price":"1e9"}`:    `{"price":"1e9"}`,
		`{"price":"0x1f"}`:   `{"price":"0x1f"}`,
		`{"price":"Inf"}`:    `{"price":"Inf"}`,
		`{"price":"49 EUR"}`: `{"price":"49 EUR"}`,
		`{"all":"yes"}`:      `{"all":"yes"}`,
		`{"count":""}`:       `{"count":""}`,

		// Two readings: a thousand or one, a number or a telephone's.
		`{"days":"1.000"}`:      `{"days":"1.000"}`,
		`{"days":1.000}`:        `{"days":1.000}`,
		`{"price":"1.200"}`:     `{"price":"1.200"}`,
		`{"price":"-12.500"}`:   `{"price":"-12.500"}`,
		`{"days":"0888123456"}`: `{"days":"0888123456"}`,
		`{"price":"007.5"}`:     `{"price":"007.5"}`,

		// Every digit stays.
		`{"price":"12345678901234567.25"}`: `{"price":12345678901234567.25}`,

		// The call of another tool is not this one's.
		`{"name":"read_file","parameters":{"to":"mira"}}`:                             `{"name":"read_file","parameters":{"to":"mira"}}`,
		`{"type":"function","function":{"name":"read_file","parameters":{"to":"a"}}}`: `{"type":"function","function":{"name":"read_file","parameters":{"to":"a"}}}`,
		`{"names":"a, b"}`: `{"names":"a, b"}`,
		`{"days":null}`:    `{"days":null}`,

		// A text that looks like a number is a text where one belongs.
		`{"to":"7"}`:             `{"to":"7"}`,
		`{"names":["7","true"]}`: `{"names":["7","true"]}`,

		// Not a wrapping: something of its own stands beside it, or nothing
		// in it is an argument.
		`{"arguments":{"to":"mira"},"days":3}`:        `{"arguments":{"to":"mira"},"days":3}`,
		`{"arguments":{"to":"mira"},"note":"x"}`:      `{"arguments":{"to":"mira"},"note":"x"}`,
		`{"arguments":{"whom":"mira"}}`:               `{"arguments":{"whom":"mira"}}`,
		`{"parameters":{"to":"a"},"args":{"to":"b"}}`: `{"parameters":{"to":"a"},"args":{"to":"b"}}`,
		`{}`: `{}`, `[]`: `[]`, `{"to":`: `{"to":`, ``: ``,
	} {
		got := Straight(mail, json.RawMessage(given))

		if !sameValue(string(got), want) {
			t.Errorf("%s\ngot  %s\nwant %s", given, got, want)
		}
	}
}

// Arguments that carry one of the wrapping's names are arguments.
func TestAToolsOwnArgumentIsNotAWrapping(t *testing.T) {
	for _, c := range [][2]string{
		{`{"type":"object","properties":{"name":{"type":"string"},"input":{"type":"object","properties":{}}}}`, `{"name":"x","input":{"name":"y"}}`},
		{`{"type":"object","properties":{"name":{"type":"string"}}}`, `{"name":"Mira","parameters":{"name":"y"}}`},
		{`{"type":"object","properties":{"id":{"type":"string"}}}`, `{"id":"5","arguments":{"id":"6"}}`},
		{`{"type":"object","properties":{"to":{"type":"string"}},"additionalProperties":true}`, `{"arguments":{"to":"y"}}`},
		{`{"type":"object","properties":{}}`, `{"arguments":{"to":"y"}}`},
	} {
		if got := Straight(shaped{"save", c[0]}, json.RawMessage(c[1])); string(got) != c[1] {
			t.Errorf("%s became %s", c[1], got)
		}
	}
}

func sameValue(a, b string) bool {
	if a == b {
		return true
	}

	var x, y any

	return exactly(a, &x) && exactly(b, &y) && reflect.DeepEqual(x, y)
}

// exactly reads numbers as they are written, digit for digit.
func exactly(s string, v any) bool {
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()

	return d.Decode(v) == nil
}
