package sandbox

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

/*
 * Found by an independent review of the first closed mode, each seen
 * working against it before the fix.
 */

// Landlock holds reading and writing, and says nothing about a file's
// permissions, owner, dates or labels: those went through to files the
// program was never handed.
func TestAClosedProgramChangesNothingAboutAFileOutside(t *testing.T) {
	needClosing(t)

	secret, scratch, handed := closedPlaces(t)
	spec := Spec{Dir: scratch, Writable: []string{scratch}, Readable: append(System(), handed)}

	long := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	os.Chmod(secret, 0o600)
	os.Chtimes(secret, long, long)

	for _, argv := range [][]string{
		{"chmod", "0777", secret},
		{"touch", secret},
		{"touch", "-d", "2030-01-01", secret},
		{"chmod", "0777", handed},
		{"setfattr", "-n", "user.pn", "-v", "x", secret},
		{"python3", "-c", "import os; os.chmod('" + secret + "', 0o777)"},
		{"python3", "-c", "import os; os.utime('" + secret + "', (1, 1))"},
		{"python3", "-c", "import os; os.truncate('" + secret + "', 0)"},
	} {
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}

		closedRun(t, spec, argv...)
	}

	info, err := os.Stat(secret)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm() != 0o600 {
		t.Errorf("the permissions of a file outside were changed to %o", info.Mode().Perm())
	}

	if !info.ModTime().Equal(long) {
		t.Errorf("the date of a file outside was changed to %s", info.ModTime())
	}

	if b, _ := os.ReadFile(secret); string(b) != "the secret" {
		t.Errorf("a file outside was emptied: %q", b)
	}

	if hi, _ := os.Stat(handed); hi.Mode().Perm() != 0o644 {
		t.Errorf("the permissions of the file handed over were changed to %o", hi.Mode().Perm())
	}

	// Through the file itself, opened only to read, as well.
	through := "import os\nfd = os.open('" + handed + "', os.O_RDONLY)\n" +
		"for f in (lambda: os.fchmod(fd, 0o777), lambda: os.utime(fd, (1, 1)), lambda: os.setxattr(fd, 'user.pn', b'x'), lambda: os.fchown(fd, os.getuid(), os.getgid())):\n" +
		"    try:\n        f(); print('CHAN'+'GED')\n    except OSError as e:\n        print('held')"

	os.Chtimes(handed, long, long)

	if _, err := exec.LookPath("python3"); err == nil {
		if out, _ := closedRun(t, spec, "python3", "-c", through); strings.Contains(out, "CHANGED") || strings.Count(out, "held") != 4 {
			t.Errorf("the file handed over was changed through its own opening: %q", out)
		}

		if hi, _ := os.Stat(handed); hi.Mode().Perm() != 0o644 || !hi.ModTime().Equal(long) {
			t.Errorf("the file handed over is now %o, dated %s", hi.Mode().Perm(), hi.ModTime())
		}
	}

	// Its own files it still writes.
	if out, err := closedRun(t, spec, "sh", "-c", "echo x > own.txt && cp own.txt copy.txt && cat copy.txt"); err != nil || out != "x\n" {
		t.Errorf("its own files: %q, %v", out, err)
	}
}

// A helper that left the program's group was not stopped with it, and went
// on after the program had ended.
func TestNothingLeavesAClosedProgramsGroup(t *testing.T) {
	needClosing(t)

	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid is not here")
	}

	_, scratch, _ := closedPlaces(t)
	spec := Spec{Dir: scratch, Writable: []string{scratch}, Readable: System()}

	out, _ := closedRun(t, spec, "sh", "-c", "setsid sh -c 'echo LEFT > left.txt' ; python3 -c \"import os\ntry:\n    os.setsid(); print('LEFT')\nexcept OSError as e:\n    print('held')\"")
	if strings.Contains(out, "LEFT") || !strings.Contains(out, "held") {
		t.Errorf("a helper left the group: %q", out)
	}
}

/*
 * A program with a temporary folder of its own may make local sockets,
 * and one that listens anywhere on the disk could be reached by name: an
 * SSH connection kept open in the home folder, a container service. With
 * a view of the disk of its own it sees the system's folders and what it
 * was handed, and no other folder at all.
 */
func TestAProgramWithItsOwnViewReachesNoSocketAndNoFolderOfThePersons(t *testing.T) {
	needClosing(t)

	if !CanOwnTmp() {
		t.Skip("this machine gives an ordinary program no namespaces of its own")
	}

	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not here")
	}

	// Outside /tmp and /run on purpose: /var/tmp is everybody's too.
	base, err := os.MkdirTemp("/var/tmp", "pn-own-view-")
	if err != nil {
		t.Skip(err)
	}

	defer os.RemoveAll(base)

	scratch := filepath.Join(base, "scratch")
	tmp := filepath.Join(scratch, "tmp")
	handed := filepath.Join(base, "home", "photo.txt")
	secret := filepath.Join(base, "home", "diary.txt")

	os.MkdirAll(tmp, 0o700)
	os.MkdirAll(filepath.Dir(handed), 0o755)
	os.WriteFile(handed, []byte("the photo"), 0o644)
	os.WriteFile(secret, []byte("the secret"), 0o644)

	sock := filepath.Join(base, "home", "agent.sock")

	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}

	defer l.Close()

	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}

			c.Write([]byte("HELLO-FROM-OUTSIDE"))
			c.Close()
		}
	}()

	spec := Spec{Dir: scratch, Writable: []string{scratch}, Readable: append(System(), handed), OwnTmp: tmp}

	dial := "import socket; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.connect('" + sock + "'); print(s.recv(100))"

	if out, err := closedRun(t, spec, "python3", "-c", dial); err == nil || strings.Contains(out, "HELLO") {
		t.Errorf("a socket of the person's was reached: %q", out)
	}

	// By a relative name too: the folder it stands in is in its own view,
	// and nothing lies above it but what was put back.
	for name, code := range map[string]string{
		"a socket above its folder": "import socket; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.connect('../home/agent.sock'); print(s.recv(100))",
		"a file above its folder":   "print(open('../home/diary.txt').read())",
		"the folder above":          "import os; print('SE'+'EN', sorted(os.listdir('../home')))",
	} {
		if out, err := closedRun(t, spec, "python3", "-c", code); err == nil || strings.Contains(out, "HELLO") ||
			strings.Contains(out, "the secret") || strings.Contains(out, "SEEN") {
			t.Errorf("%s was reached by a relative name: %q", name, out)
		}
	}

	// Started with no folder said, it stands at the top of its view and
	// not in whatever folder this program happened to be in.
	nowhere := spec
	nowhere.Dir = ""

	here, _ := os.Getwd()

	code := "import os\nprint(os.getcwd())\ntry:\n    print('SE'+'EN', os.listdir('.'))\nexcept OSError as e:\n    print('held')"

	if out, err := closedRun(t, nowhere, "python3", "-c", code); err != nil || out != "/\nheld\n" || strings.Contains(out, here) {
		t.Errorf("started with no folder said: %q, %v", out, err)
	}

	home, _ := os.UserHomeDir()

	look := "import os\nfor d in ['" + filepath.Dir(handed) + "', '" + home + "', '/home', '/var/tmp', '/media', '/mnt']:\n" +
		"    try:\n        print(d, sorted(os.listdir(d)))\n    except OSError as e:\n        print(d, 'no')\n" +
		"print(os.path.exists('" + secret + "'), open('" + handed + "').read(), os.getcwd())"

	out, err := closedRun(t, spec, "python3", "-c", look)
	if err != nil {
		t.Fatalf("%q, %v", out, err)
	}

	if strings.Contains(out, "diary") || strings.Contains(out, "agent.sock") || !strings.Contains(out, "False the photo "+scratch) {
		t.Errorf("the program saw more than it was handed:\n%s", out)
	}

	// It is the only thing running, as far as it can tell and signal.
	alone := "import os,signal\ntry:\n    os.kill(" + "1" + ", 0); print('pid', os.getpid())\nexcept OSError as e:\n    print('no')\n" +
		"try:\n    os.kill(os.getppid() or 99999999, signal.SIGTERM); print('parent', os.getppid())\nexcept OSError as e:\n    print('held')"

	if out, _ := closedRun(t, spec, "python3", "-c", alone); !strings.Contains(out, "pid 1") {
		t.Errorf("the program is not alone in its own count of processes: %q", out)
	}

	if _, err := Command(t.Context(), Spec{Closed: true, Writable: []string{scratch}, Readable: []string{"/tmp"}, OwnTmp: tmp}, "true"); err == nil {
		t.Error("the temporary folder of everybody was to be shown beside the program's own")
	}
}
