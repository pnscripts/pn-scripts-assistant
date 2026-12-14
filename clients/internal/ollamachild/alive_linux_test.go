package ollamachild

import (
	"os"
	"strconv"
	"strings"
)

func zombie(pid int) bool {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true
	}

	// "pid (name) state ...": the state follows the last bracket.
	text := string(raw)
	at := strings.LastIndex(text, ")")

	return at < 0 || strings.HasPrefix(strings.TrimSpace(text[at+1:]), "Z")
}
