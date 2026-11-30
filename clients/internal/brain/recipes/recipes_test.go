package recipes

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// good is the smallest recipe worth the name; the tests bend it one way at
// a time.
const good = `{
  "format": 1,
  "id": "shrink",
  "name": "Shrink",
  "commands": ["shrink"],
  "verbs": [{
    "id": "resize",
    "class": "export",
    "says": {"en": "Shrink {input} to {width}, {mode}, as {output}", "bg": "Смаляване на {input} до {width}, {mode}, като {output}"},
    "params": [
      {"name": "input", "kind": "file", "ext": ["jpg", "png"]},
      {"name": "width", "kind": "int", "min": 1, "max": 5000},
      {"name": "mode", "kind": "choice", "values": ["fast", "fine"]},
      {"name": "output", "kind": "new-file", "ext": ["png"]}
    ],
    "env": {"PNSA_MODE": "{mode}"},
    "args": ["--in", "{input}", "--width={width}", "{output}"],
    "seconds": 30
  }]
}`

func parsed(t *testing.T, text string) Recipe {
	t.Helper()

	r, err := Parse([]byte(text))
	if err != nil {
		t.Fatalf("the recipe was refused: %v", err)
	}

	return r
}

func values(t *testing.T, pairs map[string]any) map[string]json.RawMessage {
	t.Helper()

	out := map[string]json.RawMessage{}

	for k, v := range pairs {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}

		out[k] = raw
	}

	return out
}

// places is a scratch folder and a folder of the person's, both native to
// the system the test runs on.
func places(t *testing.T) (scratch, theirs string) {
	t.Helper()

	return filepath.Join(t.TempDir(), "scratch"), t.TempDir()
}

func keyOf(t *testing.T, err error) string {
	t.Helper()

	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("want a refusal, got %v", err)
	}

	return refusal.Key
}

func TestAPlanNamesOnlyPlacesInTheScratchFolder(t *testing.T) {
	r := parsed(t, good)
	scratch, theirs := places(t)
	in := filepath.Join(theirs, "holiday photo.JPG")
	out := filepath.Join(theirs, "small.png")

	plan, err := r.Plan("resize", values(t, map[string]any{
		"input": in, "width": 800, "mode": "fine", "output": out,
	}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	wantIn := filepath.Join(scratch, "in-input.jpg")
	wantOut := filepath.Join(scratch, "out-output.png")

	if want := []string{"--in", wantIn, "--width=800", wantOut}; !reflect.DeepEqual(plan.Args, want) {
		t.Errorf("args = %q, want %q", plan.Args, want)
	}

	if want := []string{"PNSA_MODE=fine"}; !reflect.DeepEqual(plan.Env, want) {
		t.Errorf("env = %q, want %q", plan.Env, want)
	}

	if want := []Bring{{From: in, As: wantIn}}; !reflect.DeepEqual(plan.Brings, want) {
		t.Errorf("brings = %+v, want %+v", plan.Brings, want)
	}

	if want := []Take{{Made: wantOut, To: out}}; !reflect.DeepEqual(plan.Takes, want) {
		t.Errorf("takes = %+v, want %+v", plan.Takes, want)
	}

	for _, a := range append(append([]string{}, plan.Args...), plan.Env...) {
		if strings.Contains(a, theirs) {
			t.Errorf("the program is handed a place of the person's: %q", a)
		}
	}

	if plan.Class != Export || plan.Seconds != 30 || plan.Recipe != "shrink" || plan.Verb != "resize" {
		t.Errorf("plan = %+v", plan)
	}

	if !reflect.DeepEqual(plan.Commands, []string{"shrink"}) {
		t.Errorf("commands = %q", plan.Commands)
	}

	if want := `Shrink "` + in + `" to 800, fine, as "` + out + `"`; plan.Says.EN != want {
		t.Errorf("says %q, want %q", plan.Says.EN, want)
	}

	if want := "Смаляване на „" + in + "“ до 800, fine, като „" + out + "“"; plan.Says.BG != want {
		t.Errorf("says %q, want %q", plan.Says.BG, want)
	}
}

// refused is every way a plan is refused for its values, and the key each
// is refused with.
func refused(t *testing.T) map[string]string {
	t.Helper()

	r := parsed(t, good)
	scratch, theirs := places(t)
	in := filepath.Join(theirs, "a.jpg")
	out := filepath.Join(theirs, "b.png")
	sep := string(filepath.Separator)

	cases := []struct {
		name string
		verb string
		bend func(map[string]any)
		key  string
	}{
		{"an unknown verb", "sharpen", func(map[string]any) {}, "verb"},
		{"a value nobody asked for", "resize", func(v map[string]any) { v["extra"] = "x" }, "unknown"},
		{"a value left out", "resize", func(v map[string]any) { delete(v, "width") }, "missing"},
		{"a number as words", "resize", func(v map[string]any) { v["width"] = "800" }, "number"},
		{"a number with a fraction", "resize", func(v map[string]any) { v["width"] = 800.5 }, "number"},
		{"a number with a power", "resize", func(v map[string]any) { v["width"] = json.RawMessage("1e3") }, "number"},
		{"a number of twelve digits", "resize", func(v map[string]any) { v["width"] = json.RawMessage("123456789012") }, "number"},
		{"a number too small", "resize", func(v map[string]any) { v["width"] = 0 }, "range"},
		{"a number too large", "resize", func(v map[string]any) { v["width"] = 5001 }, "range"},
		{"a number that would be an option", "resize", func(v map[string]any) { v["width"] = -1 }, "range"},
		{"a choice not on the list", "resize", func(v map[string]any) { v["mode"] = "--exec" }, "choice"},
		{"a choice that is not words", "resize", func(v map[string]any) { v["mode"] = 3 }, "choice"},
		{"a place that is not whole", "resize", func(v map[string]any) { v["input"] = "a.jpg" }, "place"},
		{"a place with a way round", "resize", func(v map[string]any) { v["input"] = theirs + sep + ".." + sep + "a.jpg" }, "place"},
		{"a place with a line break", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, "a\nb.jpg") }, "place"},
		{"a place that turns the line round", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, "a\u202egnp.jpg") }, "place"},
		{"a place with a blank that is a letter", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, "a\u3164b.jpg") }, "place"},
		{"a place with a space that does not break", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, "a\u00a0b.jpg") }, "place"},
		{"a place with a character of nobody's", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, "a\ue000b.jpg") }, "place"},
		{"a place no card could show", "resize", func(v map[string]any) {
			v["input"] = filepath.Join(theirs, strings.Repeat("d"+sep, 2100), "a.jpg")
		}, "place"},
		{"a name longer than a name", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, strings.Repeat("a", 260)+".jpg") }, "place"},
		{"a place with a quotation mark", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, `a" to "b.jpg`) }, "place"},
		{"a place with a Bulgarian quotation mark", "resize", func(v map[string]any) { v["output"] = filepath.Join(theirs, "a\u201c и \u201eb.png") }, "place"},
		{"a place with angle quotation marks", "resize", func(v map[string]any) { v["output"] = filepath.Join(theirs, "a\u00bb \u00abb.png") }, "place"},
		{"a place with a curled quotation mark", "resize", func(v map[string]any) { v["output"] = filepath.Join(theirs, "a\u201d b.png") }, "place"},
		{"a place that is a number", "resize", func(v map[string]any) { v["input"] = 7 }, "place"},
		{"a kind of file not on the list", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, "a.svg") }, "kind"},
		{"an ending in letters that only look it", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, "a.j\u0440g") }, "kind"},
		{"an ending that folds into one", "resize", func(v map[string]any) { v["output"] = filepath.Join(theirs, "b.\u01f7ng") }, "kind"},
		{"a file with no ending", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, "a") }, "kind"},
		{"an output of another kind", "resize", func(v map[string]any) { v["output"] = filepath.Join(theirs, "b.sh") }, "kind"},
		{"an output over its own source", "resize", func(v map[string]any) { v["input"] = filepath.Join(theirs, "b.png") }, "same"},
		{"an option where a place belongs", "resize", func(v map[string]any) { v["input"] = "-o/etc/passwd.jpg" }, "place"},
	}

	got := map[string]string{}

	for _, c := range cases {
		v := map[string]any{"input": in, "width": 800, "mode": "fine", "output": out}
		c.bend(v)

		_, err := r.Plan(c.verb, values(t, v), scratch)
		if err == nil {
			t.Errorf("%s: planned", c.name)
			continue
		}

		got[c.name] = keyOf(t, err)

		if got[c.name] != c.key {
			t.Errorf("%s: refused as %q (%v), want %q", c.name, got[c.name], err, c.key)
		}
	}

	if _, err := r.Plan("resize", values(t, map[string]any{"input": in, "width": 800, "mode": "fine", "output": out}), "scratch"); err != nil {
		got["a scratch folder that is not whole"] = keyOf(t, err)
	}

	return got
}

func TestAPlanRefusesWhatItWasNotPromised(t *testing.T) {
	if len(refused(t)) < 30 {
		t.Error("some of the refusals were not tried")
	}
}

func TestARefusalSaysWhatWouldBeTaken(t *testing.T) {
	r := parsed(t, good)
	scratch, theirs := places(t)
	v := map[string]any{"input": filepath.Join(theirs, "a.jpg"), "width": 9000, "mode": "fine", "output": filepath.Join(theirs, "b.png")}

	var refusal *Refusal

	_, err := r.Plan("resize", values(t, v), scratch)
	if !errors.As(err, &refusal) {
		t.Fatal(err)
	}

	if want := map[string]string{"name": "width", "min": "1", "max": "5000"}; !reflect.DeepEqual(refusal.Args, want) {
		t.Errorf("a number out of range says %v, want %v", refusal.Args, want)
	}

	v["width"], v["mode"] = 8, "slow"

	_, err = r.Plan("resize", values(t, v), scratch)
	if !errors.As(err, &refusal) {
		t.Fatal(err)
	}

	if want := map[string]string{"name": "mode", "values": "fast, fine"}; !reflect.DeepEqual(refusal.Args, want) {
		t.Errorf("a wrong choice says %v, want %v", refusal.Args, want)
	}

	v["mode"], v["output"] = "fast", filepath.Join(theirs, "b.gif")

	_, err = r.Plan("resize", values(t, v), scratch)
	if !errors.As(err, &refusal) {
		t.Fatal(err)
	}

	if want := map[string]string{"name": "output", "ext": "png"}; !reflect.DeepEqual(refusal.Args, want) {
		t.Errorf("a wrong ending says %v, want %v", refusal.Args, want)
	}
}

func TestAPlanRefusesAScratchFolderAProgramCouldMisread(t *testing.T) {
	r := parsed(t, good)
	_, theirs := places(t)
	v := values(t, map[string]any{
		"input": filepath.Join(theirs, "a.jpg"), "width": 8, "mode": "fast", "output": filepath.Join(theirs, "b.png"),
	})

	for _, scratch := range []string{
		"", "scratch", filepath.Join(theirs, "s%d"), filepath.Join(theirs, "s*"),
		filepath.Join(theirs, "a b"), filepath.Join(theirs, "x") + string(filepath.Separator),
		filepath.Join(theirs, "s\n"), filepath.VolumeName(theirs) + string(filepath.Separator),
		filepath.Join(theirs, "s:msl"), filepath.Join(theirs, "папка"),
	} {
		if _, err := r.Plan("resize", v, scratch); err == nil {
			t.Errorf("planned in the scratch folder %q", scratch)
		} else if got := keyOf(t, err); got != "scratch" {
			t.Errorf("scratch %q refused as %q", scratch, got)
		}
	}
}

func TestTwoFilesOfOnePlanNeverMeet(t *testing.T) {
	text := strings.Replace(good,
		`{"name": "mode", "kind": "choice", "values": ["fast", "fine"]}`,
		`{"name": "mode", "kind": "file", "ext": ["png"]}`, 1)
	text = strings.Replace(text, `"env": {"PNSA_MODE": "{mode}"},`, `"env": {"PNSA_MODE": "{mode}"}, "folders": ["made"],`, 1)
	r := parsed(t, text)
	scratch, theirs := places(t)

	plan, err := r.Plan("resize", values(t, map[string]any{
		"input": filepath.Join(theirs, "a.png"), "mode": filepath.Join(theirs, "sub", "a.png"),
		"width": 8, "output": filepath.Join(theirs, "c.png"),
	}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}

	for _, b := range plan.Brings {
		if seen[b.As] {
			t.Errorf("two files brought as %q", b.As)
		}

		seen[b.As] = true
	}

	if want := []string{filepath.Join(scratch, "made")}; !reflect.DeepEqual(plan.Folders, want) {
		t.Errorf("folders = %q, want %q", plan.Folders, want)
	}
}

func TestWhereAProgramLeavesItsWork(t *testing.T) {
	text := strings.Replace(good, `{"name": "output", "kind": "new-file", "ext": ["png"]}`,
		`{"name": "output", "kind": "new-file", "ext": ["png"], "left_at": "made/in-input.png"}`, 1)
	text = strings.Replace(text, `"args": ["--in", "{input}", "--width={width}", "{output}"]`,
		`"folders": ["made"], "args": ["--in", "{input}", "--width={width}", "--outdir", "{scratch}/made"]`, 1)
	r := parsed(t, text)
	scratch, theirs := places(t)
	out := filepath.Join(theirs, "b.png")

	plan, err := r.Plan("resize", values(t, map[string]any{
		"input": filepath.Join(theirs, "a.jpg"), "width": 8, "mode": "fast", "output": out,
	}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	if want := []Take{{Made: filepath.Join(scratch, "made", "in-input.png"), To: out}}; !reflect.DeepEqual(plan.Takes, want) {
		t.Errorf("takes = %+v, want %+v", plan.Takes, want)
	}

	if got, want := plan.Args[len(plan.Args)-1], scratch+"/made"; got != want {
		t.Errorf("the folder is said as %q, want %q", got, want)
	}
}

func TestARecipeThatCouldDoMoreThanItSaysIsRefused(t *testing.T) {
	bend := func(old, new string) string {
		if !strings.Contains(good, old) {
			t.Fatalf("the sample has no %q", old)
		}

		return strings.Replace(good, old, new, 1)
	}

	// second is the sample with one more file to make.
	second := bend(`{"name": "output", "kind": "new-file", "ext": ["png"]}`,
		`{"name": "output", "kind": "new-file", "ext": ["png"]}, {"name": "copy", "kind": "new-file", "ext": ["png"], "left_at": "LEFT"}`)
	second = strings.ReplaceAll(second, ` {output}"`, ` {output} and {copy}"`)
	second = strings.Replace(second, `"seconds": 30`, `"folders": ["made"], "seconds": 30`, 1)

	left := func(first, other string) string {
		text := strings.Replace(second, `"ext": ["png"]}, {"name": "copy"`, `"ext": ["png"]`+first+`}, {"name": "copy"`, 1)

		return strings.Replace(text, "LEFT", other, 1)
	}

	many := func(n int, one string) string {
		return strings.TrimSuffix(strings.Repeat(one+", ", n), ", ")
	}

	// Each case: the recipe, and a piece of why it is refused.
	cases := map[string][2]string{
		"a field nobody knows":             {bend(`"format": 1,`, `"format": 1, "shell": "rm -rf ~",`), `unknown field "shell"`},
		"a field in other letters":         {bend(`"commands": ["shrink"]`, `"commands": ["shrink"], "COMMANDS": ["other"]`), `"COMMANDS" is given twice`},
		"a field given twice":              {bend(`"commands": ["shrink"]`, `"commands": ["shrink"], "commands": ["other"]`), `"commands" is given twice`},
		"a later format":                   {bend(`"format": 1,`, `"format": 2,`), "format 2"},
		"an id with a way out":             {bend(`"id": "shrink"`, `"id": "../shrink"`), "the id is"},
		"a name nobody would see whole":    {bend(`"name": "Shrink"`, `"name": "Shrink\u200b"`), "the name"},
		"a command with a place":           {bend(`"commands": ["shrink"]`, `"commands": ["/tmp/shrink"]`), "not a plain name"},
		"a command that is an option":      {bend(`"commands": ["shrink"]`, `"commands": ["-shrink"]`), "not a plain name"},
		"a command given twice":            {bend(`"commands": ["shrink"]`, `"commands": ["shrink", "shrink"]`), "given twice"},
		"no command":                       {bend(`"commands": ["shrink"]`, `"commands": []`), "one to 4 commands"},
		"five commands":                    {bend(`"commands": ["shrink"]`, `"commands": ["a", "b", "c", "d", "e"]`), "one to 4 commands"},
		"a shell as the program":           {bend(`"commands": ["shrink"]`, `"commands": ["shrink", "sh"]`), "runs what it is handed"},
		"an interpreter by its version":    {bend(`"commands": ["shrink"]`, `"commands": ["python3.12"]`), "runs what it is handed"},
		"an interpreter on Windows":        {bend(`"commands": ["shrink"]`, `"commands": ["PowerShell.exe"]`), "runs what it is handed"},
		"a script Windows would run":       {bend(`"commands": ["shrink"]`, `"commands": ["shrink.bat"]`), "runs what it is handed"},
		"a device as the program":          {bend(`"commands": ["shrink"]`, `"commands": ["nul"]`), "runs what it is handed"},
		"a class it may not have":          {bend(`"class": "export"`, `"class": "uninstall"`), "not one a recipe may have"},
		"changing in place":                {bend(`"class": "export"`, `"class": "change"`), "not one a recipe may have"},
		"reading that writes":              {bend(`"class": "export"`, `"class": "read"`), "a verb that reads makes no file"},
		"making a file nowhere":            {bend(`{"name": "output", "kind": "new-file", "ext": ["png"]}`, `{"name": "output", "kind": "file", "ext": ["png"]}`), "says where"},
		"a value nothing uses":             {bend(`"--width={width}", `, ``), `"width" is asked for and never used`},
		"a name nobody gave":               {bend(`"--width={width}"`, `"--width={height}"`), `names the value "height"`},
		"a brace left open":                {bend(`"--width={width}"`, `"--width={width"`), "left open"},
		"a brace closed twice":             {bend(`"--width={width}"`, `"--width={width}}"`), "stands alone"},
		"the kind of a number":             {bend(`"--width={width}"`, `"--width={width:kind}"`), "has no kind"},
		"another word after the colon":     {bend(`"--width={width}"`, `"--width={width:dir}"`), "not the name of a value"},
		"a place fixed in an argument":     {bend(`"--in"`, `"--config=/etc/shrink.conf"`), "outside the scratch folder"},
		"the home folder in an argument":   {bend(`"--in"`, `"~/.config/autostart/x.desktop"`), "outside the scratch folder"},
		"a drive in an argument":           {bend(`"--in"`, `"C:\\Windows\\x"`), "outside the scratch folder"},
		"the root as an argument":          {bend(`"--in"`, `"/"`), "outside the scratch folder"},
		"the home folder alone":            {bend(`"--in"`, `"~"`), "outside the scratch folder"},
		"a place glued to an option":       {bend(`"--in"`, `"-o/home/you/.bashrc"`), "outside the scratch folder"},
		"a place behind an at sign":        {bend(`"--in"`, `"@/etc/passwd"`), "outside the scratch folder"},
		"a share glued to an option":       {bend(`"--in"`, `"-o\\\\host\\share\\x"`), "outside the scratch folder"},
		"a folder beside the scratch one":  {bend(`"--in"`, `"{scratch}-other/x"`), "outside the scratch folder"},
		"a name beside the scratch one":    {bend(`"--in"`, `"{scratch}.bak"`), "outside the scratch folder"},
		"a field in capitals alone":        {bend(`"commands": ["shrink"]`, `"COMMANDS": ["shrink"]`), `"COMMANDS" is not a field`},
		"a field with a letter that folds": {bend(`"args": [`, `"arg\u017f": [`), "is not a field"},
		"a way up in an argument":          {bend(`"--in"`, `"{scratch}/../x"`), "a way up"},
		"an address in an argument":        {bend(`"--in"`, `"https://example.org/x"`), "names an address"},
		"a place fixed in a variable":      {bend(`"{mode}"}`, `"{mode} /etc/passwd"}`), "outside the scratch folder"},
		"the loader's variable":            {bend(`"PNSA_MODE"`, `"LD_PRELOAD"`), "does not begin with PNSA_"},
		"the path":                         {bend(`"PNSA_MODE"`, `"PATH"`), "does not begin with PNSA_"},
		"a number that may be negative":    {bend(`"min": 1`, `"min": -5`), "two limits"},
		"a number without an end":          {bend(`, "max": 5000`, ``), "two limits"},
		"a number past the limit":          {bend(`"max": 5000`, `"max": 2000000000`), "two limits"},
		"a choice that is an option":       {bend(`["fast", "fine"]`, `["fast", "--exec"]`), "not a plain name"},
		"a choice given twice":             {bend(`["fast", "fine"]`, `["fast", "fast"]`), "given twice"},
		"a file of any kind":               {bend(`"ext": ["jpg", "png"]`, `"ext": []`), "file endings"},
		"a kind with a dot":                {bend(`"ext": ["jpg", "png"]`, `"ext": [".jpg"]`), "not a plain name"},
		"an ending given twice":            {bend(`"ext": ["jpg", "png"]`, `"ext": ["jpg", "jpg"]`), "given twice"},
		"a kind nobody knows":              {bend(`"kind": "int"`, `"kind": "text"`), "not one a value may be"},
		"limits on a file":                 {bend(`"ext": ["jpg", "png"]}`, `"ext": ["jpg", "png"], "min": 1, "max": 2}`), "endings and nothing else"},
		"a name given twice":               {bend(`"name": "width"`, `"name": "input"`), `"input" is given twice`},
		"the scratch folder as a value":    {strings.ReplaceAll(bend(`"name": "mode"`, `"name": "scratch"`), "{mode}", "{scratch}"), `"scratch" cannot be used`},
		"nine values":                      {bend(`"params": [`, `"params": [`+many(5, `{"name": "x", "kind": "int", "min": 0, "max": 1}`)+`, `), "one to 8 values"},
		"no time limit":                    {bend(`"seconds": 30`, `"seconds": 0`), "time limit"},
		"all day":                          {bend(`"seconds": 30`, `"seconds": 90000`), "time limit"},
		"no Bulgarian":                     {bend(`, "bg": "Смаляване на {input} до {width}, {mode}, като {output}"`, ``), "is empty"},
		"words about a value it has not":   {bend(`"en": "Shrink {input}`, `"en": "Shrink {nothing}`), `the words name the value "nothing"`},
		"words about the scratch folder":   {bend(`"en": "Shrink {input}`, `"en": "Shrink {scratch} {input}`), `the words name the value "scratch"`},
		"words that hide where it writes":  {bend(`, as {output}", "bg"`, `", "bg"`), `do not say the value "output"`},
		"words that hide a choice":         {bend(`{width}, {mode}, as`, `{width} as`), `do not say the value "mode"`},
		"words with a place of their own":  {bend(`"en": "Shrink {input}`, `"en": "Save as /home/you/safe.png, from {input}`), "a place of their own"},
		"words longer than a card":         {bend(`"en": "Shrink {input}`, `"en": "`+strings.Repeat("Shrink ", 40)+`{input}`), "longer than 200"},
		"a dash in the words":              {bend(`"en": "Shrink {input}`, `"en": "Shrink \u2014 {input}`), "has a dash"},
		"a line break in the words":        {bend(`"en": "Shrink {input}`, `"en": "Shrink\n{input}`), "nobody would see"},
		"a folder outside":                 {bend(`"seconds": 30`, `"folders": ["../x"], "seconds": 30`), "not a plain name"},
		"a folder that is a device":        {bend(`"seconds": 30`, `"folders": ["nul"], "seconds": 30`), "name of a device"},
		"five folders":                     {bend(`"seconds": 30`, `"folders": ["a", "b", "c", "d", "e"], "seconds": 30`), "at most 4 folders"},
		"work left outside":                {left("", "../../home/x.png"), "not a place inside the scratch folder"},
		"work left under another name":     {left("", "/etc/x.png"), "not a place inside the scratch folder"},
		"work left with another ending":    {left("", "made/x.gif"), "one ending"},
		"work left in no folder of its":    {left("", "other/x.png"), `"other" is not one the verb makes`},
		"work left at a device":            {left("", "made/con.png"), "name of a device"},
		"work left over a file brought":    {left("", "in-input.png"), "kept for the files brought in"},
		"two files left at one place":      {left(`, "left_at": "made/x.png"`, "made/x.png"), "both left at"},
		"a file to read left somewhere":    {bend(`"ext": ["jpg", "png"]}`, `"ext": ["png"], "left_at": "x.png"}`), "only a new file"},
		"a nul in an argument":             {bend(`"--in"`, `"--in\u0000"`), "nobody would see"},
		"a hidden mark in an argument":     {bend(`"--in"`, `"--in\u202e"`), "nobody would see"},
		"an argument without end":          {bend(`"--in"`, `"`+strings.Repeat("a", 5000)+`"`), "longer than 4096"},
		"sixty-five arguments":             {bend(`"args": [`, `"args": [`+many(62, `"-v"`)+`, `), "one to 64 arguments"},
		"twenty-five verbs":                {`{"format":1,"id":"many","name":"Many","commands":["many"],"verbs":[` + many(25, `{"id":"v","class":"read","says":{"en":"Read {a}","bg":"Четене на {a}"},"params":[{"name":"a","kind":"file","ext":["png"]}],"args":["{a}"],"seconds":5}`) + `]}`, "one to 24 verbs"},
		"two recipes in one":               {good + good, "something follows"},
		"a verb given twice":               {bend(`"verbs": [{`, `"verbs": [{"id":"resize","class":"read","says":{"en":"Read {a}","bg":"Четене на {a}"},"params":[{"name":"a","kind":"file","ext":["png"]}],"args":["{a}"],"seconds":5},{`), `the verb "resize" is given twice`},
	}

	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}

	sort.Strings(names)

	for _, name := range names {
		_, err := Parse([]byte(cases[name][0]))
		if err == nil {
			t.Errorf("%s: taken", name)

			continue
		}

		if !strings.Contains(err.Error(), cases[name][1]) {
			t.Errorf("%s: refused for another reason: %v", name, err)
		}
	}

	// What the rules about places must leave alone: a division in a script,
	// a line break written out, the scratch folder and what is inside it.
	parsed(t, bend(`"--in"`, `"a / b", "%m\\n", "{scratch}", "file://{scratch}/profile", "--dir={scratch}/made/x.d"`))

	// The two samples the cases bend are good as they stand.
	parsed(t, left("", "made/x.png"))

	if _, err := Parse([]byte(strings.Repeat(" ", MostBytes) + good)); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Errorf("a recipe larger than the limit: %v", err)
	}
}

func TestTwoNewFilesAreNeverOne(t *testing.T) {
	text := strings.Replace(good, `{"name": "output", "kind": "new-file", "ext": ["png"]}`,
		`{"name": "output", "kind": "new-file", "ext": ["png"]}, {"name": "copy", "kind": "new-file", "ext": ["png"]}`, 1)
	text = strings.ReplaceAll(text, ` {output}"`, ` {output} and {copy}"`)
	text = strings.Replace(text, `"{output}"]`, `"{output}", "{copy}"]`, 1)
	text = strings.Replace(text, `"env": {"PNSA_MODE": "{mode}"}`, `"env": {"PNSA_ZED": "{width}", "PNSA_MODE": "{mode}", "PNSA_ALSO": "{input:kind}"}`, 1)
	r := parsed(t, text)
	scratch, theirs := places(t)
	v := map[string]any{
		"input": filepath.Join(theirs, "a.JPG"), "width": 8, "mode": "fast",
		"output": filepath.Join(theirs, "b.png"), "copy": filepath.Join(theirs, "b.png"),
	}

	_, err := r.Plan("resize", values(t, v), scratch)
	if err == nil || keyOf(t, err) != "same" {
		t.Fatalf("two new files with one name: %v", err)
	}

	v["copy"] = filepath.Join(theirs, "c.png")

	plan, err := r.Plan("resize", values(t, v), scratch)
	if err != nil {
		t.Fatal(err)
	}

	if len(plan.Takes) != 2 || plan.Takes[0].Made == plan.Takes[1].Made {
		t.Errorf("takes = %+v", plan.Takes)
	}

	// In order of name, and the kind is the ending in plain small letters.
	if want := []string{"PNSA_ALSO=jpg", "PNSA_MODE=fast", "PNSA_ZED=8"}; !reflect.DeepEqual(plan.Env, want) {
		t.Errorf("env = %q, want %q", plan.Env, want)
	}
}

func TestARecipeMadeByHandIsHeldToTheSameRules(t *testing.T) {
	scratch, theirs := places(t)
	v := values(t, map[string]any{"n": 1, "input": filepath.Join(theirs, "a.png")})

	for name, r := range map[string]Recipe{
		"a number with no limits": {Format: 1, ID: "by-hand", Name: "By hand", Commands: []string{"x"}, Verbs: []Verb{{
			ID: "vv", Class: Read, Seconds: 1, Says: Words{EN: "Read {n}", BG: "Четене на {n}"},
			Params: []Param{{Name: "n", Kind: Int}}, Args: []string{"{n}"},
		}}},
		"a brace left open": {Format: 1, ID: "by-hand", Name: "By hand", Commands: []string{"x"}, Verbs: []Verb{{
			ID: "vv", Class: Read, Seconds: 1, Says: Words{EN: "Read {input}", BG: "Четене на {input}"},
			Params: []Param{{Name: "input", Kind: File, Ext: []string{"png"}}}, Args: []string{"{input"},
		}}},
		"nothing at all": {},
	} {
		if _, err := r.Plan("vv", v, scratch); err == nil {
			t.Errorf("%s: planned", name)
		}
	}
}

func TestAWindowsPlaceIsAFileOnADriveAndNothingElse(t *testing.T) {
	for place, want := range map[string]bool{
		`C:\Users\you\Pictures\a.png`:     true,
		`d:\a b\c.png`:                    true,
		`\\other-computer\share\a.png`:    false,
		`\\.\pipe\x.png`:                  false,
		`\\?\C:\a.png`:                    false,
		`C:\Users\you\app.exe:x.png`:      false,
		`C:\Users\you\nul.png`:            false,
		`C:\Users\you\COM1\a.png`:         false,
		`C:\Users\you\a.png.`:             false,
		`C:\Users\you\a .png\b.png `:      false,
		`C:a.png`:                         false,
		`C:\Users\you\what?.png`:          false,
		`C:\Users/you\a.png`:              false,
		`C:\Users\you\console.png`:        true,
		`C:\Users\you\com10.png`:          true,
		`C:\Users\you\Снимки\почивка.png`: true,
	} {
		if got := onADrive(place); got != want {
			t.Errorf("%s: on a drive = %v, want %v", place, got, want)
		}
	}
}

func TestAReadingVerbWritesNothing(t *testing.T) {
	r := parsed(t, `{"format":1,"id":"look","name":"Look","commands":["look"],"verbs":[{
		"id":"measure","class":"read",
		"says":{"en":"Measure {input}","bg":"Измерване на {input}"},
		"params":[{"name":"input","kind":"file","ext":["png"]}],
		"args":["{input}"],"seconds":5}]}`)
	scratch, theirs := places(t)

	plan, err := r.Plan("measure", values(t, map[string]any{"input": filepath.Join(theirs, "a.png")}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	if len(plan.Takes) != 0 || plan.Class != Read {
		t.Errorf("plan = %+v", plan)
	}
}

func TestTheBuiltInRecipesAreAllGood(t *testing.T) {
	all, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"ffmpeg", "gimp", "imagemagick", "libreoffice"}

	var got []string
	for _, r := range all {
		got = append(got, r.ID)
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("built in: %q, want %q", got, want)
	}

	// A copy is handed out: nobody changes the built-in ones for the next
	// reader.
	all[0].Verbs[0].Args[0] = "changed"

	again, _ := Builtin()
	if again[0].Verbs[0].Args[0] == "changed" {
		t.Error("the built-in recipes can be changed by whoever read them")
	}
}

func TestEveryBuiltInVerbPlans(t *testing.T) {
	all, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range all {
		for _, v := range r.Verbs {
			scratch, theirs := places(t)
			given := map[string]any{}

			for _, p := range v.Params {
				switch p.Kind {
				case File, NewFile:
					given[p.Name] = filepath.Join(theirs, p.Name+"."+p.Ext[0])
				case Int:
					given[p.Name] = *p.Min
				case Choice:
					given[p.Name] = p.Values[0]
				}
			}

			plan, err := r.Plan(v.ID, values(t, given), scratch)
			if err != nil {
				t.Errorf("%s %s: %v", r.ID, v.ID, err)
				continue
			}

			for _, a := range append(append([]string{plan.Says.EN, plan.Says.BG}, plan.Args...), plan.Env...) {
				if strings.ContainsAny(a, "{}") {
					t.Errorf("%s %s: a brace is left in %q", r.ID, v.ID, a)
				}
			}

			for _, said := range []string{plan.Says.EN, plan.Says.BG} {
				for _, value := range given {
					if place, ok := value.(string); ok && !strings.Contains(said, place) {
						t.Errorf("%s %s: %q does not say %q", r.ID, v.ID, said, place)
					}
				}
			}

			for _, take := range plan.Takes {
				if !strings.HasPrefix(take.Made, scratch+string(filepath.Separator)) {
					t.Errorf("%s %s: work is expected outside the scratch folder, at %q", r.ID, v.ID, take.Made)
				}
			}
		}
	}
}

func TestWhichRecipesThisComputerCanUse(t *testing.T) {
	all, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}

	// An old GIMP under the plain name, a new one beside it; LibreOffice
	// under its second name; an ImageMagick from before the recipe.
	here := map[string][2]string{
		"gimp-console":     {"/usr/bin/gimp-console", "2.10.38"},
		"gimp-console-3.0": {"/usr/bin/gimp-console-3.0", "3.0.4"},
		"libreoffice":      {"/usr/bin/libreoffice", ""},
		"ffmpeg":           {"/usr/bin/ffmpeg", "7:8.0.1-3ubuntu2"},
		"magick":           {"/usr/bin/magick", "6.9.12"},
	}

	found := Match(append(all, all...), func(command string) (string, string, bool) {
		p, ok := here[command]

		return p[0], p[1], ok
	})

	var got []string
	for _, f := range found {
		got = append(got, f.Recipe.ID+"="+f.Command+"@"+f.Program+" "+f.Version)
	}

	want := []string{
		"ffmpeg=ffmpeg@/usr/bin/ffmpeg 7:8.0.1-3ubuntu2",
		"gimp=gimp-console-3.0@/usr/bin/gimp-console-3.0 3.0.4",
		"libreoffice=libreoffice@/usr/bin/libreoffice ",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}

func TestAVersionOlderThanTheRecipeKnows(t *testing.T) {
	r := parsed(t, strings.Replace(good, `"name": "Shrink",`, `"name": "Shrink", "from": "7.1",`, 1))

	for version, want := range map[string]bool{
		"7.1": true, "7.1.2-18": true, "8:7.1.2.18+dfsg1-1": true, "10.0": true, "7.10": true,
		"7.0.9": false, "6.9.12": false, "8:6.9.11.60+dfsg-1.6": false, "0000007.1": true, "0000007.0": false,
		"": true, "unknown": true, "git-abc": true,
	} {
		if got := r.Fits(version); got != want {
			t.Errorf("version %q fits = %v, want %v", version, got, want)
		}
	}

	if !parsed(t, good).Fits("0.1") {
		t.Error("a recipe that names no version refused one")
	}

	if _, err := Parse([]byte(strings.Replace(good, `"name": "Shrink",`, `"name": "Shrink", "from": "new",`, 1))); err == nil {
		t.Error("a version that is not numbers was taken")
	}
}

func TestEveryRefusalHasAKey(t *testing.T) {
	produced := map[string]bool{}
	for _, key := range refused(t) {
		produced[key] = true
	}

	listed := map[string]bool{}

	for _, k := range RefusalKeys() {
		if listed[k] {
			t.Errorf("the key %q is listed twice", k)
		}

		listed[k] = true

		if !produced[k] {
			t.Errorf("the key %q is listed and no refusal carries it", k)
		}
	}

	for k := range produced {
		if !listed[k] {
			t.Errorf("a refusal carries the key %q, which is not listed", k)
		}
	}
}
