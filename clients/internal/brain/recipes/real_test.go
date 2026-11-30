//go:build !windows

package recipes

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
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
	"time"
)

/*
 * These tests carry the built-in recipes out with the real programs, the
 * way the assistant will: a scratch folder, every file brought in under the
 * name the plan chose, the program started by name with the plan's
 * arguments and nothing of the person's in its environment, the result
 * taken out to a name that must be new. A program that is not on this
 * computer is skipped and said so, unless PN_TEST_RECIPE_PROGRAMS is set,
 * which is for a place that promises to have them all; none of them opens
 * a window, makes a sound or reaches the network.
 */

// carry does what a plan says and returns what the program printed.
func carry(t *testing.T, plan Plan, scratch string) string {
	t.Helper()

	out, err := tried(t, plan, scratch)
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// tried is carry for a plan that may well fail: what the program printed,
// and why nothing came of it.
func tried(t *testing.T, plan Plan, scratch string) (string, error) {
	t.Helper()

	var program string

	for _, c := range plan.Commands {
		if p, err := exec.LookPath(c); err == nil {
			program = p

			break
		}
	}

	if program == "" {
		if os.Getenv("PN_TEST_RECIPE_PROGRAMS") != "" {
			t.Fatalf("none of %q is on this computer, and it was promised", plan.Commands)
		}

		t.Skipf("none of %q is on this computer", plan.Commands)
	}

	home := filepath.Join(filepath.Dir(scratch), "home")

	for _, dir := range append([]string{scratch, home}, plan.Folders...) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	for _, b := range plan.Brings {
		if err := os.Symlink(b.From, b.As); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(plan.Seconds)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, program, plan.Args...)
	cmd.Dir = scratch
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"), "XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"TMPDIR=" + os.TempDir(), "LANG=C.UTF-8",
	}, plan.Env...)

	var out, problems bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problems

	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%s %q: %w\n%s", program, plan.Args, err, problems.String())
	}

	for _, take := range plan.Takes {
		// Link refuses a name that is taken, which is the whole point.
		if err := os.Link(take.Made, take.To); err != nil {
			return out.String(), fmt.Errorf("the result was not there to take: %w\n%s", err, problems.String())
		}
	}

	return out.String(), nil
}

func recipe(t *testing.T, id string) Recipe {
	t.Helper()

	all, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range all {
		if r.ID == id {
			return r
		}
	}

	t.Fatalf("no built-in recipe %q", id)

	return Recipe{}
}

func real(t *testing.T) (scratch, theirs string) {
	t.Helper()

	if testing.Short() {
		t.Skip("starts a real program")
	}

	return filepath.Join(t.TempDir(), "scratch"), t.TempDir()
}

// picture writes a PNG of the given size.
func picture(t *testing.T, path string, w, h int) {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, w, h))

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 255 / w), G: uint8(y * 255 / h), B: 120, A: 255})
		}
	}

	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}

	defer f.Close()

	if err := png.Encode(f, img); err != nil {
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

// A name ImageMagick would read things into (a frame, a wildcard, a
// number to fill in) is the person's name for the file all the same.
const awkward = "holiday %d [1] *.png"

func TestImageMagickResizesForReal(t *testing.T) {
	scratch, theirs := real(t)
	in := filepath.Join(theirs, awkward)
	out := filepath.Join(theirs, "small %d.jpg")
	picture(t, in, 1600, 900)

	plan, err := recipe(t, "imagemagick").Plan("resize", values(t, map[string]any{"input": in, "width": 800, "output": out}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	carry(t, plan, scratch)

	if w, h, format := sizeOf(t, out); w != 800 || h != 450 || format != "jpeg" {
		t.Errorf("the copy is %d x %d %s, want 800 x 450 jpeg", w, h, format)
	}

	if w, _, _ := sizeOf(t, in); w != 1600 {
		t.Errorf("the source is now %d wide", w)
	}

	if left, _ := filepath.Glob(filepath.Join(theirs, "*")); len(left) != 2 {
		t.Errorf("the person's folder holds %q, want the source and the copy", left)
	}
}

func TestImageMagickMeasuresForReal(t *testing.T) {
	scratch, theirs := real(t)
	in := filepath.Join(theirs, awkward)
	picture(t, in, 320, 200)

	plan, err := recipe(t, "imagemagick").Plan("measure", values(t, map[string]any{"input": in}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.TrimSpace(carry(t, plan, scratch)); got != "320 x 200 pixels, PNG" {
		t.Errorf("measured %q", got)
	}
}

func TestImageMagickConvertsForReal(t *testing.T) {
	scratch, theirs := real(t)
	in := filepath.Join(theirs, "a.png")
	out := filepath.Join(theirs, "a.jpeg")
	picture(t, in, 64, 48)

	plan, err := recipe(t, "imagemagick").Plan("convert", values(t, map[string]any{"input": in, "output": out}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	carry(t, plan, scratch)

	if w, h, format := sizeOf(t, out); w != 64 || h != 48 || format != "jpeg" {
		t.Errorf("the copy is %d x %d %s", w, h, format)
	}
}

func TestFFmpegSavesTheSoundForReal(t *testing.T) {
	scratch, theirs := real(t)
	in := filepath.Join(theirs, "a tone.wav")
	out := filepath.Join(theirs, "a tone.flac")
	tone(t, in, 1)

	plan, err := recipe(t, "ffmpeg").Plan("convert_audio", values(t, map[string]any{"input": in, "output": out}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	carry(t, plan, scratch)

	data, err := os.ReadFile(out)
	if err != nil || !bytes.HasPrefix(data, []byte("fLaC")) || len(data) < 500 {
		t.Errorf("the result is not a FLAC file (%d bytes, %v)", len(data), err)
	}
}

func TestFFmpegCutsForReal(t *testing.T) {
	scratch, theirs := real(t)
	in := filepath.Join(theirs, "long.wav")
	out := filepath.Join(theirs, "short.wav")
	tone(t, in, 3)

	plan, err := recipe(t, "ffmpeg").Plan("cut", values(t, map[string]any{"input": in, "start": 1, "length": 1, "output": out}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	carry(t, plan, scratch)

	whole, _ := os.Stat(in)

	cut, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}

	// One second of three: a third of the sound, give or take the heading.
	if third := whole.Size() / 3; cut.Size() < third-500 || cut.Size() > third+500 {
		t.Errorf("the cut is %d bytes of %d, want about a third", cut.Size(), whole.Size())
	}
}

func TestLibreOfficeSavesAPDFForReal(t *testing.T) {
	scratch, theirs := real(t)
	in := filepath.Join(theirs, "a letter.txt")
	out := filepath.Join(theirs, "the letter.pdf")

	if err := os.WriteFile(in, []byte("Dear Ms Stone,\n\nThe meeting is on Friday.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	plan, err := recipe(t, "libreoffice").Plan("to_pdf", values(t, map[string]any{"input": in, "output": out}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	carry(t, plan, scratch)

	data, err := os.ReadFile(out)
	if err != nil || !bytes.HasPrefix(data, []byte("%PDF-")) || len(data) < 1000 {
		t.Errorf("the result is not a PDF (%d bytes, %v)", len(data), err)
	}
}

func TestGIMPResizesForReal(t *testing.T) {
	scratch, theirs := real(t)
	in := filepath.Join(theirs, awkward)
	out := filepath.Join(theirs, "small.png")
	picture(t, in, 800, 600)

	plan, err := recipe(t, "gimp").Plan("resize", values(t, map[string]any{"input": in, "width": 200, "output": out}), scratch)
	if err != nil {
		t.Fatal(err)
	}

	carry(t, plan, scratch)

	if w, h, format := sizeOf(t, out); w != 200 || h != 150 || format != "png" {
		t.Errorf("the copy is %d x %d %s, want 200 x 150 png", w, h, format)
	}
}

/*
 * A drawing that carries instructions, named as a photograph. ImageMagick
 * goes by what is in a file: left to itself it reads this as a drawing,
 * follows the instructions in it, and writes the file they name, outside
 * the scratch folder, even when asked only to measure. The recipe says
 * the kind the ending promised, and the file is refused as no PNG.
 */
func TestImageMagickDoesNotFollowWhatIsInsideAFile(t *testing.T) {
	scratch, theirs := real(t)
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

	for _, verb := range []string{"measure", "resize", "convert"} {
		given := map[string]any{"input": in}
		if verb != "measure" {
			given["output"] = filepath.Join(theirs, verb+".jpg")
		}

		if verb == "resize" {
			given["width"] = 100
		}

		plan, err := recipe(t, "imagemagick").Plan(verb, values(t, given), filepath.Join(scratch, verb))
		if err != nil {
			t.Fatal(err)
		}

		if out, err := tried(t, plan, filepath.Join(scratch, verb)); err == nil {
			t.Errorf("%s: a drawing named as a photograph was read (%q)", verb, out)
		}
	}

	if left, _ := filepath.Glob(filepath.Join(theirs, "*")); len(left) != 2 {
		t.Errorf("the person's folder holds %q, want only what was put there", left)
	}
}

/*
 * A list of where to fetch a film from, named as a film. FFmpeg goes by
 * what is in a file too, and such a list may name any file on the
 * computer; the recipe says which kinds of file it reads, and a list is
 * not one of them.
 */
func TestFFmpegDoesNotFollowAListNamedAsAFilm(t *testing.T) {
	scratch, theirs := real(t)
	wav := filepath.Join(theirs, "tone.wav")
	private := filepath.Join(theirs, "private.m4a")
	in := filepath.Join(theirs, "film.mp4")
	out := filepath.Join(theirs, "sound.wav")
	tone(t, wav, 1)

	r := recipe(t, "ffmpeg")

	// The file the list points at is a real one of a kind FFmpeg would
	// follow a list to (it refuses some endings by itself), made here.
	plan, err := r.Plan("convert_audio", values(t, map[string]any{"input": wav, "output": private}), filepath.Join(scratch, "first"))
	if err != nil {
		t.Fatal(err)
	}

	carry(t, plan, filepath.Join(scratch, "first"))

	list := `<?xml version="1.0"?><MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static" mediaPresentationDuration="PT1S" ` +
		`profiles="urn:mpeg:dash:profile:isoff-on-demand:2011"><Period><AdaptationSet mimeType="audio/mp4">` +
		`<Representation id="1" bandwidth="64000"><BaseURL>file://` + private + `</BaseURL></Representation>` +
		`</AdaptationSet></Period></MPD>`
	if err := os.WriteFile(in, []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}

	plan, err = r.Plan("convert_audio", values(t, map[string]any{"input": in, "output": out}), filepath.Join(scratch, "second"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := tried(t, plan, filepath.Join(scratch, "second")); err == nil {
		t.Error("a list named as a film was followed")
	} else if !strings.Contains(err.Error(), "whitelist") {
		t.Errorf("refused, and not for being a list: %v", err)
	}

	if _, err := os.Stat(out); err == nil {
		t.Error("something was made from a list named as a film")
	}
}

// Every ending the FFmpeg recipe takes is still read with the kinds of
// file it is held to.
func TestFFmpegStillReadsEveryKindItTakes(t *testing.T) {
	scratch, theirs := real(t)
	wav := filepath.Join(theirs, "a.wav")
	tone(t, wav, 1)

	r := recipe(t, "ffmpeg")

	for i, ext := range []string{"mp3", "flac", "ogg", "opus", "m4a"} {
		first, second := filepath.Join(scratch, fmt.Sprint("a", i)), filepath.Join(scratch, fmt.Sprint("b", i))
		made := filepath.Join(theirs, "made."+ext)
		back := filepath.Join(theirs, "back-"+ext+".wav")

		plan, err := r.Plan("convert_audio", values(t, map[string]any{"input": wav, "output": made}), first)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := tried(t, plan, first); err != nil {
			// An FFmpeg built without the encoder for a kind cannot make
			// one to read back; that is the build's business.
			t.Logf("no %s made here: %v", ext, err)

			continue
		}

		plan, err = r.Plan("convert_audio", values(t, map[string]any{"input": made, "output": back}), second)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := tried(t, plan, second); err != nil {
			t.Errorf("a real %s file is no longer read: %v", ext, err)
		}
	}
}
