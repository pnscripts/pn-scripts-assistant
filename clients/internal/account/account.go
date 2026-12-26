/*
 * Package account is the one place that says where the folders of the
 * account this runs under are: its home, its settings folder, its cache,
 * and the variables that move them.
 *
 * One place, because of what happened on 08.12.2026. A test of the server
 * opened a brain in its own temporary folder and the program, doing what
 * it does for anybody, wrote down where that brain was: in the settings
 * folder of the account the tests ran under. From then on the owner's
 * computer remembered a folder under /tmp as the place of his brain. The
 * test was right and the program was right; nothing stood between a test
 * and the real account.
 *
 * So, in a test binary, the first thing this package does is move the
 * account away (see away.go): HOME and its relatives name a scratch folder
 * made for this one process, before any test and any other package of the
 * program runs. A test that wants the folders somewhere says so the way
 * it always did, with t.Setenv, and is followed. A test that says nothing
 * gets the scratch folder, and what the tests start as other programs
 * inherit it.
 *
 * Nothing outside this package asks the system where the account is:
 * TestNothingElseAsksWhereTheAccountIs holds every other file to that, so
 * a package added tomorrow is covered without anybody remembering to.
 *
 * Outside tests every function here is the one from package os, to the
 * letter.
 */
package account

import (
	"os"
	"path/filepath"
)

// Home is the account's home folder (os.UserHomeDir).
func Home() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	if away.yes && away.isTheAccounts(home) {
		return away.home(), nil
	}

	return home, nil
}

// ConfigDir is where this program keeps its settings for the account:
// os.UserConfigDir, or .config in the home folder for the copy from the
// Microsoft Store (packaged.go).
func ConfigDir() (string, error) {
	if Packaged() {
		return packagedConfig()
	}

	return plainConfig()
}

// plainConfig is where the account keeps settings (os.UserConfigDir).
func plainConfig() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}

	if away.yes && away.isTheAccounts(dir) {
		return away.config(), nil
	}

	return dir, nil
}

// CacheDir is where the account keeps what can be made again
// (os.UserCacheDir); for the copy from the Microsoft Store, the package's own
// folder there, which goes with it (packaged.go).
func CacheDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}

	if away.yes && away.isTheAccounts(dir) {
		dir = away.cache()
	}

	if family := inPackage(); family != "" {
		return filepath.Join(dir, "Packages", family, "LocalCache", "Local"), nil
	}

	return dir, nil
}

/*
 * Env reads one of the variables that say where the account's folders
 * are: HOME, USERPROFILE, APPDATA, LOCALAPPDATA, XDG_CONFIG_HOME,
 * XDG_DATA_HOME, XDG_CACHE_HOME, XDG_STATE_HOME, XDG_RUNTIME_DIR,
 * DBUS_SESSION_BUS_ADDRESS.
 *
 * A name that is none of them is a mistake of the caller and reads as
 * empty, so this cannot become a second os.Getenv.
 */
func Env(name string) string {
	if !Moves(name) {
		return ""
	}

	v := os.Getenv(name)

	if away.yes && v != "" && !away.back(name) && (away.isTheAccounts(v) || v == away.realEnv[name]) {
		// Put back by something: the account's own answer is not given.
		if name == "HOME" || name == "USERPROFILE" {
			return away.home()
		}

		return ""
	}

	return v
}

// Moves reports whether name is one of the variables Env reads.
func Moves(name string) bool {
	for _, n := range Variables() {
		if n == name {
			return true
		}
	}

	return false
}

// Variables are the names that say where the account's folders are, and
// through which its own services are reached.
func Variables() []string {
	return []string{
		"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA",
		"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME",
		"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS",
	}
}

/*
 * InATest reports whether this process is a test whose account was moved
 * away, and where to. For what must not happen to a real account from a
 * test at all (the system's keyring, drives plugged into the computer).
 */
func InATest() (scratch string, yes bool) {
	return away.root, away.yes
}
