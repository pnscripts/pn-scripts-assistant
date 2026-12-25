//go:build !windows

package subtitles

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// G6 of the review of 2.0.2: a link put under the subtitle's name while the
// recogniser listens is replaced, and what it leads to is left alone.
func TestALinkPutThereWhileItListensIsNotWrittenThrough(t *testing.T) {
	bin, films := t.TempDir(), t.TempDir()
	secret := filepath.Join(t.TempDir(), "config")
	film := filepath.Join(films, "Film.mkv")

	script := func(name, body string) string {
		at := filepath.Join(bin, name)
		if err := os.WriteFile(at, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}

		return at
	}

	os.WriteFile(secret, []byte("mine"), 0o600)
	os.WriteFile(film, []byte("film"), 0o644)
	script("ffmpeg", "exit 0\n")

	// It plants the link itself, which is the moment that matters.
	listen := `while [ $# -gt 0 ]; do [ "$1" = -of ] && of=$2; shift; done
/bin/ln -s '` + secret + `' '` + Path(film) + `'
echo words > "$of.srt"
`
	whisper := script("whisper", listen)
	t.Setenv("PATH", bin)

	at, err := Make(context.Background(), film, whisper, "ggml-small.bin", "bg", nil)
	if err != nil {
		t.Fatal(err)
	}

	if raw, _ := os.ReadFile(secret); string(raw) != "mine" {
		t.Errorf("the file the link leads to now holds %q", raw)
	}

	if info, err := os.Lstat(at); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the subtitle is not a file of its own: %v", err)
	}

	if raw, _ := os.ReadFile(at); strings.TrimSpace(string(raw)) != "words" {
		t.Errorf("the subtitle holds %q", raw)
	}

	// A run that fails leaves nothing beside the film, and what was there
	// before it stays.
	failing := script("failing", `while [ $# -gt 0 ]; do [ "$1" = -of ] && of=$2; shift; done
echo half > "$of.srt"
exit 1
`)

	if _, err := Make(context.Background(), film, failing, "ggml-small.bin", "bg", nil); err == nil {
		t.Error("a failed run was said to have worked")
	}

	if raw, _ := os.ReadFile(at); strings.TrimSpace(string(raw)) != "words" {
		t.Errorf("a failed run left the earlier subtitle as %q", raw)
	}

	left, _ := os.ReadDir(films)
	if len(left) != 2 {
		t.Errorf("beside the film are now %v", left)
	}
}
