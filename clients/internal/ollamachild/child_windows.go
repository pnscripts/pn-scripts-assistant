package ollamachild

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

/*
 * holder is the job object the child is put in.
 *
 * Windows has no process groups to signal. A job object holds the child and
 * everything it starts; ending the job ends all of them, and a job marked
 * "kill on close" is ended by the system when the last handle to it closes,
 * which is when this program is gone, however it went.
 */
type holder any

type job struct{ handle windows.Handle }

const createNoWindow = 0x08000000

// prepare starts the child without a console window of its own.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | windows.CREATE_NEW_PROCESS_GROUP}
}

// hold puts the child in a job of its own. A child that could not be put
// in one is not kept: the caller ends it.
func hold(cmd *exec.Cmd) (holder, error) {
	if cmd.Process == nil {
		return nil, errors.New("the child has no process")
	}

	handle, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("creating a job object: %w", err)
	}

	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE

	if _, err := windows.SetInformationJobObject(handle, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(handle)

		return nil, fmt.Errorf("setting the job object: %w", err)
	}

	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		windows.CloseHandle(handle)

		return nil, fmt.Errorf("opening the child: %w", err)
	}
	defer windows.CloseHandle(process)

	if err := windows.AssignProcessToJobObject(handle, process); err != nil {
		windows.CloseHandle(handle)

		return nil, fmt.Errorf("putting the child in its job: %w", err)
	}

	return &job{handle: handle}, nil
}

/*
 * ask ends the child and what it started. There is no asking on Windows: a
 * program without a console cannot be sent Ctrl+Break, and Ollama keeps
 * nothing that an abrupt end damages (models are files it only reads, and a
 * download it was in the middle of is taken up again).
 */
func ask(cmd *exec.Cmd, held holder) { end(cmd, held) }

func end(cmd *exec.Cmd, held holder) {
	if j, ok := held.(*job); ok && j != nil {
		_ = windows.TerminateJobObject(j.handle, 1)

		return
	}

	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// sweep ends whatever the child left and lets the job go.
func sweep(_ *exec.Cmd, held holder) {
	if j, ok := held.(*job); ok && j != nil {
		_ = windows.TerminateJobObject(j.handle, 1)
		_ = windows.CloseHandle(j.handle)
	}
}
