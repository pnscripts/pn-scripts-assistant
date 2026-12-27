package account

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// packagedAs makes this test a copy from the Microsoft Store in a home of its
// own, with the AppData Windows gives an account.
func packagedAs(t *testing.T, yes bool) (home, appData string) {
	t.Helper()

	home = t.TempDir()
	appData = filepath.Join(home, "AppData", "Roaming")

	for name, at := range map[string]string{"HOME": home, "USERPROFILE": home, "APPDATA": appData,
		"XDG_CONFIG_HOME": appData, "LOCALAPPDATA": filepath.Join(home, "AppData", "Local")} {
		t.Setenv(name, at)
	}

	t.Cleanup(PretendPackaged(yes))

	return home, appData
}

func TestACopyFromTheStoreKeepsItsSettingsWhereRemovalLeavesThem(t *testing.T) {
	home, appData := packagedAs(t, true)

	if dir, err := ConfigDir(); err != nil || dir != filepath.Join(home, ".config") {
		t.Errorf("the settings of a copy from the Store are in %s (%v)", dir, err)
	}

	for dir, goes := range map[string]bool{
		appData: true,
		filepath.Join(home, "appdata", "LOCAL", "My Brain"): true,
		filepath.Join(home, "AppDataNotes"):                 false,
		filepath.Join(home, ".local", "share"):              false,
		filepath.Dir(home):                                  false,
	} {
		if GoesWithThePackage(dir) != goes {
			t.Errorf("%s goes with the program: %v", dir, !goes)
		}
	}

	// What can be made again is named by where Windows really keeps it, so a
	// program started from here finds it.
	if dir, err := CacheDir(); err != nil || !strings.HasSuffix(filepath.ToSlash(dir), "/Packages/PNScripts.Test_0/LocalCache/Local") {
		t.Errorf("what can be made again is in %s (%v)", dir, err)
	}

	defer PretendPackaged(false)()

	if dir, _ := CacheDir(); strings.Contains(dir, "Packages") {
		t.Errorf("the ordinary copy keeps it in %s", dir)
	}

	if dir, err := ConfigDir(); err != nil || dir != appData {
		t.Errorf("the settings of the ordinary copy moved to %s (%v)", dir, err)
	}

	if GoesWithThePackage(appData) {
		t.Error("the ordinary copy's AppData does not go with it")
	}
}

func TestTheSecondCopyBeginsWithTheSettingsOfTheFirst(t *testing.T) {
	for _, store := range []bool{true, false} {
		home, appData := packagedAs(t, store)

		first, second := appData, filepath.Join(home, ".config")
		if !store {
			first, second = second, first
		}

		// Nothing there yet: nothing is made.
		if err := BringSettings("prog"); err != nil {
			t.Fatal(err)
		}

		if _, err := os.Stat(filepath.Join(second, "prog")); err == nil {
			t.Fatal("settings appeared out of nothing")
		}

		key := filepath.Join("prog", "keys", "ab.dpapi")

		for at, text := range map[string]string{key: "the key", filepath.Join("prog", "last-root.json"): "{}"} {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(first, at)), 0o700); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(first, at), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		if err := BringSettings("prog"); err != nil {
			t.Fatal(err)
		}

		if raw, err := os.ReadFile(filepath.Join(second, key)); err != nil || string(raw) != "the key" {
			t.Errorf("store %v: the key did not come over: %q %v", store, raw, err)
		}

		if _, err := os.Stat(filepath.Join(first, key)); err != nil {
			t.Errorf("store %v: the other copy lost its key: %v", store, err)
		}

		if left, _ := filepath.Glob(filepath.Join(second, "prog.half-*")); len(left) > 0 {
			t.Errorf("store %v: left behind: %v", store, left)
		}

		// Settings of its own are never touched.
		if err := os.WriteFile(filepath.Join(second, key), []byte("its own"), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := BringSettings("prog"); err != nil {
			t.Fatal(err)
		}

		if raw, _ := os.ReadFile(filepath.Join(second, key)); string(raw) != "its own" {
			t.Errorf("store %v: settings that were there were replaced", store)
		}
	}
}

func TestAPackageIsKnownByTheFolderWindowsPutItIn(t *testing.T) {
	for exe, family := range map[string]string{
		`C:\Program Files\WindowsApps\PNScripts.PNScriptsAssistant_2.0.7.0_x64__awzesf5kzm008\pn-scripts-assistant.exe`: "PNScripts.PNScriptsAssistant_awzesf5kzm008",
		`D:\windowsapps\A.B_1.0.0.0_x64__h\bin\x.exe`:                                                                   "A.B_h",
		`C:\Users\a\AppData\Local\Microsoft\WindowsApps\pn-scripts-assistant.exe`:                                       "",
		`C:\Users\a\AppData\Local\Programs\PN Scripts Assistant\pn-scripts-assistant.exe`:                               "",
		`C:\WindowsApps\my_own_folder_with_names\x.exe`:                                                                 "",
		"x.exe": "",
		"":      "",
	} {
		if got := familyOf(exe); got != family {
			t.Errorf("%s is of %q, want %q", exe, got, family)
		}
	}
}
