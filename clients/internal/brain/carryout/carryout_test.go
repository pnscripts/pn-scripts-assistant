package carryout

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/recipes"
	"pn-scripts-assistant/internal/brain/sandbox"
)

// testStart is when these tests began.
var testStart = time.Now()

func TestMain(m *testing.M) {
	if sandbox.Main() {
		return
	}

	sandbox.Enable()
	os.Exit(m.Run())
}

func needClosing(t *testing.T) {
	t.Helper()

	if !sandbox.CanClose() {
		t.Skip("this machine cannot close a program in")
	}
}

// place is a person's folder with a photo and a diary in it, a scratch
// name nobody has, and a stand-in program that does what script says.
type place struct {
	home, photo, diary, scratch, program string
}

func stage(t *testing.T, script string) place {
	t.Helper()

	base := t.TempDir()
	p := place{
		home:    filepath.Join(base, "home"),
		scratch: filepath.Join(base, "work", "u1"),
		program: filepath.Join(base, "bin", "standin"),
	}

	p.photo, p.diary = filepath.Join(p.home, "photo.txt"), filepath.Join(p.home, "diary.txt")

	// Whatever the stand-in starts ends with the test, or the test fails.
	nothingOutlives(t, base)

	for _, d := range []string{p.home, filepath.Dir(p.scratch), filepath.Dir(p.program)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	os.WriteFile(p.photo, []byte("the photo"), 0o644)
	os.WriteFile(p.diary, []byte("the secret"), 0o644)

	if err := os.WriteFile(p.program, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	return p
}

// plan is an export of the photo to a new name, as recipes would make it.
func (p place) plan(to string) recipes.Plan {
	return recipes.Plan{
		Recipe: "standin", Verb: "copy", Class: recipes.Export, Seconds: 20,
		Args:   []string{filepath.Join(p.scratch, "in-input.txt"), filepath.Join(p.scratch, "out-output.txt")},
		Brings: []recipes.Bring{{From: p.photo, As: filepath.Join(p.scratch, "in-input.txt")}},
		Takes:  []recipes.Take{{Made: filepath.Join(p.scratch, "out-output.txt"), To: to}},
	}
}

func keyOf(err error) string {
	var r *Refusal

	if errors.As(err, &r) {
		return r.Key
	}

	return ""
}

// nothingLeft is that the scratch folder is gone and the person's folder
// holds exactly the names given.
func (p place) nothingLeft(t *testing.T, names ...string) {
	t.Helper()

	if _, err := os.Lstat(p.scratch); err == nil {
		t.Error("the scratch folder was left behind")
	}

	entries, _ := os.ReadDir(p.home)

	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}

	if strings.Join(got, ",") != strings.Join(names, ",") {
		t.Errorf("the person's folder holds %v, want %v", got, names)
	}

	if b, _ := os.ReadFile(p.photo); string(b) != "the photo" {
		t.Errorf("the file that was only to be read was changed: %q", b)
	}
}

func TestWhatTheProgramMadeIsTakenOutUnderANewName(t *testing.T) {
	needClosing(t)

	p := stage(t, `tr a-z A-Z < "$1" > "$2"; echo "done with $(basename "$1")"`)
	to := filepath.Join(p.home, "shout.txt")

	res, err := Out(context.Background(), p.plan(to), p.program, p.scratch)
	if err != nil {
		t.Fatalf("%v (%s)", err, res.Output)
	}

	if b, _ := os.ReadFile(to); string(b) != "THE PHOTO" {
		t.Errorf("the new file holds %q", b)
	}

	if len(res.Made) != 1 || res.Made[0] != to || res.Output != "done with in-input.txt" {
		t.Errorf("the result: %+v", res)
	}

	p.nothingLeft(t, "diary.txt", "photo.txt", "shout.txt")
}

func TestANameThatIsTakenIsNeverWrittenOver(t *testing.T) {
	needClosing(t)

	p := stage(t, `cp "$1" "$2"`)

	// Taken before anything starts: nothing is started at all.
	err := Check(p.plan(p.diary))
	if keyOf(err) != "taken" {
		t.Fatalf("a taken name was not seen beforehand: %v", err)
	}

	if _, err := Out(context.Background(), p.plan(p.diary), p.program, p.scratch); keyOf(err) != "taken" {
		t.Fatalf("a taken name: %v", err)
	}

	// Taken while the program worked: the disk refuses at the taking.
	to := filepath.Join(p.home, "new.txt")

	beforeTaking = func() { os.WriteFile(to, []byte("somebody else's"), 0o644) }
	defer func() { beforeTaking = func() {} }()

	if _, err := Out(context.Background(), p.plan(to), p.program, p.scratch); keyOf(err) != "taken" {
		t.Fatalf("a name taken meanwhile: %v", err)
	}

	if b, _ := os.ReadFile(to); string(b) != "somebody else's" {
		t.Errorf("the file that appeared meanwhile was written over: %q", b)
	}

	if b, _ := os.ReadFile(p.diary); string(b) != "the secret" {
		t.Errorf("the diary was written over: %q", b)
	}

	p.nothingLeft(t, "diary.txt", "new.txt", "photo.txt")
}

func TestHalfAResultIsNone(t *testing.T) {
	needClosing(t)

	p := stage(t, `cp "$1" "$2"; cp "$1" "$3"`)
	first, second := filepath.Join(p.home, "one.txt"), filepath.Join(p.home, "two.txt")

	plan := p.plan(first)
	plan.Args = append(plan.Args, filepath.Join(p.scratch, "out-other.txt"))
	plan.Takes = append(plan.Takes, recipes.Take{Made: filepath.Join(p.scratch, "out-other.txt"), To: second})

	beforeTaking = func() { os.WriteFile(second, []byte("somebody else's"), 0o644) }
	defer func() { beforeTaking = func() {} }()

	res, err := Out(context.Background(), plan, p.program, p.scratch)
	if keyOf(err) != "taken" || len(res.Made) != 0 {
		t.Fatalf("%v, %+v", err, res)
	}

	p.nothingLeft(t, "diary.txt", "photo.txt", "two.txt")
}

func TestTheProgramIsShutInWithTheFileItWasBrought(t *testing.T) {
	needClosing(t)

	t.Setenv("MY_API_TOKEN", "not-for-the-program")

	p := stage(t, `
cat "@DIARY@" 2>/dev/null
ls "@DIR@" 2>/dev/null
echo x > "@DIR@/planted.txt" 2>/dev/null
echo x >> "$(readlink "$1")" 2>/dev/null
rm -f "$(readlink "$1")" 2>/dev/null
echo "home=$HOME tmp=$TMPDIR token=$MY_API_TOKEN pnsa=$PNSA_WIDTH"
pwd
cp "$1" "$2"`)

	body, _ := os.ReadFile(p.program)
	body = []byte(strings.NewReplacer("@DIARY@", p.diary, "@DIR@", p.home).Replace(string(body)))
	os.WriteFile(p.program, body, 0o755)

	to := filepath.Join(p.home, "copy.txt")
	plan := p.plan(to)
	plan.Env = []string{"PNSA_WIDTH=800"}

	res, err := Out(context.Background(), plan, p.program, p.scratch)
	if err != nil {
		t.Fatalf("%v (%s)", err, res.Output)
	}

	for _, never := range []string{"the secret", "diary.txt", "not-for-the-program"} {
		if strings.Contains(res.Output, never) {
			t.Errorf("the program got at %q:\n%s", never, res.Output)
		}
	}

	want := "home=" + p.scratch + "/_home tmp=" + p.scratch + "/_tmp token= pnsa=800\n" + p.scratch
	if !strings.Contains(res.Output, want) {
		t.Errorf("the program was not started where and how it should be:\n%s\nwant:\n%s", res.Output, want)
	}

	p.nothingLeft(t, "copy.txt", "diary.txt", "photo.txt")
}

func TestAProgramThatFailsLeavesNothing(t *testing.T) {
	needClosing(t)

	p := stage(t, `cp "$1" "$2"; echo "cannot read that" >&2; exit 3`)
	to := filepath.Join(p.home, "new.txt")

	res, err := Out(context.Background(), p.plan(to), p.program, p.scratch)

	var r *Refusal
	if !errors.As(err, &r) || r.Key != "failed" || r.Args["code"] != "3" || res.Output != "cannot read that" {
		t.Fatalf("%v, %+v", err, res)
	}

	p.nothingLeft(t, "diary.txt", "photo.txt")
}

func TestAProgramThatMadeNothingIsNotBelieved(t *testing.T) {
	needClosing(t)

	for name, script := range map[string]string{
		"nothing":  `true`,
		"empty":    `: > "$2"`,
		"a link":   `ln -s /etc/hostname "$2"`,
		"a folder": `mkdir "$2"`,
	} {
		p := stage(t, script)
		to := filepath.Join(p.home, "new.txt")

		if _, err := Out(context.Background(), p.plan(to), p.program, p.scratch); keyOf(err) != "nothing" {
			t.Errorf("%s: %v", name, err)
		}

		p.nothingLeft(t, "diary.txt", "photo.txt")
	}
}

func TestAProgramHasAsLongAsItsRecipeSays(t *testing.T) {
	needClosing(t)

	// It starts a helper of its own and both wait: both must be gone.
	p := stage(t, `sleep 300 & echo started; sleep 300`)
	plan := p.plan(filepath.Join(p.home, "new.txt"))
	plan.Seconds = 1

	began := time.Now()

	res, err := Out(context.Background(), plan, p.program, p.scratch)
	if keyOf(err) != "slow" || res.Output != "started" {
		t.Fatalf("%v, %+v", err, res)
	}

	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("stopping took %s", took)
	}

	p.nothingLeft(t, "diary.txt", "photo.txt")

	// Stopped by whoever asked, it says so and not that it was slow.
	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		time.Sleep(300 * time.Millisecond)
		cancel()
	}()

	plan.Seconds = 60

	if _, err := Out(ctx, plan, p.program, p.scratch); keyOf(err) != "stopped" {
		t.Fatalf("%v", err)
	}

	p.nothingLeft(t, "diary.txt", "photo.txt")
}

func TestWhatAProgramPrintsIsCutAndCleaned(t *testing.T) {
	needClosing(t)

	p := stage(t, `printf 'ok \033[31mred\033[0m \342\200\256reversed\342\200\254 \377 end\n'; head -c 200000 /dev/zero | tr '\0' 'x'; cp "$1" "$2"`)

	res, err := Out(context.Background(), p.plan(filepath.Join(p.home, "new.txt")), p.program, p.scratch)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(res.Output, "ok [31mred[0m reversed  end\n") {
		t.Errorf("what was printed was not cleaned: %q", res.Output[:60])
	}

	if len(res.Output) > MostOutput+100 || !strings.Contains(res.Output, "more bytes were not kept") {
		t.Errorf("what was printed was not cut: %d bytes", len(res.Output))
	}
}

func TestWhatIsNotAFileIsNotBrought(t *testing.T) {
	needClosing(t)

	p := stage(t, `cp "$1" "$2"`)
	to := filepath.Join(p.home, "new.txt")

	for name, from := range map[string]string{
		"missing":  filepath.Join(p.home, "gone.txt"),
		"a folder": p.home,
		"a device": "/dev/zero",
	} {
		plan := p.plan(to)
		plan.Brings[0].From = from

		if _, err := Out(context.Background(), plan, p.program, p.scratch); keyOf(err) != "input" {
			t.Errorf("%s: %v", name, err)
		}
	}

	// A link to a file is the file.
	link := filepath.Join(filepath.Dir(p.program), "link.txt")
	os.Symlink(p.photo, link)

	plan := p.plan(to)
	plan.Brings[0].From = link

	if _, err := Out(context.Background(), plan, p.program, p.scratch); err != nil {
		t.Errorf("a link to a file was not brought: %v", err)
	}

	plan = p.plan(filepath.Join(p.home, "no", "such", "new.txt"))
	if _, err := Out(context.Background(), plan, p.program, p.scratch); keyOf(err) != "folder" {
		t.Errorf("a folder that is not there: %v", err)
	}
}

func TestAPlanNotMadeForItsScratchFolderIsRefused(t *testing.T) {
	needClosing(t)

	p := stage(t, `cp "$1" "$2"`)
	to := filepath.Join(p.home, "new.txt")

	bends := map[string]func(*recipes.Plan){
		"brought outside":  func(pl *recipes.Plan) { pl.Brings[0].As = filepath.Join(p.home, "in-input.txt") },
		"brought deeper":   func(pl *recipes.Plan) { pl.Brings[0].As = filepath.Join(p.scratch, "a", "in.txt") },
		"taken from above": func(pl *recipes.Plan) { pl.Takes[0].Made = filepath.Join(p.scratch, "..", "..", "home", "diary.txt") },
		"taken elsewhere":  func(pl *recipes.Plan) { pl.Takes[0].Made = p.diary },
		"a folder outside": func(pl *recipes.Plan) { pl.Folders = []string{filepath.Join(p.home, "made")} },
	}

	for name, bend := range bends {
		plan := p.plan(to)
		bend(&plan)

		if _, err := Out(context.Background(), plan, p.program, p.scratch); keyOf(err) != "scratch" {
			t.Errorf("%s: %v", name, err)
		}
	}

	// A scratch folder somebody already has is not shared.
	os.MkdirAll(p.scratch, 0o700)

	if _, err := Out(context.Background(), p.plan(to), p.program, p.scratch); keyOf(err) != "scratch" {
		t.Errorf("a scratch folder that exists: %v", err)
	}

	os.Remove(p.scratch)
	p.nothingLeft(t, "diary.txt", "photo.txt")
}

func TestNothingStartsWhereItCannotBeShutIn(t *testing.T) {
	p := stage(t, `echo ran > "`+"MARK"+`"`)
	mark := filepath.Join(filepath.Dir(p.program), "ran.txt")

	body, _ := os.ReadFile(p.program)
	os.WriteFile(p.program, []byte(strings.Replace(string(body), "MARK", mark, 1)), 0o755)

	wasClose, wasTmp := canClose, canOwnTmp
	defer func() { canClose, canOwnTmp = wasClose, wasTmp }()

	plan := p.plan(filepath.Join(p.home, "new.txt"))

	canClose = func() bool { return false }

	if err := Ready(plan); keyOf(err) != "closed" {
		t.Fatalf("%v", err)
	}

	if _, err := Out(context.Background(), plan, p.program, p.scratch); keyOf(err) != "closed" {
		t.Fatalf("%v", err)
	}

	canClose = func() bool { return true }
	canOwnTmp = func() bool { return false }

	plan.Needs = []string{recipes.OwnTmp}

	if err := Ready(plan); keyOf(err) != "owntmp" {
		t.Fatalf("%v", err)
	}

	if _, err := Out(context.Background(), plan, p.program, p.scratch); keyOf(err) != "owntmp" {
		t.Fatalf("%v", err)
	}

	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the program was started")
	}

	p.nothingLeft(t, "diary.txt", "photo.txt")
}

func TestAScratchFolderIsThisPersonsOwnAndOldOnesGo(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	first, err := NewScratch()
	if err != nil {
		t.Fatal(err)
	}

	base := filepath.Dir(first)

	if info, err := os.Stat(base); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("the folder of scratch folders: %v, %v", info, err)
	}

	if _, err := os.Lstat(first); err == nil {
		t.Error("the scratch folder itself is for Out to make")
	}

	// What recipes asks of a scratch folder holds for the name.
	all, err := recipes.Builtin()
	if err != nil {
		t.Fatal(err)
	}

	// Asked with no values, a good scratch folder is refused for the
	// values and a bad one for itself.
	var r *recipes.Refusal

	if _, err := all[0].Plan(all[0].Verbs[0].ID, nil, first); !errors.As(err, &r) || r.Key != "missing" {
		t.Errorf("recipes does not take the scratch folder: %v", err)
	}

	// Left by a run that was cut short, one long ago and one just now.
	old, fresh := filepath.Join(base, "uold"), filepath.Join(base, "ufresh")
	os.MkdirAll(filepath.Join(old, "locked"), 0o700)
	os.WriteFile(filepath.Join(old, "locked", "f"), []byte("x"), 0o600)
	os.Chmod(filepath.Join(old, "locked"), 0o500)
	os.MkdirAll(fresh, 0o700)

	long := time.Now().Add(-kept - time.Hour)
	os.Chtimes(old, long, long)

	second, err := NewScratch()
	if err != nil || second == first {
		t.Fatalf("%q, %v", second, err)
	}

	if _, err := os.Lstat(old); err == nil {
		t.Error("an old scratch folder was left")
	}

	if _, err := os.Lstat(fresh); err != nil {
		t.Error("a scratch folder that may be in use was removed")
	}

	// A folder others can read is not used.
	os.Chmod(base, 0o755)

	if _, err := NewScratch(); keyOf(err) != "scratch" {
		t.Errorf("a folder others read: %v", err)
	}
}

func TestEveryRefusalHasItsKey(t *testing.T) {
	known := map[string]bool{}
	for _, k := range Keys() {
		if known[k] {
			t.Errorf("%q twice", k)
		}

		known[k] = true
	}

	src, err := os.ReadFile("carryout.go")
	if err != nil {
		t.Fatal(err)
	}

	for _, part := range strings.Split(string(src), `refuse("`)[1:] {
		key := part[:strings.Index(part, `"`)]
		if !known[key] {
			t.Errorf("the refusal %q is not among Keys", key)
		}

		delete(known, key)
		known[key] = true
	}
}
