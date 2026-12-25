package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/brain/engines"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/undo"
	"pn-scripts-assistant/internal/brain/workspace"
	"strings"
	"testing"
)

/*
 * The last line holds in every tool that writes where it is told to
 * (advisory sweep, 2.0.2).
 *
 * A protected place is asked about before a tool runs, and each tool that
 * writes a file refuses one that was not asked about, for a call that
 * reached it some other way (GuardSensitive). Two tools wrote without that
 * second lock: edit_document and the photograph of a page that
 * drive_browser saves. Found by giving every tool a link to a key.
 */
func TestADocumentInAProtectedPlaceIsNotEditedUnasked(t *testing.T) {
	home := t.TempDir()

	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}

	const body = `<w:document><w:body><w:p><w:r><w:t>the old words</w:t></w:r></w:p></w:body></w:document>`

	kept := filepath.Join(home, ".ssh", "letter.docx")

	if err := os.Rename(aDocx(t, body), kept); err != nil {
		t.Fatal(err)
	}

	before, _ := os.ReadFile(kept)

	paths := map[string]string{"by its own path": kept}

	link := filepath.Join(home, "letter.docx")
	if err := os.Symlink(kept, link); err == nil {
		paths["through a link"] = link
	}

	for how, path := range paths {
		raw, _ := json.Marshal(map[string]string{"path": path, "find": "the old words", "replace": "words the model chose"})

		out, err := EditDocument{}.Execute(context.Background(), raw)

		if err == nil || !strings.Contains(err.Error(), "protected") {
			t.Errorf("%s: a document in a protected folder was edited with no question anywhere: %q %v", how, out, err)
		}

		if after, _ := os.ReadFile(kept); string(after) != string(before) {
			t.Fatalf("%s: the document was changed", how)
		}
	}

	// And one that is nobody's secret is edited as before.
	plain := aDocx(t, body)

	raw, _ := json.Marshal(map[string]string{"path": plain, "find": "the old words", "replace": "the new words"})

	if _, err := (EditDocument{}).Execute(context.Background(), raw); err != nil {
		t.Fatalf("an ordinary document was refused: %v", err)
	}

	if !strings.Contains(partOf(t, plain, "word/document.xml"), "the new words") {
		t.Error("an ordinary document was not edited")
	}
}

func TestAPagesPhotographIsNotSavedIntoAProtectedPlaceUnasked(t *testing.T) {
	// No browser can be found, so none is started: the refusal has to come
	// before one is looked for.
	t.Setenv("PATH", t.TempDir())

	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)

	for _, path := range []string{
		filepath.Join(home, ".ssh", "authorized_keys"),
		filepath.Join(home, "project", ".env"),
	} {
		raw, _ := json.Marshal(map[string]string{"action": "screenshot", "tab": "1", "path": path})

		_, err := DriveBrowser{}.Execute(context.Background(), raw)

		if err == nil || !strings.Contains(err.Error(), "protected") {
			t.Errorf("a photograph would be saved over %s with no question anywhere: %v", path, err)
		}
	}

	// An ordinary place is not refused for being a path: it gets as far as
	// looking for the browser.
	raw, _ := json.Marshal(map[string]string{"action": "screenshot", "tab": "1", "path": filepath.Join(home, "shot.png")})

	if _, err := (DriveBrowser{}).Execute(context.Background(), raw); err == nil || strings.Contains(err.Error(), "protected") {
		t.Errorf("an ordinary place was refused as protected: %v", err)
	}
}

/*
 * Four more writers had no second lock (review of 2.0.2, pass 1): a build
 * goes into a folder the call names, an export into a file it names,
 * subtitles into a file beside the film, and put_it_back writes over or
 * removes a file it is given only sometimes.
 */
func TestABuildDoesNotGoIntoAProtectedPlaceUnasked(t *testing.T) {
	// No engine can be found: the refusal has to come before one is
	// looked for, and nothing is ever built here.
	t.Setenv("PATH", t.TempDir())

	home := t.TempDir()
	project := filepath.Join(home, "game")

	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	os.MkdirAll(project, 0o755)
	os.WriteFile(filepath.Join(project, "project.godot"), []byte("[application]\nconfig/name=\"Game\"\n"), 0o644)

	games := Games{Engines: engines.NewRegistry(engines.Godot{})}

	places := map[string]string{"the SSH folder": filepath.Join(home, ".ssh", "out")}

	if err := os.Symlink(filepath.Join(home, ".ssh"), filepath.Join(project, "build")); err == nil {
		places["a link in the project to the SSH folder"] = "build"
	}

	for what, into := range places {
		raw, _ := json.Marshal(map[string]string{"project": project, "what": "build", "into": into})

		if _, _, err := (GameBuild{games}).ExecuteShowing(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "protected") {
			t.Errorf("game_build into %s was not refused as protected: %v", what, err)
		}

		file := into
		if !filepath.IsAbs(file) {
			file = filepath.Join(project, into)
		}

		raw, _ = json.Marshal(map[string]string{"project": project, "what": "export", "into": filepath.Join(file, "game.x86_64")})

		if _, _, err := (GodotBuild{}).ExecuteShowing(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "protected") {
			t.Errorf("godot_build into %s was not refused as protected: %v", what, err)
		}
	}

	// An ordinary folder gets as far as the engine.
	raw, _ := json.Marshal(map[string]string{"project": project, "what": "build", "into": filepath.Join(home, "out")})

	if _, _, err := (GameBuild{games}).ExecuteShowing(context.Background(), raw); err != nil && strings.Contains(err.Error(), "protected") {
		t.Errorf("an ordinary output folder was refused as protected: %v", err)
	}

	raw, _ = json.Marshal(map[string]string{"project": project, "what": "export", "into": filepath.Join(home, "out", "game.x86_64")})

	if _, _, err := (GodotBuild{}).ExecuteShowing(context.Background(), raw); err == nil || strings.Contains(err.Error(), "protected") {
		t.Errorf("an ordinary export was refused as protected, or ran with no engine: %v", err)
	}
}

func TestSubtitlesAreNotWrittenThroughALinkBesideTheFilm(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	home := t.TempDir()

	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	os.MkdirAll(filepath.Join(home, "films"), 0o755)

	film := filepath.Join(home, "films", "holiday.mkv")
	os.WriteFile(film, []byte("not a film"), 0o644)

	// The name the subtitles would take is already there, as a link to a
	// key file not made yet.
	if err := os.Symlink(filepath.Join(home, ".ssh", "authorized_keys"), filepath.Join(home, "films", "holiday.srt")); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	tool := MakeSubtitles{Recogniser: func() (string, string, string) { return "whisper-cli", "ggml-small.bin", "bg" }}

	raw, _ := json.Marshal(map[string]string{"film": film})

	if _, err := tool.Execute(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Errorf("subtitles would be written through a link to a key file: %v", err)
	}

	// And a film in a protected folder is not listened to unasked.
	secret := filepath.Join(home, ".ssh", "talk.mkv")
	os.WriteFile(secret, []byte("not a film"), 0o600)

	raw, _ = json.Marshal(map[string]string{"film": secret})

	if _, err := tool.Execute(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Errorf("a film in a protected folder was listened to unasked: %v", err)
	}

	// An ordinary film gets as far as looking for ffmpeg.
	plain := filepath.Join(home, "films", "plain.mkv")
	os.WriteFile(plain, []byte("not a film"), 0o644)

	raw, _ = json.Marshal(map[string]string{"film": plain})

	if _, err := tool.Execute(context.Background(), raw); err == nil || strings.Contains(err.Error(), "protected") {
		t.Errorf("an ordinary film was refused as protected, or made with no ffmpeg: %v", err)
	}
}

func TestAProtectedFileIsNotPutBackUnasked(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()

	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)

	key := filepath.Join(home, ".ssh", "authorized_keys")
	plain := filepath.Join(home, "notes.txt")

	// Each was changed once by the brain, with a yes at the time; the
	// copy of before is kept, and the file reads differently now.
	for _, path := range []string{plain, key} {
		os.WriteFile(path, []byte("before"), 0o600)
		undo.Keep(root, path, "edited")
		os.WriteFile(path, []byte("now"), 0o600)
	}

	tool := PutBack{Root: root}

	// By its name, from somewhere that asked nobody.
	raw, _ := json.Marshal(map[string]string{"path": key})

	if _, err := tool.Execute(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Errorf("a key file was put back with no question anywhere: %v", err)
	}

	// With no name at all, where the newest change is the key file: the
	// question before the tool saw no path to ask about.
	if _, err := tool.Execute(context.Background(), json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Errorf("the newest change, to a key file, was put back with no question anywhere: %v", err)
	}

	if now, _ := os.ReadFile(key); string(now) != "now" {
		t.Fatalf("the key file was changed: %q", now)
	}

	// Listing changes nothing and is not refused.
	if _, err := tool.Execute(context.Background(), json.RawMessage(`{"list":true}`)); err != nil {
		t.Errorf("listing was refused: %v", err)
	}

	// An ordinary file is put back as before, and so is a protected one
	// by somebody who allows everything.
	raw, _ = json.Marshal(map[string]string{"path": plain})

	if _, err := tool.Execute(context.Background(), raw); err != nil {
		t.Fatalf("an ordinary file was not put back: %v", err)
	}

	if now, _ := os.ReadFile(plain); string(now) != "before" {
		t.Errorf("the ordinary file reads %q", now)
	}

	raw, _ = json.Marshal(map[string]string{"path": key})

	if _, err := tool.Execute(WithEverythingAllowed(context.Background()), raw); err != nil {
		t.Fatalf("with everything allowed the key file was not put back: %v", err)
	}

	if now, _ := os.ReadFile(key); string(now) != "before" {
		t.Errorf("the key file reads %q", now)
	}
}

/*
 * What a build writes that the call did not name is covered by the yes
 * the call's own folder got, and by nothing else (review of 2.0.2, pass
 * 2). The folder a build goes into is worked out from the project, so an
 * approval, which remembers the words of the call, never named it: a
 * project under one of its owner's own rules could not be built again,
 * whatever he answered. And an export "into" a folder was asked about by
 * the folder's name alone, which a link to a protected folder passes.
 */
/*
 * G6 of the review of 2.0.2: the picture a trial run takes goes into the
 * project's evidence folder, and a link under that name took it elsewhere.
 */
func TestATrialRunsPictureDoesNotGoThroughALinkIntoAProtectedPlace(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	home := t.TempDir()
	project := filepath.Join(home, "game")
	evidence := filepath.Join(project, workspace.Evidence)

	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	os.MkdirAll(filepath.Dir(evidence), 0o755)
	os.WriteFile(filepath.Join(project, "project.godot"), []byte("[application]\nconfig/name=\"Game\"\n"), 0o644)

	games := Games{Engines: engines.NewRegistry(engines.Godot{})}
	raw, _ := json.Marshal(map[string]string{"project": project, "what": "smoke"})

	if _, _, err := (GameBuild{games}).ExecuteShowing(context.Background(), raw); err != nil && strings.Contains(err.Error(), "protected") {
		t.Errorf("an ordinary trial run was refused as protected: %v", err)
	}

	os.RemoveAll(evidence)

	if err := os.Symlink(filepath.Join(home, ".ssh"), evidence); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	if _, _, err := (GameBuild{games}).ExecuteShowing(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Errorf("a trial run with its evidence folder linked to the SSH folder was not refused: %v", err)
	}
}

/*
 * F3: a build into a link of the project that leads to a protected folder is
 * asked about, and the yes is enough for it to go ahead.
 */
func TestABuildThroughALinkIsAskedAboutAndThenGoes(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	home := t.TempDir()
	project := filepath.Join(home, "game")

	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	os.MkdirAll(project, 0o755)
	os.WriteFile(filepath.Join(project, "project.godot"), []byte("[application]\nconfig/name=\"Game\"\n"), 0o644)

	if err := os.Symlink(filepath.Join(home, ".ssh"), filepath.Join(project, "out")); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	t.Cleanup(func() { protect.Use(protect.Choices{}) })

	games := Games{Engines: engines.NewRegistry(engines.Godot{})}
	raw, _ := json.Marshal(map[string]string{"project": project, "what": "build", "into": "out"})

	held, _, ask := protect.InArguments(raw)
	if !ask {
		t.Fatal("the build was not asked about")
	}

	build := func(ctx context.Context) bool {
		_, _, err := (GameBuild{games}).ExecuteShowing(ctx, raw)

		return err == nil || !strings.Contains(err.Error(), "protected")
	}

	// The yes is for this once (review pass 12, B).
	yes := WithAllowedOnce(context.Background(), []string{held})

	if !build(yes) {
		t.Error("the build its owner allowed is still refused")
	}

	// One kept for the name of the link, as 2.0.3 kept it, opens nothing.
	protect.Use(protect.Choices{Allowed: []string{held}})

	if build(context.Background()) {
		t.Error("a yes kept for the name of a link let a build into the SSH folder")
	}

	// And the link pointed elsewhere after the yes is not covered by it.
	os.MkdirAll(filepath.Join(home, ".gnupg"), 0o700)
	os.Remove(filepath.Join(project, "out"))
	os.Symlink(filepath.Join(home, ".gnupg"), filepath.Join(project, "out"))

	if build(yes) {
		t.Error("the yes was good for another place than the one it was given for")
	}
}

func TestABuildIntoAnApprovedProjectIsNotRefusedForEver(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	home := t.TempDir()
	project := filepath.Join(home, "clients", "game")

	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	os.MkdirAll(project, 0o755)
	os.WriteFile(filepath.Join(project, "project.godot"), []byte("[application]\nconfig/name=\"Game\"\n"), 0o644)

	games := Games{Engines: engines.NewRegistry(engines.Godot{})}
	build := func(into string) error {
		t.Helper()

		args := map[string]string{"project": project, "what": "build"}
		if into != "" {
			args["into"] = into
		}

		raw, _ := json.Marshal(args)

		_, _, err := (GameBuild{games}).ExecuteShowing(context.Background(), raw)

		return err
	}

	protected := func(err error) bool { return err != nil && strings.Contains(err.Error(), "protected") }

	t.Cleanup(func() { protect.Use(protect.Choices{}) })

	// Its owner's own rule covers everything under "clients". Nobody was
	// asked: the build is refused.
	protect.Use(protect.Choices{Extra: []string{"clients"}})

	if err := build(""); !protected(err) {
		t.Fatalf("a build in a folder under its owner's own rule was not refused unasked: %v", err)
	}

	// He was asked about the project and said yes: the folder the build
	// works out for itself, inside that project, is covered by that yes.
	protect.Use(protect.Choices{Extra: []string{"clients"}, Allowed: []string{project}})

	if err := build(""); protected(err) {
		t.Errorf("a build in a project its owner allowed is still refused: %v", err)
	}

	if err := build("out"); protected(err) {
		t.Errorf("a build into a folder of a project its owner allowed is still refused: %v", err)
	}

	// Another rule of its owner's own holds a folder in the project: the yes
	// about the project was not about that (review of 2.0.2, H4).
	protect.Use(protect.Choices{Extra: []string{"clients", "secret"}, Allowed: []string{project}})

	if err := build("secret/out"); !protected(err) {
		t.Errorf("a build into a folder under another rule of its owner's was not refused: %v", err)
	}

	protect.Use(protect.Choices{Extra: []string{"clients"}, Allowed: []string{project}})

	// The yes covers the project and nothing it only points at: a link in
	// it to the SSH folder, and a place under another rule.
	if err := os.Symlink(filepath.Join(home, ".ssh"), filepath.Join(project, "k")); err == nil {
		if err := build("k"); !protected(err) {
			t.Errorf("a build through a link out of an allowed project was not refused: %v", err)
		}
	}

	if err := build(filepath.Join(home, ".ssh", "out")); !protected(err) {
		t.Errorf("a build into the SSH folder was not refused because another folder was allowed: %v", err)
	}
}

func TestAnExportIntoAFolderAsksAboutWhatGoesIntoIt(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	home := t.TempDir()
	project := filepath.Join(home, "game")

	os.MkdirAll(project, 0o755)
	os.WriteFile(filepath.Join(project, "project.godot"), []byte("[application]\nconfig/name=\"Game\"\n"), 0o644)

	// A link to an SSH folder that is not made yet: the name says nothing
	// and nothing is there to be a folder, and the export would make it.
	link := filepath.Join(project, "k")
	if err := os.Symlink(filepath.Join(home, ".ssh"), link); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	for what, into := range map[string]string{
		"a link to a folder not made yet": link,
		"the same with a slash":           link + string(filepath.Separator),
	} {
		raw, _ := json.Marshal(map[string]string{"project": project, "what": "export", "into": into})

		if _, _, err := (GodotBuild{}).ExecuteShowing(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "protected") {
			t.Errorf("an export into %s was not refused as protected: %v", what, err)
		}
	}

	// A protected folder not made yet, named without its slash: its dot
	// reads as a file's ending, and the export would make the folder.
	raw, _ := json.Marshal(map[string]string{"project": project, "what": "export", "into": filepath.Join(home, ".aws")})

	if _, _, err := (GodotBuild{}).ExecuteShowing(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Errorf("an export into a protected folder not made yet was not refused as protected: %v", err)
	}

	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)

	raw, _ = json.Marshal(map[string]string{"project": project, "what": "export", "into": link})

	if _, _, err := (GodotBuild{}).ExecuteShowing(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Errorf("an export into a link to the SSH folder was not refused as protected: %v", err)
	}
}

/*
 * Finding 2 of review pass 11: the engines write pictures under names of
 * their own (Godot frame00000000.png and frame.wav, a web game threejs.png),
 * and a link waiting under one of those is looked at before the run.
 */
func TestATrialRunLooksAtTheNamesItsEngineWrites(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	home := t.TempDir()
	key := filepath.Join(home, ".ssh", "config")
	os.MkdirAll(filepath.Dir(key), 0o700)

	godotGame, webGame := filepath.Join(home, "godot"), filepath.Join(home, "web")

	for _, project := range []string{godotGame, webGame} {
		os.MkdirAll(filepath.Join(project, workspace.Evidence), 0o755)
	}

	os.WriteFile(filepath.Join(godotGame, "project.godot"), []byte("[application]\nconfig/name=\"Game\"\n"), 0o644)
	os.WriteFile(filepath.Join(webGame, "package.json"), []byte(`{"name":"game","dependencies":{"three":"1"}}`), 0o644)
	os.WriteFile(filepath.Join(webGame, "index.html"), []byte("<script type=\"module\">import * as T from 'three'</script>"), 0o644)

	snap := func(context.Context, string, int, string) (engines.PageShot, error) { return engines.PageShot{}, nil }
	games := Games{Engines: engines.NewRegistry(engines.Godot{}, engines.ThreeJS(nil, "", snap))}

	for _, one := range []struct {
		project, name string
		refused       bool
	}{
		{godotGame, "frame00000000.png", true}, {godotGame, "frame00000041.png", true}, {godotGame, "frame.wav", true}, {godotGame, "notes.txt", false},
		{webGame, "threejs.png", true}, {webGame, "frame00000000.png", false},
	} {
		link := filepath.Join(one.project, workspace.Evidence, one.name)
		if err := os.Symlink(key, link); err != nil {
			t.Skipf("links cannot be made here: %v", err)
		}

		raw, _ := json.Marshal(map[string]string{"project": one.project, "what": "smoke"})
		_, _, err := (GameBuild{games}).ExecuteShowing(context.Background(), raw)

		if got := err != nil && strings.Contains(err.Error(), "protected"); got != one.refused {
			t.Errorf("a link under %s: refused as protected %v, want %v (%v)", one.name, got, one.refused, err)
		}

		os.Remove(link)
	}
}
