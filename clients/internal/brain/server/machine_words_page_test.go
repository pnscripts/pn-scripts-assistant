package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

/*
 * The machine card says only what the system reports (2.0.2). On Windows
 * the memory is read from 2.0.2 on and the load is not: the card showed the
 * memory beside "no figure is shown", and on a system that says only how
 * much memory there is, "0 of N GB" in use. The two small functions that
 * choose the words run here in node, cut out of the page's own script.
 */
func TestTheMachineCardSaysOnlyWhatTheSystemReports(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	source, err := os.ReadFile("assets/js/dashboard.js")
	if err != nil {
		t.Fatal(err)
	}

	cut := regexp.MustCompile(`(?s)    // machine words: begin\n(.*?)    // machine words: end\n`).FindSubmatch(source)
	if cut == nil {
		t.Fatal("dashboard.js has no machine words to test")
	}

	cases := []map[string]any{
		{"available": true, "memory_total_bytes": 32 << 30, "memory_used_bytes": 8 << 30},  // Linux
		{"available": false, "memory_total_bytes": 32 << 30, "memory_used_bytes": 8 << 30}, // Windows
		{"available": false, "memory_total_bytes": 32 << 30, "memory_used_bytes": 0},       // only the total
		{"available": false, "memory_total_bytes": 0, "memory_used_bytes": 0},              // nothing
	}

	in, _ := json.Marshal(cases)
	code := "const T = (key, vars) => key + (vars ? ' ' + JSON.stringify(vars) : '');\n" +
		"const gigabytes = (n) => Math.round(n / 2 ** 30) + ' GB';\n" +
		string(cut[1]) +
		"\nconsole.log(JSON.stringify(" + string(in) + ".map(l => [machineNoteKey(l), memoryWords(l)])));\n"

	file := filepath.Join(t.TempDir(), "run.js")
	os.WriteFile(file, []byte(code), 0o644)

	raw, err := exec.Command("node", file).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	var got [][2]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}

	want := [][2]string{
		{"cc.machine.why", `cc.machine.of {"used":"8 GB","total":"32 GB"}`},
		{"cc.machine.memoryOnly", `cc.machine.of {"used":"8 GB","total":"32 GB"}`},
		{"cc.machine.memoryOnly", `cc.machine.total {"total":"32 GB"}`},
		{"cc.machine.noLoad", "cc.machine.notMeasurable"},
	}

	if len(got) != len(want) {
		t.Fatalf("%d answers for %d machines: %s", len(got), len(want), raw)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%v is said as %v, want %v", cases[i], got[i], want[i])
		}
	}

	// And the page has the words, in both languages.
	words, _ := os.ReadFile("assets/js/i18n.js")
	for _, key := range []string{"'cc.machine.memoryOnly'", "'cc.machine.total'"} {
		if !strings.Contains(string(words), key) {
			t.Errorf("i18n.js has no %s", key)
		}
	}
}
