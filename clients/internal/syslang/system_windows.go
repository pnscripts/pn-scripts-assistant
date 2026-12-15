//go:build windows

package syslang

import (
	"os"

	"golang.org/x/sys/windows"
)

var userUILanguage = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

// fromSystem is the user's display language, which is what Windows draws its
// own menus in; the locale variables only when that cannot be read.
func fromSystem() string {
	if userUILanguage.Find() == nil {
		id, _, _ := userUILanguage.Call()
		if lang := fromLangID(uint16(id)); lang != "" {
			return lang
		}
	}

	return fromEnv(os.Getenv)
}
