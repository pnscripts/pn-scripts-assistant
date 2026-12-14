package tools

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	toolName     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	argumentName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

// schemaTypes are the types every model this program talks to accepts for
// an argument: Ollama, and the hosted providers through their tool calls.
var schemaTypes = map[string]bool{"string": true, "integer": true, "number": true, "boolean": true, "array": true, "object": true}

// schemaWords are the words of JSON Schema a tool may use. The rest
// (references, alternatives, patterns) is refused by one provider or
// another, or read differently by each.
var schemaWords = map[string]bool{
	"type": true, "description": true, "properties": true, "required": true, "items": true,
	"enum": true, "additionalProperties": true, "minimum": true, "maximum": true, "default": true,
	"minItems": true, "maxItems": true, "minLength": true, "maxLength": true,
}

/*
 * SchemaFaults is everything wrong with how a tool describes itself to a
 * model: its name, its description and the JSON Schema of its arguments,
 * held to the part of JSON Schema that Ollama and every provider accept.
 * Empty when there is nothing.
 *
 * A model is shown these and nothing else. A schema one provider refuses
 * loses the whole turn there, and a required argument that is not among
 * the properties is an argument no model can give.
 */
func SchemaFaults(t Tool) []string {
	var faults []string

	fault := func(format string, args ...any) { faults = append(faults, fmt.Sprintf(format, args...)) }

	if !toolName.MatchString(t.Name()) {
		fault("the name %q is not lower-case letters, digits and underscores, at most 64", t.Name())
	}

	if strings.TrimSpace(t.Description()) == "" {
		fault("no description")
	}

	if strings.ContainsAny(t.Description(), "–—") {
		fault("the description has a dash character (– or —)")
	}

	var schema map[string]json.RawMessage

	if err := json.Unmarshal(t.Parameters(), &schema); err != nil {
		return append(faults, "the parameters are not a JSON object: "+err.Error())
	}

	var kind string

	if json.Unmarshal(schema["type"], &kind) != nil || kind != "object" {
		fault(`the parameters are not of type "object"`)
	}

	if _, has := schema["properties"]; !has {
		fault(`the parameters have no "properties" (an empty object when there are none)`)
	}

	faults = append(faults, objectFaults("", schema)...)

	return faults
}

// objectFaults checks one object schema and everything inside it.
func objectFaults(where string, schema map[string]json.RawMessage) []string {
	var faults []string

	fault := func(format string, args ...any) {
		faults = append(faults, strings.TrimSpace(where+" "+fmt.Sprintf(format, args...)))
	}

	for word := range schema {
		if !schemaWords[word] {
			fault("uses %q, which not every model reads", word)
		}
	}

	if raw, has := schema["additionalProperties"]; has {
		// True, false, or what every argument not named is: {"type": "string"}.
		var allowed bool

		if json.Unmarshal(raw, &allowed) != nil {
			faults = append(faults, valueFaults(strings.TrimSpace(where+" any other:"), raw)...)
		}
	}

	properties := map[string]json.RawMessage{}

	if raw, has := schema["properties"]; has {
		if err := json.Unmarshal(raw, &properties); err != nil {
			fault(`"properties" is not an object`)
		}
	}

	if raw, has := schema["required"]; has {
		var required []string

		if err := json.Unmarshal(raw, &required); err != nil {
			fault(`"required" is not a list of names`)
		}

		seen := map[string]bool{}

		for _, name := range required {
			if _, declared := properties[name]; !declared {
				fault("requires %q, which is not among its properties", name)
			}

			if seen[name] {
				fault("requires %q twice", name)
			}

			seen[name] = true
		}
	}

	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}

	sort.Strings(names)

	for _, name := range names {
		if !argumentName.MatchString(name) {
			fault("the argument name %q is not letters, digits and underscores", name)
		}

		faults = append(faults, valueFaults(strings.TrimSpace(where+" "+name+":"), properties[name])...)
	}

	return faults
}

// valueFaults checks the schema of one argument, or of what a list holds.
func valueFaults(where string, raw json.RawMessage) []string {
	var faults []string

	fault := func(format string, args ...any) { faults = append(faults, where+" "+fmt.Sprintf(format, args...)) }

	var schema map[string]json.RawMessage

	if err := json.Unmarshal(raw, &schema); err != nil {
		return []string{where + " is not described by an object"}
	}

	var kind string

	if err := json.Unmarshal(schema["type"], &kind); err != nil || !schemaTypes[kind] {
		fault("has no single type among string, integer, number, boolean, array, object (%s)", string(schema["type"]))
	}

	if raw, has := schema["description"]; has {
		var text string

		if json.Unmarshal(raw, &text) != nil || strings.TrimSpace(text) == "" {
			fault("has an empty description")
		}

		if strings.ContainsAny(text, "–—") {
			fault("has a dash character (– or —) in its description")
		}
	}

	if raw, has := schema["enum"]; has {
		var values []string

		if err := json.Unmarshal(raw, &values); err != nil || len(values) == 0 {
			fault("has an enum that is not a list of strings")
		}

		if kind != "string" {
			fault("has an enum and is not a string")
		}

		seen := map[string]bool{}

		for _, v := range values {
			if seen[v] {
				fault("names the value %q twice", v)
			}

			seen[v] = true
		}
	}

	for word := range schema {
		if !schemaWords[word] {
			fault("uses %q, which not every model reads", word)
		}
	}

	switch kind {
	case "array":
		items, has := schema["items"]
		if !has {
			fault("is a list and does not say of what (items)")

			break
		}

		faults = append(faults, valueFaults(where+" each", items)...)

	case "object":
		faults = append(faults, objectFaults(where, schema)...)
	}

	return faults
}
