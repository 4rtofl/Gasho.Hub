// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package sys

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// killed is how a process that is ended so exits, as one ended by ^C does.
const killed = 0xC000013A

var ntResumeProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")

// Group is a process started with StartGroup, and those it starts: a Job Object, which ends them all when this process
// ends, however it does.
type Group struct {
	mu  sync.Mutex
	job windows.Handle
}

// StartGroup starts cmd in a Job Object of its own, without a window. It runs only once it is in it, so that nothing it
// starts is left out.
func StartGroup(cmd *exec.Cmd) (*Group, error) {
	job, err := newJob()
	if err != nil {
		return nil, err
	}
	g := &Group{job: job}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		g.Close()
		return nil, err
	}
	var failed error
	err = cmd.Process.WithHandle(func(h uintptr) {
		if failed = windows.AssignProcessToJobObject(job, windows.Handle(h)); failed != nil {
			return
		}
		if status, _, _ := ntResumeProcess.Call(h); status != 0 {
			failed = fmt.Errorf("NtResumeProcess: %#x", status)
		}
	})
	if err = errors.Join(err, failed); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		g.Close()
		return nil, err
	}
	return g, nil
}

func newJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE},
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

// Kill ends them all at once.
func (g *Group) Kill() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job != 0 {
		_ = windows.TerminateJobObject(g.job, killed)
	}
}

// Close gives back what the group holds, once its process has ended: what it started and left ends with it.
func (g *Group) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job != 0 {
		windows.CloseHandle(g.job)
		g.job = 0
	}
}

// StartApart starts cmd without a window, to go on after this process and the terminal it runs in: out of the Job Object
// this one is in, where that lets it.
func StartApart(cmd *exec.Cmd) error {
	flags := uint32(windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags | windows.CREATE_BREAKAWAY_FROM_JOB}
	err := cmd.Start()
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		again := exec.Command(cmd.Path)
		again.Args, again.Env, again.Dir = cmd.Args, cmd.Env, cmd.Dir
		again.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
		*cmd = *again
		err = cmd.Start()
	}
	if err != nil {
		return err
	}
	return cmd.Process.Release()
}

// ---- telling a process to end ----

// Windows has no SIGTERM: a process that can be told to end waits for an event with its number in the name, which only
// this user (and the system) can set. gasho-daemon's are named so too.
func endEvent(pid int) (*uint16, error) {
	return windows.UTF16PtrFromString(fmt.Sprintf(`Global\gasho-end-%d`, pid))
}

// OnTold calls end when another process tells this one to end (TellToEnd), in a goroutine that defers crash, for its panic
// (hublog.Crash, which this package does not know of).
func OnTold(crash, end func()) error {
	name, err := endEvent(os.Getpid())
	if err != nil {
		return err
	}
	sd, err := private(objectACE)
	if err != nil {
		return err
	}
	event, err := windows.CreateEvent(attributes(sd), 1, 0, name)
	if err != nil {
		if event != 0 {
			windows.CloseHandle(event)
		}
		return fmt.Errorf("the event that tells this process to end: %w", err)
	}
	go func() {
		defer crash()
		// The event stays for as long as the process does.
		if s, err := windows.WaitForSingleObject(event, windows.INFINITE); err == nil && s == windows.WAIT_OBJECT_0 {
			end()
		}
	}()
	return nil
}

// TellToEnd tells the process pid to end; an error when it does not wait to be told (OnTold), or is not this user's.
func TellToEnd(pid int) error {
	name, err := endEvent(pid)
	if err != nil {
		return err
	}
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	return windows.SetEvent(event)
}
