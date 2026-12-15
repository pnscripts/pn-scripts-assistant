package desktop

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The repository root, from this package.
func repoRoot() string { return filepath.Join("..", "..", "..", "..") }

func pngSide(t *testing.T, what string, body []byte) int {
	t.Helper()

	img, err := png.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("%s is not a PNG: %v", what, err)
	}

	b := img.Bounds()
	if b.Dx() != b.Dy() {
		t.Fatalf("%s is %dx%d, not square", what, b.Dx(), b.Dy())
	}

	// Transparent outside the rounded tile: a square corner on a dock
	// looks like a mistake.
	if _, _, _, a := img.At(b.Min.X, b.Min.Y).RGBA(); a != 0 {
		t.Errorf("%s has an opaque corner", what)
	}

	return b.Dx()
}

/*
 * The icon „Орбита“ (owner 15.12.2026) in every place the program shows
 * one: the Linux menu at every hicolor size from 16 to 512, the window and
 * AppImage PNG, the Windows .ico (installer, shortcuts, the window), the
 * macOS .icns in the .app, and the favicon of its pages. Each file is the
 * size it says it is, drawn from assets/icon by scripts/make-icon.mjs.
 */
func TestTheIconIsThereAtEverySize(t *testing.T) {
	want := []int{512, 256, 128, 64, 48, 32, 24, 16}

	if len(Sizes) != len(want) {
		t.Fatalf("the menu gets the icon at %v, want %v", Sizes, want)
	}

	for i, s := range want {
		if Sizes[i] != s {
			t.Fatalf("the menu gets the icon at %v, want %v", Sizes, want)
		}

		body, err := icons.ReadFile("icons/" + EntryName + "-" + itoa(s) + ".png")
		if err != nil {
			t.Fatal(err)
		}

		if got := pngSide(t, itoa(s)+" px", body); got != s {
			t.Errorf("the %d px icon is %d px", s, got)
		}
	}

	root := repoRoot()

	if body, err := os.ReadFile(filepath.Join(root, "assets", "pn-scripts-assistant.png")); err != nil {
		t.Fatal(err)
	} else if got := pngSide(t, "assets/pn-scripts-assistant.png", body); got != 512 {
		t.Errorf("the window and AppImage icon is %d px, want 512", got)
	}

	// Windows: an ICONDIR with one PNG per size, 256 written as 0.
	ico, err := os.ReadFile(filepath.Join(root, "packaging", "windows", "pn-scripts-assistant.ico"))
	if err != nil {
		t.Fatal(err)
	}

	if binary.LittleEndian.Uint16(ico[2:]) != 1 {
		t.Fatal("the .ico is not an icon")
	}

	got := map[int]bool{}
	for i := 0; i < int(binary.LittleEndian.Uint16(ico[4:])); i++ {
		e := ico[6+16*i:]
		side := int(e[0])
		if side == 0 {
			side = 256
		}

		size, at := binary.LittleEndian.Uint32(e[8:]), binary.LittleEndian.Uint32(e[12:])
		if n := pngSide(t, "the .ico's "+itoa(side), ico[at:at+size]); n != side {
			t.Errorf("the .ico says %d px and holds %d", side, n)
		}

		got[side] = true
	}

	for _, s := range []int{16, 24, 32, 48, 64, 128, 256} {
		if !got[s] {
			t.Errorf("the .ico has no %d px picture", s)
		}
	}

	// macOS: 'icns', its length, then typed PNG entries.
	icns, err := os.ReadFile(filepath.Join(root, "packaging", "macos", "pn-scripts-assistant.icns"))
	if err != nil {
		t.Fatal(err)
	}

	if string(icns[:4]) != "icns" || int(binary.BigEndian.Uint32(icns[4:])) != len(icns) {
		t.Fatal("the .icns is not an Apple icon")
	}

	sides := map[string]int{"icp4": 16, "icp5": 32, "icp6": 64, "ic07": 128, "ic08": 256, "ic09": 512, "ic10": 1024}
	seen := 0

	for at := 8; at < len(icns); {
		kind, n := string(icns[at:at+4]), int(binary.BigEndian.Uint32(icns[at+4:]))
		if want, ok := sides[kind]; ok {
			if got := pngSide(t, "the .icns's "+kind, icns[at+8:at+n]); got != want {
				t.Errorf("%s is %d px, want %d", kind, got, want)
			}

			seen++
		}

		at += n
	}

	if seen != len(sides) {
		t.Errorf("the .icns holds %d of the %d sizes", seen, len(sides))
	}

	// The favicon is the small master, and the .app bundle carries the .icns.
	if !strings.HasPrefix(string(Favicon()), "<svg") {
		t.Error("there is no favicon")
	}

	build, _ := os.ReadFile(filepath.Join(root, "scripts", "build-packages.sh"))
	if !strings.Contains(string(build), "packaging/macos/pn-scripts-assistant.icns") {
		t.Error("the .app does not carry the .icns")
	}
}
