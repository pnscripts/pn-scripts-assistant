// Package profiles is what somebody uses the assistant for, as a choice of
// several (1.6.0).
//
// A profile is a name and two lists: the skills of the built-in pack it
// offers first, and the groups of tools that are off until asked for
// (tools.Extras) it switches on. Several can be chosen at once; what they
// give is the union of what each gives. "Everything" (All) is every profile
// together.
//
// Nothing here decides what may run. A profile switches a group on exactly
// as its owner's switch on the System page would, and the person's own
// switches win both ways: a group switched on by hand stays on, a group
// switched off by hand stays off whatever a profile would say. A group that
// is off is refused on every path to its tools as in 1.5.0, because the
// registry is the one place that decides it and a profile only changes what
// the registry is told.
//
// The catalogue is data (catalogue.json, embedded), so adding a profile is
// an edit to a file and its tests, not to code.
package profiles

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
)

// All is the key that means every profile.
const All = "all"

// Profile is one thing the assistant can be set up for.
type Profile struct {
	Key    string   `json:"key"`
	EN     string   `json:"en"`
	BG     string   `json:"bg"`
	WhatEN string   `json:"what_en"`
	WhatBG string   `json:"what_bg"`
	Skills []string `json:"skills"`
	Extras []string `json:"extras"`
}

// Group is a heading the profiles are shown under.
type Group struct {
	Key      string    `json:"key"`
	EN       string    `json:"en"`
	BG       string    `json:"bg"`
	Profiles []Profile `json:"profiles"`
}

// Catalogue is everything there is to choose from.
type Catalogue struct {
	// Popular are the profiles the System page shows first, in order.
	Popular []string `json:"popular"`
	Groups  []Group  `json:"groups"`
}

//go:embed catalogue.json
var raw []byte

var catalogue = mustRead(raw)

func mustRead(b []byte) Catalogue {
	var c Catalogue
	if err := json.Unmarshal(b, &c); err != nil {
		panic("profiles: the catalogue cannot be read: " + err.Error())
	}

	return c
}

// Read is the catalogue. A copy: nobody changes it by holding it.
func Read() Catalogue {
	return mustRead(raw)
}

// Every is every profile, in the catalogue's order.
func Every() []Profile {
	var out []Profile

	for _, g := range catalogue.Groups {
		out = append(out, g.Profiles...)
	}

	return out
}

// Get is a profile by key.
func Get(key string) (Profile, bool) {
	for _, p := range Every() {
		if p.Key == key {
			return p, true
		}
	}

	return Profile{}, false
}

// Known is whether a key names a profile or All.
func Known(key string) bool {
	if key == All {
		return true
	}

	_, ok := Get(key)

	return ok
}

/*
 * older are the words earlier settings used for a profile, and what each
 * means now.
 *
 * Before 1.6.0 there was one choice of four (office, developer, home,
 * everything) in the design, and a draft of eight (learning, creator,
 * computer). A settings file somebody wrote by hand with any of them, or
 * with a profile's full name in either language ("Small business", "Офис
 * и документи"), keeps meaning what it meant. Upper and lower case and the
 * spaces around a word do not matter.
 */
var older = map[string]string{
	"everything": All, "всичко": All, "*": All,
	"programmer": "developer", "coder": "developer", "програмист": "developer",
	"office_and_documents": "office", "documents": "office", "офис": "office",
	"family": "home", "дом": "home",
	"learning": "student", "study": "student", "учене": "student",
	"creator": "writing", "creative": "writing", "творец": "writing",
	"small_business": "smallbiz", "business": "smallbiz",
}

/*
 * Normalise is a list of keys as it is kept: known keys only, each once, in
 * the catalogue's order, older words read as what they mean now, and All
 * alone when it is among them (everything already holds the rest).
 *
 * Unknown words are dropped rather than kept: a profile removed in a later
 * version must not switch on what it used to.
 */
func Normalise(keys []string) []string {
	want := map[string]bool{}

	for _, k := range keys {
		k = strings.ToLower(strings.TrimSpace(k))
		k = strings.Join(strings.Fields(k), "_")

		if now, was := older[k]; was {
			k = now
		}

		// A profile's own name in either language, as the pages show it.
		if !Known(k) {
			for _, p := range Every() {
				if k == spaced(p.EN) || k == spaced(p.BG) {
					k = p.Key

					break
				}
			}
		}

		if Known(k) {
			want[k] = true
		}
	}

	if want[All] {
		return []string{All}
	}

	out := []string{}

	for _, p := range Every() {
		if want[p.Key] {
			out = append(out, p.Key)
		}
	}

	return out
}

// spaced is a name as Normalise compares it: lower case, words joined.
func spaced(name string) string {
	return strings.Join(strings.Fields(strings.ToLower(name)), "_")
}

// chosen are the profiles a list stands for: every one for All.
func chosen(keys []string) []Profile {
	keys = Normalise(keys)

	if len(keys) == 1 && keys[0] == All {
		return Every()
	}

	var out []Profile

	for _, k := range keys {
		if p, ok := Get(k); ok {
			out = append(out, p)
		}
	}

	return out
}

// Extras are the groups of tools the chosen profiles switch on, sorted.
func Extras(keys []string) []string {
	return union(chosen(keys), func(p Profile) []string { return p.Extras })
}

// Skills are the pack skill folders the chosen profiles offer first, sorted.
func Skills(keys []string) []string {
	return union(chosen(keys), func(p Profile) []string { return p.Skills })
}

// GrantedBy are the chosen profiles that switch a group on, in order.
func GrantedBy(keys []string, group string) []string {
	var out []string

	for _, p := range chosen(keys) {
		for _, e := range p.Extras {
			if e == group {
				out = append(out, p.Key)

				break
			}
		}
	}

	return out
}

func union(ps []Profile, of func(Profile) []string) []string {
	seen := map[string]bool{}
	out := []string{}

	for _, p := range ps {
		for _, v := range of(p) {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}

	sort.Strings(out)

	return out
}

/*
 * On is which groups of tools are switched on, all three said together:
 * what the profiles switch on, what the person switched on by hand, less
 * what the person switched off by hand. The person's own switch wins both
 * ways. Sorted, each once.
 */
func On(keys, byHand, offByHand []string) []string {
	off := map[string]bool{}

	for _, id := range offByHand {
		off[id] = true
	}

	seen := map[string]bool{}
	out := []string{}

	for _, id := range append(Extras(keys), byHand...) {
		if !off[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}

	sort.Strings(out)

	return out
}
