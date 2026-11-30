package sandbox

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func needClosing(t *testing.T) {
	t.Helper()

	if !CanClose() {
		t.Skip("this machine cannot close a program in")
	}
}

// closedRun runs argv closed in and gives back what it printed and how it ended.
func closedRun(t *testing.T, spec Spec, argv ...string) (string, error) {
	t.Helper()

	spec.Closed = true

	cmd, err := Command(context.Background(), spec, argv...)
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out

	err = cmd.Run()

	return out.String(), err
}

// A home with one secret in it, a scratch folder, and one file handed over.
func closedPlaces(t *testing.T) (secret, scratch, handed string) {
	t.Helper()

	base := t.TempDir()
	home := filepath.Join(base, "home")
	scratch = filepath.Join(base, "scratch")
	secret = filepath.Join(home, "diary.txt")
	handed = filepath.Join(home, "photo.txt")

	for _, d := range []string{home, scratch} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	os.WriteFile(secret, []byte("the secret"), 0o644)
	os.WriteFile(handed, []byte("the photo"), 0o644)

	return secret, scratch, handed
}

func TestAClosedProgramReadsOnlyWhatItWasHanded(t *testing.T) {
	needClosing(t)

	secret, scratch, handed := closedPlaces(t)
	spec := Spec{Dir: scratch, Writable: []string{scratch}, Readable: append(System(), handed)}

	out, err := closedRun(t, spec, "cat", handed)
	if err != nil || out != "the photo" {
		t.Fatalf("the file handed over was not read: %q, %v", out, err)
	}

	for _, argv := range [][]string{
		{"cat", secret},
		{"ls", filepath.Dir(secret)},
		{"sh", "-c", "cat < " + secret},
		{"python3", "-c", "print(open(" + strconv.Quote(secret) + ").read())"},
	} {
		out, err := closedRun(t, spec, argv...)
		if err == nil || strings.Contains(out, "the secret") || strings.Contains(out, "diary.txt\n") {
			t.Errorf("%v read what it was not handed: %q, %v", argv, out, err)
		}
	}
}

func TestAClosedProgramWritesOnlyInItsFolder(t *testing.T) {
	needClosing(t)

	secret, scratch, handed := closedPlaces(t)
	home := filepath.Dir(secret)
	spec := Spec{Dir: scratch, Writable: []string{scratch}, Readable: append(System(), handed)}

	for _, argv := range [][]string{
		{"sh", "-c", "echo x > " + filepath.Join(home, "new.txt")},
		{"sh", "-c", "echo x >> " + handed},
		{"rm", handed},
		{"ln", "-s", "/etc/hostname", filepath.Join(home, "link")},
		{"sh", "-c", "echo x > /tmp/pn-closed-escape-" + strconv.Itoa(os.Getpid())},
	} {
		closedRun(t, spec, argv...)
	}

	if got, _ := os.ReadFile(handed); string(got) != "the photo" {
		t.Errorf("the file handed over was changed: %q", got)
	}

	entries, _ := os.ReadDir(home)
	if len(entries) != 2 {
		t.Errorf("the home folder was written in: %v", entries)
	}

	if _, err := os.Stat("/tmp/pn-closed-escape-" + strconv.Itoa(os.Getpid())); err == nil {
		os.Remove("/tmp/pn-closed-escape-" + strconv.Itoa(os.Getpid()))
		t.Error("the temporary folder of everybody was written in")
	}

	if out, err := closedRun(t, spec, "sh", "-c", "echo made > made.txt && cat made.txt"); err != nil || out != "made\n" {
		t.Errorf("writing in its own folder was refused too: %q, %v", out, err)
	}
}

func TestAClosedProgramHasNoNetwork(t *testing.T) {
	needClosing(t)

	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not here")
	}

	_, scratch, _ := closedPlaces(t)

	// Something of this computer's to reach: a listener on loopback.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer l.Close()

	reached := make(chan struct{}, 8)

	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}

			reached <- struct{}{}
			c.Close()
		}
	}()

	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	spec := Spec{Dir: scratch, Writable: []string{scratch}, Readable: System()}

	tries := map[string]string{
		"tcp":  "import socket; s=socket.socket(socket.AF_INET, socket.SOCK_STREAM); s.connect(('127.0.0.1'," + port + ")); print('REA'+'CHED')",
		"udp":  "import socket; s=socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.sendto(b'x',('127.0.0.1'," + port + ")); print('REA'+'CHED')",
		"tcp6": "import socket; s=socket.socket(socket.AF_INET6, socket.SOCK_STREAM); print('REA'+'CHED')",
		"raw":  "import socket; s=socket.socket(socket.AF_NETLINK, socket.SOCK_RAW); print('REA'+'CHED')",
		"unix": "import socket; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); print('REA'+'CHED')",
	}

	for name, code := range tries {
		out, err := closedRun(t, spec, "python3", "-c", code)
		if err == nil || strings.Contains(out, "REACHED") {
			t.Errorf("%s: a closed program made a socket: %q", name, out)
		}
	}

	select {
	case <-reached:
		t.Error("the listener on this computer was reached")
	default:
	}

	// The same connection without the closing does arrive: the test would
	// otherwise pass for a reason of its own.
	open, err := Command(context.Background(), Spec{Dir: scratch}, "python3", "-c", tries["tcp"])
	if err != nil {
		t.Fatal(err)
	}

	if out, err := open.CombinedOutput(); err != nil || !strings.Contains(string(out), "REACHED") {
		t.Fatalf("the open program did not reach the listener either: %q, %v", out, err)
	}

	// A pair of sockets has no address; programs talk to their own
	// helpers through one, and that stays.
	if out, err := closedRun(t, spec, "python3", "-c", "import socket; a,b=socket.socketpair(); a.send(b'x'); print(b.recv(1))"); err != nil {
		t.Errorf("a pair of sockets was refused: %q, %v", out, err)
	}
}

/*
 * A program that makes its socket in /tmp whatever it is told (LibreOffice)
 * is shown a /tmp of its own: its socket lands in its folder, the real
 * temporary folder and the session's sockets are not there for it, and
 * the network stays refused.
 */
func TestAProgramWithATemporaryFolderOfItsOwn(t *testing.T) {
	needClosing(t)

	if !CanOwnTmp() {
		t.Skip("this machine gives an ordinary program no namespaces of its own")
	}

	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not here")
	}

	_, scratch, handed := closedPlaces(t)
	tmp := filepath.Join(scratch, "tmp")
	os.MkdirAll(tmp, 0o700)

	// Something in the real temporary folder, and a socket of the session.
	theirs, err := os.CreateTemp("", "pn-everybodys-*")
	if err != nil {
		t.Fatal(err)
	}

	theirs.WriteString("everybody's")
	theirs.Close()

	defer os.Remove(theirs.Name())

	spec := Spec{Dir: scratch, Writable: []string{scratch}, Readable: append(System(), handed), OwnTmp: tmp}

	code := "import socket,os; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind('/tmp/own.sock'); print('BO'+'UND', os.listdir('/tmp'))"

	out, err := closedRun(t, spec, "python3", "-c", code)
	if err != nil || !strings.Contains(out, "BOUND") || !strings.Contains(out, "'own.sock'") ||
		strings.Contains(out, filepath.Base(theirs.Name())) {
		t.Fatalf("a socket in its own temporary folder: %q, %v", out, err)
	}

	if _, err := os.Lstat(filepath.Join(tmp, "own.sock")); err != nil {
		t.Errorf("the socket is not in the folder it was given: %v", err)
	}

	if out, err := closedRun(t, spec, "cat", theirs.Name()); err == nil || strings.Contains(out, "everybody's") {
		t.Errorf("the temporary folder of everybody was read: %q", out)
	}

	// The places it was told still hold, though they lie in /tmp here.
	if out, err := closedRun(t, spec, "sh", "-c", "cat "+handed+" && echo made > made.txt && pwd"); err != nil ||
		!strings.Contains(out, "the photo") || !strings.Contains(out, scratch) {
		t.Errorf("its own places were lost: %q, %v", out, err)
	}

	if got, _ := os.ReadFile(filepath.Join(scratch, "made.txt")); string(got) != "made\n" {
		t.Errorf("what it made is not in its folder: %q", got)
	}

	inet := "import socket; s=socket.socket(socket.AF_INET, socket.SOCK_STREAM); print('REA'+'CHED')"

	if out, err := closedRun(t, spec, "python3", "-c", inet); err == nil || strings.Contains(out, "REACHED") {
		t.Errorf("a temporary folder of its own allowed the network: %q", out)
	}

	// It cannot arrange the view back: the real /tmp stays out of reach.
	undo := "import ctypes,os; libc=ctypes.CDLL(None, use_errno=True); r=libc.umount2(b'/tmp', 2); print('UN'+'DONE' if r == 0 else 'held', os.listdir('/tmp'))"

	if out, _ := closedRun(t, spec, "python3", "-c", undo); !strings.Contains(out, "held") || strings.Contains(out, "UNDONE") {
		t.Errorf("the program took its view of the disk apart: %q", out)
	}

	powers := "print([l for l in open('/proc/self/status') if l.startswith('Cap')])"

	if out, _ := closedRun(t, spec, "python3", "-c", powers); strings.Count(out, "0000000000000000") < 4 {
		t.Errorf("the program kept powers: %q", out)
	}

	bus := "import socket,os; s=socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.connect('/run/user/%d/bus' % os.getuid()); print('REA'+'CHED')"

	if out, err := closedRun(t, spec, "python3", "-c", bus); err == nil || strings.Contains(out, "REACHED") {
		t.Errorf("the session's own socket was reached: %q", out)
	}
}

func TestATemporaryFolderOfItsOwnIsInsideWhatItMayWrite(t *testing.T) {
	needClosing(t)

	if !CanOwnTmp() {
		t.Skip("this machine gives an ordinary program no namespaces of its own")
	}

	_, scratch, _ := closedPlaces(t)

	_, err := Command(context.Background(), Spec{Closed: true, Writable: []string{scratch}, OwnTmp: t.TempDir()}, "true")
	if err == nil {
		t.Fatal("a folder outside what the program may write was to become its temporary folder")
	}
}

func TestAClosedProgramDoesNotReadAnotherProcess(t *testing.T) {
	needClosing(t)

	_, scratch, _ := closedPlaces(t)
	t.Setenv("PN_TEST_ONLY_MINE", "not-for-the-program")

	spec := Spec{Dir: scratch, Writable: []string{scratch}, Readable: append(System(), "/proc")}

	out, err := closedRun(t, spec, "cat", "/proc/"+strconv.Itoa(os.Getpid())+"/environ")
	if err == nil || strings.Contains(out, "not-for-the-program") {
		t.Errorf("a closed program read this process: %v", err)
	}
}

func TestAClosedProgramStartsNowhereItCannotBeHeld(t *testing.T) {
	needClosing(t)

	_, scratch, _ := closedPlaces(t)

	// A folder to write in that is not there: existing() drops it, and a
	// program with nowhere to write still starts, held.
	spec := Spec{Dir: scratch, Writable: []string{filepath.Join(scratch, "missing")}, Readable: System()}

	if out, err := closedRun(t, spec, "sh", "-c", "echo x > here.txt"); err == nil {
		t.Errorf("a program with nowhere to write wrote: %q", out)
	}

	if _, err := os.Stat(filepath.Join(scratch, "here.txt")); err == nil {
		t.Error("the file is there")
	}
}

func TestClosingIsRefusedWhereItCannotBeDone(t *testing.T) {
	was := enabled
	enabled = false

	defer func() { enabled = was }()

	_, err := Command(context.Background(), Spec{Closed: true, Writable: []string{t.TempDir()}}, "true")
	if !errors.Is(err, ErrNotClosed) {
		t.Fatalf("a program was to be started open where closed was asked: %v", err)
	}
}

func TestSystemHoldsNothingOfAPersons(t *testing.T) {
	home, _ := os.UserHomeDir()

	for _, dir := range System() {
		for _, mine := range []string{"/home", "/root", "/media", "/mnt", "/run", "/tmp", "/var/tmp", "/srv", home} {
			if dir == "/" || dir == mine || strings.HasPrefix(dir, mine+"/") || strings.HasPrefix(mine, dir+"/") {
				t.Errorf("%s is among the system's folders and reaches %s", dir, mine)
			}
		}
	}
}
