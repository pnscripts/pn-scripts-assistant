package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
)

/*
 * Setup runs once, and after that only when it is asked for.
 *
 * "After the setup is finished it must be run only for reinstall or upgrade
 * which must be forced from the program." A program that opens its installer
 * on every launch has not finished installing.
 *
 * Recorded as a setting rather than as the existence of a settings file,
 * because that file gets written by the naming card, by the privacy dropdown,
 * by anything at all — and "has a config" is not the same claim as "somebody
 * has seen the choices".
 */
func TestSetupIsRememberedAsDone(t *testing.T) {
	root := t.TempDir()

	fresh := Default()

	if fresh.SetupDone {
		t.Error("a brand new brain claims setup is already finished")
	}

	fresh.SetupDone = true
	fresh.Owner = "Alex"

	if err := fresh.Save(root); err != nil {
		t.Fatal(err)
	}

	again, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if !again.SetupDone {
		t.Error("setup would open again on the next launch")
	}

	if again.New {
		t.Error("a brain with settings is reported as new")
	}
}

// And the other way: a settings file that has never been through setup still
// says so, which is what makes an upgrade of an older brain offer it once.
func TestASettingsFileAloneIsNotSetup(t *testing.T) {
	root := t.TempDir()

	older := Default()
	older.Owner = "Alex"
	older.SetupDone = false

	if err := older.Save(root); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if loaded.SetupDone {
		t.Error("a settings file was taken as proof somebody saw setup")
	}
}

/*
 * What somebody switched off survives a restart.
 *
 * It was declared and never written to the file — so switching Docker off
 * lasted until the program closed, which is the kind of setting that makes
 * people stop trusting settings. Empty by default, and empty is the point:
 * what exists is available, and this is how one thing is taken away.
 */
func TestWhatIsSwitchedOffIsRemembered(t *testing.T) {
	root := t.TempDir()

	cfg := Default()

	if len(cfg.TurnedOff) != 0 {
		t.Errorf("a fresh brain has %v switched off", cfg.TurnedOff)
	}

	cfg.TurnedOff = []string{"docker", "service:openai"}

	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	back, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if len(back.TurnedOff) != 2 || back.TurnedOff[0] != "docker" || back.TurnedOff[1] != "service:openai" {
		t.Errorf("it came back as %v", back.TurnedOff)
	}

	// And switching everything back on empties it rather than keeping a
	// ghost of the old list.
	back.TurnedOff = nil

	if err := back.Save(root); err != nil {
		t.Fatal(err)
	}

	again, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if len(again.TurnedOff) != 0 {
		t.Errorf("switching everything back on left %v", again.TurnedOff)
	}
}

/*
 * What a brain starts as, which its owner chose.
 *
 * Two settings that used to be one, and the whole reason they are two: he
 * asked for permissions to be allowed by default, and with one switch that
 * would also have opened privacy — the assistant would have begun sending
 * conversations to other people's computers because it had been allowed to
 * write a file.
 */
func TestWhatAFreshBrainStartsAs(t *testing.T) {
	cfg := Default()

	// Asking about what has not been allowed (ADR 0009, 07.12.2026); it
	// was "everything" from ADR 0007 until then.
	if cfg.Freedom != "granted" {
		t.Errorf("permissions start at %q, want granted", cfg.Freedom)
	}

	// Private since 1.6.0 (ADR 0011); it was open from ADR 0007 until
	// then. Nothing confined, as before. They are still two settings; see
	// the next test.
	if cfg.Privacy != "private" {
		t.Errorf("privacy starts at %q, want private", cfg.Privacy)
	}

	if cfg.Confine {
		t.Error("a fresh brain starts confined")
	}

	if cfg.ProfileToHosted {
		t.Error("the profile may go to a hosted model on a new brain, which nobody chose")
	}

	if cfg.Asking() != "granted" {
		t.Errorf("what it asks is %q, and privacy must not decide it", cfg.Asking())
	}

	// The machine voice: the clearest neural voice on the machine, spoken
	// flat. Not a file path — which voice it is built from is decided by what
	// is installed at the time.
	if cfg.Voice != "robot" {
		t.Errorf("the voice starts as %q, want robot", cfg.Voice)
	}

	if !cfg.AlwaysSpeak {
		t.Error("it starts silent, and a voice nobody hears is not a voice")
	}
}

/*
 * The two settings do not move each other.
 *
 * Privacy that is open does not decide how much may be done here, and
 * permission to act here does not decide what leaves.
 */
func TestPrivacyAndPermissionAreSeparate(t *testing.T) {
	for _, c := range []struct{ freedom, privacy string }{
		{"ask", "open"},
		{"everything", "private"},
		{"granted", "private"},
		{"ask", "private"},
	} {
		cfg := Default()
		cfg.Freedom, cfg.Privacy = c.freedom, c.privacy

		if got := cfg.Asking(); got != c.freedom {
			t.Errorf("freedom %q with privacy %q asks as %q", c.freedom, c.privacy, got)
		}
	}
}

/*
 * A chosen permission level survives a restart, whatever privacy says.
 *
 * Loading used to raise it to match privacy — at least "granted" in research,
 * "everything" in open — so somebody who chose "ask every time" with privacy
 * open was acting freely again the next time the program started. The test
 * above set the fields directly and never went through the file, which is
 * where it happened.
 */
func TestAChosenPermissionSurvivesARestartInEveryPrivacyMode(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")
	t.Setenv("BRAIN_PRIVACY", "")

	for _, privacy := range []string{"private", "research", "open"} {
		for _, freedom := range []string{"ask", "granted", "everything"} {
			root := t.TempDir()

			cfg := Default()
			cfg.Freedom, cfg.Privacy = freedom, privacy

			if err := cfg.Save(root); err != nil {
				t.Fatal(err)
			}

			// Twice: a restart loads the file, and anything that saves
			// settings afterwards writes back what was loaded.
			for restart := 1; restart <= 2; restart++ {
				got, err := Load(root)
				if err != nil {
					t.Fatal(err)
				}

				if got.Freedom != freedom || got.Asking() != freedom {
					t.Errorf("privacy %s: chose %q, restart %d asks as %q",
						privacy, freedom, restart, got.Asking())
				}

				if got.Privacy != privacy {
					t.Errorf("permission %s: privacy %q came back as %q",
						freedom, privacy, got.Privacy)
				}

				if err := got.Save(root); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

/*
 * Files written by this version read as they were written, whatever they say:
 * the upgrade to everything allowed happens once, not on every start.
 */
func TestOlderSettingsFilesStillRead(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")
	t.Setenv("BRAIN_PRIVACY", "")

	for file, want := range map[string]struct{ freedom, privacy string }{
		// No freedom written: the old default, moved to asking (ADR 0009).
		OpenedKey + "=1\nBRAIN_PRIVACY=open\n":                          {"granted", "open"},
		OpenedKey + "=1\nBRAIN_PRIVACY=research\n":                      {"granted", "research"},
		OpenedKey + "=1\nBRAIN_PRIVACY=private\nBRAIN_FREEDOM=ask\n":    {"ask", "private"},
		OpenedKey + "=1\nBRAIN_PRIVACY=research\nBRAIN_FREEDOM=granted": {"granted", "research"},
	} {
		root := t.TempDir()

		if err := os.WriteFile(filepath.Join(root, FileName), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}

		if got.Freedom != want.freedom || got.Privacy != want.privacy {
			t.Errorf("%q read as freedom %q, privacy %q; want %q, %q",
				file, got.Freedom, got.Privacy, want.freedom, want.privacy)
		}
	}
}

/*
 * A settings file written before ADR 0007 is opened up once, on upgrade:
 * nothing confined, and asking about the new (ADR 0009). What may leave the
 * computer is no longer part of that (ADR 0011): the file said private when
 * private was the default, and an upgrade widens nothing. Every other line,
 * secrets included, stays exactly as it was, and the next load leaves a
 * choice made afterwards alone.
 */
func TestAnOlderFileIsOpenedUpOnceOnUpgrade(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")
	t.Setenv("BRAIN_PRIVACY", "")
	t.Setenv("BRAIN_CONFINE", "")
	t.Setenv("BRAIN_PROFILE_TO_HOSTED", "")

	root := t.TempDir()
	path := filepath.Join(root, FileName)

	old := "# kept\nBRAIN_NAME=Ada\nBRAIN_PRIVACY=private\nBRAIN_FREEDOM=ask\n" +
		"BRAIN_PROFILE_TO_HOSTED=0\nMAIL_PASSWORD=s3cret\n"

	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	// Opened up (ADR 0007), and then asking about the new (ADR 0009): its
	// "ask" was the strict default of then, not a choice. Privacy and the
	// profile stay as the file has them (ADR 0011).
	if got.Privacy != "private" || got.Freedom != "granted" || got.Confine || got.ProfileToHosted || !got.Opened {
		t.Fatalf("not as it should be: privacy %q, freedom %q, confine %v, profile %v, opened %v",
			got.Privacy, got.Freedom, got.Confine, got.ProfileToHosted, got.Opened)
	}

	raw, _ := os.ReadFile(path)

	for _, kept := range []string{"# kept", "BRAIN_NAME=Ada", "MAIL_PASSWORD=s3cret", OpenedKey + "=1"} {
		if !strings.Contains(string(raw), kept) {
			t.Errorf("%q is missing after the upgrade:\n%s", kept, raw)
		}
	}

	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("the upgrade changed the file's permissions to %v", info.Mode().Perm())
	}

	// Its owner chooses for himself; that survives the next start.
	got.Privacy, got.Freedom, got.Confine = "research", "ask", true

	if err := got.Save(root); err != nil {
		t.Fatal(err)
	}

	again, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if again.Privacy != "research" || again.Freedom != "ask" || !again.Confine {
		t.Errorf("a choice made after the upgrade was moved again: %q %q %v",
			again.Privacy, again.Freedom, again.Confine)
	}
}

// A value from the environment is never written into the file by the upgrade.
func TestTheUpgradeDoesNotWriteTheEnvironmentDown(t *testing.T) {
	t.Setenv("BRAIN_PRIVACY", "research")
	t.Setenv("BRAIN_FREEDOM", "")

	root := t.TempDir()
	path := filepath.Join(root, FileName)

	if err := os.WriteFile(path, []byte("BRAIN_PRIVACY=private\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if got.Privacy != "research" {
		t.Errorf("the environment did not win: %q", got.Privacy)
	}

	raw, _ := os.ReadFile(path)
	// The file keeps its own word (ADR 0011: an upgrade no longer opens
	// privacy), and nothing from the environment.
	if strings.Contains(string(raw), "research") || !strings.Contains(string(raw), "BRAIN_PRIVACY=private") {
		t.Errorf("the file should still say private and nothing from the environment:\n%s", raw)
	}
}

/*
 * Quiet hours survive a restart, written the one way they are saved, and a
 * window that cannot be meant is not taken as one: a typo must not start
 * holding work at a time nobody chose.
 */
func TestQuietHoursAreRememberedAndOnlyWhenTheyMeanSomething(t *testing.T) {
	root := t.TempDir()

	cfg := Default()
	if cfg.QuietHours != "" {
		t.Fatalf("a fresh brain has quiet hours %q", cfg.QuietHours)
	}

	cfg.QuietHours = "22:00-07:00"
	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	back, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if back.QuietHours != "22:00-07:00" {
		t.Fatalf("came back as %q", back.QuietHours)
	}

	written, _ := os.ReadFile(filepath.Join(root, FileName))
	if !strings.Contains(string(written), "BRAIN_QUIET_HOURS=22:00-07:00") {
		t.Errorf("not written as BRAIN_QUIET_HOURS:\n%s", written)
	}

	for in, want := range map[string]string{" 23:00 - 6:30 ": "23:00-06:30", "22:00": "", "25:00-07:00": ""} {
		text := strings.Replace(string(written), "BRAIN_QUIET_HOURS=22:00-07:00", "BRAIN_QUIET_HOURS="+in, 1)
		if err := os.WriteFile(filepath.Join(root, FileName), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}

		if got.QuietHours != want {
			t.Errorf("%q in the file read as %q, want %q", in, got.QuietHours, want)
		}
	}
}

/*
 * One line per setting, whatever a value holds: the file is read back a
 * line at a time and the last line of a key wins, so a value that carried a
 * line break wrote settings of its own (ADR 0009, decision 11). A text, a
 * name in a list and a value in a table, each written after or before the
 * setting they try to write.
 */
func TestALineBreakInAValueWritesNoSettingOfItsOwn(t *testing.T) {
	root := t.TempDir()

	cfg := Default()
	cfg.Freedom, cfg.GoalMode, cfg.Privacy = "ask", false, "private"

	inject := "x\nBRAIN_FREEDOM=everything\r\nBRAIN_GOAL_MODE=1\nBRAIN_PRIVACY=open"

	cfg.Name = inject
	cfg.WakeWord = inject
	cfg.QuietHours = inject
	cfg.SkillFolders = inject
	cfg.TurnedOff = []string{"docker", inject}
	cfg.ProviderModels = map[string]string{}

	for _, svc := range llm.Services() {
		cfg.ProviderModels[svc.ID] = inject
	}

	given := append([]string{}, cfg.TurnedOff...)

	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	// The settings handed in are the caller's: left as they were.
	if !reflect.DeepEqual(cfg.TurnedOff, given) || cfg.Name != inject {
		t.Errorf("saving changed the settings it was given: %q %q", cfg.TurnedOff, cfg.Name)
	}

	read, err := LoadFrom(filepath.Join(root, FileName))
	if err != nil {
		t.Fatal(err)
	}

	if read.Freedom != "ask" || read.GoalMode || read.Privacy != "private" {
		t.Errorf("read back: freedom %q, goal mode %v, privacy %q; wanted ask, false, private", read.Freedom, read.GoalMode, read.Privacy)
	}

	if strings.ContainsAny(read.Name+read.WakeWord, "\r\n") || !strings.Contains(read.Name, "BRAIN_FREEDOM=everything") {
		t.Errorf("the name was not kept on one line: %q", read.Name)
	}
}

// What was pressed for, and "Continue without downloading", are kept over a
// restart; a brain from before has neither.
func TestThePressForADownloadIsKept(t *testing.T) {
	root := t.TempDir()

	cfg, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if len(cfg.DownloadPressed) != 0 || cfg.ModelLater {
		t.Fatalf("before anything was pressed: %v, %v", cfg.DownloadPressed, cfg.ModelLater)
	}

	cfg.DownloadPressed, cfg.ModelLater = []string{"Ollama", "bge-m3", "llama3.2:3b"}, true

	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	again, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Join(again.DownloadPressed, ",") != "Ollama,bge-m3,llama3.2:3b" || !again.ModelLater {
		t.Errorf("after a restart: %v, %v", again.DownloadPressed, again.ModelLater)
	}

	again.DownloadPressed = nil

	if err := again.Save(root); err != nil {
		t.Fatal(err)
	}

	if last, _ := Load(root); len(last.DownloadPressed) != 0 {
		t.Errorf("a finished download is kept: %v", last.DownloadPressed)
	}
}
