//go:build !windows

package carryout

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/recipes"
	"pn-scripts-assistant/internal/brain/sandbox"
)

/*
 * The built-in recipes carried out with the real programs, shut in the
 * way the assistant shuts them in. A program that is not on this computer
 * is skipped and said so, unless PN_TEST_RECIPE_PROGRAMS is set, which is
 * for a place that promises to have them all. None opens a window, makes
 * a sound or reaches the network (it could not).
 */

func realProgram(t *testing.T, id string) (recipes.Recipe, string) {
	t.Helper()

	if testing.Short() {
		t.Skip("starts a real program")
	}

	needClosing(t)

	all, err := recipes.Builtin()
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range all {
		if r.ID != id {
			continue
		}

		for _, c := range r.Commands {
			if p, err := exec.LookPath(c); err == nil {
				return r, p
			}
		}

		if os.Getenv("PN_TEST_RECIPE_PROGRAMS") != "" {
			t.Fatalf("none of %q is on this computer, and it was promised", r.Commands)
		}

		t.Skipf("none of %q is on this computer", r.Commands)
	}

	t.Fatalf("no built-in recipe %q", id)

	return recipes.Recipe{}, ""
}

func given(t *testing.T, pairs map[string]any) map[string]json.RawMessage {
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

// used plans a verb and carries it out in a scratch folder of its own.
func used(t *testing.T, r recipes.Recipe, program, verb string, pairs map[string]any, bend func(*recipes.Plan)) (Result, error) {
	t.Helper()

	base := t.TempDir()
	nothingOutlives(t, base)

	scratch := filepath.Join(base, "u1")

	plan, err := r.Plan(verb, given(t, pairs), scratch)
	if err != nil {
		t.Fatal(err)
	}

	if bend != nil {
		bend(&plan)
	}

	res, err := Out(context.Background(), plan, program, scratch)

	if _, gone := os.Lstat(scratch); gone == nil {
		t.Error("the scratch folder was left behind")
	}

	return res, err
}

func picture(t *testing.T, path string, w, h int) {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, w, h))

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 255 / w), G: uint8(y * 255 / h), B: 120, A: 255})
		}
	}

	var b bytes.Buffer

	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func sizeOf(t *testing.T, path string) (int, int, string) {
	t.Helper()

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	defer f.Close()

	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		t.Fatalf("%s is not a picture: %v", path, err)
	}

	return cfg.Width, cfg.Height, format
}

// tone writes seconds of a quiet sine as a 16-bit mono WAV file.
func tone(t *testing.T, path string, seconds int) {
	t.Helper()

	const rate = 8000

	samples := rate * seconds

	var b bytes.Buffer

	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+samples*2))
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint32(rate))
	binary.Write(&b, binary.LittleEndian, uint32(rate*2))
	binary.Write(&b, binary.LittleEndian, uint16(2))
	binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(samples*2))

	for i := 0; i < samples; i++ {
		binary.Write(&b, binary.LittleEndian, int16(3000*math.Sin(2*math.Pi*440*float64(i)/rate)))
	}

	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The person's name for a file is theirs, whatever a program would read
// into it, and whatever letters it is in.
const awkward = "лято %d [1] *.png"

func TestImageMagickShutIn(t *testing.T) {
	r, program := realProgram(t, "imagemagick")
	theirs := t.TempDir()
	in, out := filepath.Join(theirs, awkward), filepath.Join(theirs, "малка снимка.jpg")
	picture(t, in, 400, 300)

	res, err := used(t, r, program, "resize", map[string]any{"input": in, "width": 100, "output": out}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, res.Output)
	}

	if w, h, format := sizeOf(t, out); w != 100 || h != 75 || format != "jpeg" {
		t.Errorf("the copy is %dx%d %s", w, h, format)
	}

	res, err = used(t, r, program, "measure", map[string]any{"input": in}, nil)
	if err != nil || res.Output != "400 x 300 pixels, PNG" || len(res.Made) != 0 {
		t.Errorf("measured: %+v, %v", res, err)
	}

	if left, _ := os.ReadDir(theirs); len(left) != 2 {
		t.Errorf("the person's folder holds %d things, want the photo and its copy", len(left))
	}
}

func TestFFmpegShutIn(t *testing.T) {
	r, program := realProgram(t, "ffmpeg")
	theirs := t.TempDir()
	in, out := filepath.Join(theirs, "tone.wav"), filepath.Join(theirs, "tone.flac")
	tone(t, in, 2)

	res, err := used(t, r, program, "convert_audio", map[string]any{"input": in, "output": out}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, res.Output)
	}

	if b, _ := os.ReadFile(out); !bytes.HasPrefix(b, []byte("fLaC")) {
		t.Errorf("the new file is no FLAC (%d bytes)", len(b))
	}
}

func TestGIMPShutIn(t *testing.T) {
	r, program := realProgram(t, "gimp")
	theirs := t.TempDir()
	in, out := filepath.Join(theirs, "photo.png"), filepath.Join(theirs, "small.png")
	picture(t, in, 400, 300)

	res, err := used(t, r, program, "resize", map[string]any{"input": in, "width": 200, "output": out}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, res.Output)
	}

	if w, h, format := sizeOf(t, out); w != 200 || h != 150 || format != "png" {
		t.Errorf("the copy is %dx%d %s", w, h, format)
	}
}

func TestLibreOfficeShutIn(t *testing.T) {
	r, program := realProgram(t, "libreoffice")

	if !sandbox.CanOwnTmp() {
		if os.Getenv("PN_TEST_RECIPE_PROGRAMS") != "" {
			t.Fatal("this machine gives a program no temporary folder of its own, and it was promised")
		}

		t.Skip("this machine gives a program no temporary folder of its own")
	}

	theirs := t.TempDir()
	in, out := filepath.Join(theirs, "писмо.txt"), filepath.Join(theirs, "писмо.pdf")
	os.WriteFile(in, []byte("Dear reader,\n\nthis is the letter.\n"), 0o600)

	res, err := used(t, r, program, "to_pdf", map[string]any{"input": in, "output": out}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, res.Output)
	}

	if b, _ := os.ReadFile(out); !bytes.HasPrefix(b, []byte("%PDF-")) || len(b) < 1000 {
		t.Errorf("the new file is no PDF (%d bytes)", len(b))
	}

	// Its socket was made in the folder it was given and nowhere else.
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "OSL_PIPE_*")); len(left) > 0 {
		for _, l := range left {
			if info, err := os.Stat(l); err == nil && info.ModTime().After(testStart) {
				t.Errorf("a socket was left in the temporary folder of everybody: %s", l)
			}
		}
	}
}

/*
 * The fence itself. The recipe tells ImageMagick the kind of a file, and
 * that is a help: here the help is taken away, and a drawing with
 * instructions in it, named as a photograph, is handed over as it would
 * be by a recipe that forgot. Started without the fence, ImageMagick 7.1
 * read the other picture and wrote WRITTEN.txt into the person's folder.
 * Shut in, it can do neither, whatever it makes of the file.
 */
func TestTheFenceHoldsWhenARecipeForgets(t *testing.T) {
	r, program := realProgram(t, "imagemagick")
	theirs := t.TempDir()
	in := filepath.Join(theirs, "photo.png")
	other := filepath.Join(theirs, "other.png")
	written := filepath.Join(theirs, "WRITTEN.txt")
	picture(t, other, 40, 30)

	drawing := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="400" height="100">` +
		`<image xlink:href="msl:in-input.png" width="400" height="100">` +
		`<read filename="` + other + `"/><write filename="` + written + `"/></image></svg>`
	if err := os.WriteFile(in, []byte(drawing), 0o600); err != nil {
		t.Fatal(err)
	}

	forgot := func(plan *recipes.Plan) {
		for i, a := range plan.Args {
			plan.Args[i] = strings.TrimPrefix(a, "png:")
		}
	}

	for _, verb := range []string{"measure", "convert"} {
		pairs := map[string]any{"input": in}
		if verb == "convert" {
			pairs["output"] = filepath.Join(theirs, "out.jpg")
		}

		used(t, r, program, verb, pairs, forgot)
	}

	if _, err := os.Stat(written); err == nil {
		t.Error("the program wrote into the person's folder")
	}

	left, _ := os.ReadDir(theirs)
	for _, e := range left {
		if e.Name() != "photo.png" && e.Name() != "other.png" && e.Name() != "out.jpg" {
			t.Errorf("the person's folder gained %q", e.Name())
		}
	}
}
