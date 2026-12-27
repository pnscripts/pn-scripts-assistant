package tools

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/notdone"
)

/*
 * The command reaches the system's asker unchanged, and what the asker says
 * comes back. "env" stands in for pkexec here: a real one would put a
 * password dialog in front of whoever is at this machine.
 */
func TestRunAsAdminGoesThroughTheSystemsAsker(t *testing.T) {
	out, err := RunAsAdmin{Elevate: []string{"env", "PN_ELEVATED=yes"}}.Execute(context.Background(),
		json.RawMessage(`{"argv":["sh","-c","echo elevated:$PN_ELEVATED; echo 'a b'"]}`))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "elevated:yes") || !strings.Contains(out, "a b") {
		t.Errorf("got %q", out)
	}
}

func TestRunAsAdminUsesTheSystemsOwnDialog(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux")
	}

	argv, err := RunAsAdmin{}.elevated([]string{"apt-get", "install", "-y", "ffmpeg"})
	if err != nil {
		t.Skip(err)
	}

	if argv[0] != "pkexec" || strings.Join(argv[1:], " ") != "apt-get install -y ffmpeg" {
		t.Errorf("not asked through polkit: %v", argv)
	}

	if strings.Contains(strings.Join(argv, " "), "sudo") {
		t.Error("sudo cannot ask from here")
	}
}

// A code is kept as a code, as with run_command: a question to the system
// with the administrator's rights may be answered by one (review pass 4).
func TestRunAsAdminKeepsTheCode(t *testing.T) {
	raw := json.RawMessage(`{"argv":["sh","-c","echo inactive; exit 3"]}`)
	admin := RunAsAdmin{Elevate: []string{"env"}}

	out, evidence, err := Perform(context.Background(), admin, raw)
	if err != nil || out != "Exited with code 3.\n\ninactive" || len(evidence) != 1 || evidence[0].OK {
		t.Errorf("%q %+v %v", out, evidence, err)
	}

	d, _ := DeedOf("run_as_admin", admin, raw, "en")
	if d = Ended(d, "run_as_admin", out, evidence, err); d.Code != "3" || d.Outcome != notdone.Unknown {
		t.Errorf("%+v", d)
	}
}
