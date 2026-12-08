package profiles_test

import (
	"reflect"
	"strings"
	"testing"
	"unicode"

	"pn-scripts-assistant/internal/brain/profiles"
	"pn-scripts-assistant/internal/brain/skills"
	"pn-scripts-assistant/internal/brain/tools"
)

// Every skill a profile names is in the pack, every group it switches on
// exists, keys are unique, and every word the page shows has both languages.
func TestTheCatalogueHoldsTogether(t *testing.T) {
	pack, err := skills.Pack()
	if err != nil {
		t.Fatal(err)
	}

	folders := map[string]bool{}
	for _, s := range pack {
		folders[s.Folder] = true
	}

	c := profiles.Read()

	if len(c.Groups) != 5 {
		t.Errorf("%d groups, the design has 5", len(c.Groups))
	}

	keys := map[string]bool{profiles.All: true}
	n := 0

	for _, g := range c.Groups {
		if g.Key == "" || g.EN == "" || g.BG == "" || len(g.Profiles) == 0 {
			t.Errorf("group %+v is missing a word or has no profiles", g.Key)
		}

		for _, p := range g.Profiles {
			n++

			if keys[p.Key] {
				t.Errorf("the key %q is used twice", p.Key)
			}

			keys[p.Key] = true

			if p.Key != strings.ToLower(p.Key) || strings.ContainsAny(p.Key, " ,") {
				t.Errorf("the key %q must be one lower-case word: it is kept in a comma list", p.Key)
			}

			for what, text := range map[string]string{"en": p.EN, "bg": p.BG, "what_en": p.WhatEN, "what_bg": p.WhatBG} {
				if strings.TrimSpace(text) == "" {
					t.Errorf("%s has no %s", p.Key, what)
				}

				if strings.ContainsAny(text, "–—") {
					t.Errorf("%s %s has a dash: %q", p.Key, what, text)
				}
			}

			if !cyrillic(p.BG) || !cyrillic(p.WhatBG) {
				t.Errorf("%s: the Bulgarian words are not Bulgarian: %q, %q", p.Key, p.BG, p.WhatBG)
			}

			if cyrillic(p.EN) || cyrillic(p.WhatEN) {
				t.Errorf("%s: the English words have Cyrillic in them: %q, %q", p.Key, p.EN, p.WhatEN)
			}

			// Owner, 06.12.2026: every profile has at least five skills.
			if len(p.Skills) < 5 {
				t.Errorf("%s has %d skills, at least 5 are wanted", p.Key, len(p.Skills))
			}

			seen := map[string]bool{}

			for _, s := range p.Skills {
				if !folders[s] {
					t.Errorf("%s names the skill %q, which is not in the pack", p.Key, s)
				}

				if seen[s] {
					t.Errorf("%s names %q twice", p.Key, s)
				}

				seen[s] = true
			}

			for _, e := range p.Extras {
				if !tools.IsExtra(e) {
					t.Errorf("%s switches on %q, which is not a group of tools", p.Key, e)
				}
			}
		}
	}

	if n != 30 {
		t.Errorf("%d profiles, the catalogue of 06.12.2026 has 30", n)
	}

	for _, k := range c.Popular {
		if _, ok := profiles.Get(k); !ok {
			t.Errorf("the popular profile %q does not exist", k)
		}
	}
}

/*
 * The two groups that reach furthest, a browser signed in as its owner and
 * root, are switched on by the person alone: no profile, not even
 * everything, gives them.
 */
func TestNoProfileGivesTheBrowserOrRoot(t *testing.T) {
	for _, id := range profiles.Extras([]string{profiles.All}) {
		if id == "browser" || id == "admin" {
			t.Errorf("everything switches on %q", id)
		}
	}
}

func TestSeveralProfilesGiveTheUnionOfWhatEachGives(t *testing.T) {
	got := profiles.Extras([]string{"smallbiz", "writing"})
	if want := []string{"books", "originality"}; !reflect.DeepEqual(got, want) {
		t.Errorf("small business and writing switch on %v, want %v", got, want)
	}

	// books is given by both: once.
	if got := profiles.Extras([]string{"smallbiz", "accounting"}); !reflect.DeepEqual(got, []string{"books"}) {
		t.Errorf("got %v", got)
	}

	if got := profiles.Extras(nil); len(got) != 0 {
		t.Errorf("no profile switched on %v", got)
	}

	if got := profiles.Extras([]string{"office"}); len(got) != 0 {
		t.Errorf("office switched on %v; it needs no hidden group", got)
	}

	skills := profiles.Skills([]string{"smallbiz", "accounting"})
	if !contains(skills, "bg-tax-deadlines-calendar") || !contains(skills, "pricing-and-promotions") {
		t.Errorf("the skills of two profiles are not both there: %v", skills)
	}

	for i := 1; i < len(skills); i++ {
		if skills[i-1] >= skills[i] {
			t.Fatalf("skills not sorted or not unique: %v", skills)
		}
	}

	// Everything is every profile together.
	var every []string
	for _, p := range profiles.Every() {
		every = append(every, p.Key)
	}

	if !reflect.DeepEqual(profiles.Extras([]string{profiles.All}), profiles.Extras(every)) {
		t.Error("everything does not switch on what all profiles together do")
	}

	if !reflect.DeepEqual(profiles.Skills([]string{profiles.All}), profiles.Skills(every)) {
		t.Error("everything does not offer what all profiles together do")
	}

	if got := profiles.GrantedBy([]string{"smallbiz", "accounting", "office"}, "books"); !reflect.DeepEqual(got, []string{"smallbiz", "accounting"}) {
		t.Errorf("books granted by %v", got)
	}
}

// The person's own switches win both ways.
func TestTheSwitchesByHandWin(t *testing.T) {
	cases := []struct {
		name               string
		keys, on, off, out []string
	}{
		{"a profile alone", []string{"developer"}, nil, nil, []string{"development"}},
		{"on by hand and by a profile, once", []string{"developer"}, []string{"development"}, nil, []string{"development"}},
		{"on by hand with no profile", nil, []string{"computer"}, nil, []string{"computer"}},
		{"off by hand beats the profile", []string{"developer", "smallbiz"}, nil, []string{"development"}, []string{"books"}},
		{"off by hand beats everything", []string{profiles.All}, nil, []string{"computer"}, []string{"books", "development", "originality", "pictures", "study", "subtitles"}},
		{"on by hand adds to the profile", []string{"smallbiz"}, []string{"admin"}, nil, []string{"admin", "books"}},
	}

	for _, c := range cases {
		if got := profiles.On(c.keys, c.on, c.off); !reflect.DeepEqual(got, c.out) {
			t.Errorf("%s: %v, want %v", c.name, got, c.out)
		}
	}
}

// What earlier settings said keeps meaning what it meant.
func TestOlderWordsAreReadAsTheProfilesTheyMeant(t *testing.T) {
	cases := map[string][]string{
		"office":                {"office"},
		"Programmer":            {"developer"},
		"home, office":          {"office", "home"},
		"Everything":            {profiles.All},
		"всичко":                {profiles.All},
		"Офис":                  {"office"},
		"learning,creator":      {"student", "writing"},
		"developer, all":        {profiles.All},
		"nonsense, , developer": {"developer"},
		"developer,developer":   {"developer"},
		"":                      {},
		"Офис и документи":      {"office"},
		"Small business, Малък бизнес": {"smallbiz"},
		"  3D и Blender ":              {"3d"},
	}

	for in, want := range cases {
		if got := profiles.Normalise(strings.Split(in, ",")); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}

	return false
}

func cyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}

	return false
}
