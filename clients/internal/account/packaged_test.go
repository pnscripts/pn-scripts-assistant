package account

import (
	"os"
	"path/filepath"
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

	defer PretendPackaged(false)()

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
