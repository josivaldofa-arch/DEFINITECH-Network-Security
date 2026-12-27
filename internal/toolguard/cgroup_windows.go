//go:build windows

package toolguard

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// cgroupScope is the Windows equivalent of the Linux per-command cgroup.
// The Job Object is created before the child and remains open for its lifetime.
type cgroupScope struct {
	dir              string
	handle           windows.Handle
	active           bool
	memoryLimitBytes int64
}

func CgroupV2Available() bool { return false }

func newCgroupScope(limitBytes int64, pidsLimit int) *cgroupScope {
	if limitBytes < 0 || pidsLimit < 0 {
		return nil
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil
	}
	scope := &cgroupScope{handle: job, memoryLimitBytes: limitBytes}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	flags := uint32(windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE)
	if limitBytes > 0 {
		flags |= windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		info.JobMemoryLimit = uintptr(limitBytes)
	}
	if pidsLimit > 0 {
		if uint64(pidsLimit) > uint64(^uint32(0)) {
			_ = windows.CloseHandle(job)
			return nil
		}
		flags |= windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
		info.BasicLimitInformation.ActiveProcessLimit = uint32(pidsLimit)
	}
	info.BasicLimitInformation.LimitFlags = flags
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return nil
	}
	return scope
}

// Windows Job Objects are unnamed kernel objects; they cannot be reopened by a
// filesystem path. Background helpers create and own their own Job Object.
func openCgroupScope(_ string) *cgroupScope { return nil }

func (s *cgroupScope) CloseFD() {}

func (s *cgroupScope) Kill() {
	if s != nil && s.handle != 0 && s.active {
		_ = windows.TerminateJobObject(s.handle, 1)
	}
}

// The kernel enforces the aggregate job memory cap. Detailed classification of
// memory-limit termination is handled separately from ordinary process exit.
func (s *cgroupScope) OOMKilled() bool { return false }

func (s *cgroupScope) Cleanup() {
	if s == nil || s.handle == 0 {
		return
	}
	if s.active {
		_ = windows.TerminateJobObject(s.handle, 1)
	}
	_ = windows.CloseHandle(s.handle)
	s.handle = 0
	s.active = false
}

// startCommand creates the child suspended, attaches it to the Job Object, and
// only then resumes its primary thread. Any failure is fail-closed.
func startCommand(cmd *exec.Cmd, scope *cgroupScope) (*exec.Cmd, error) {
	if scope == nil || scope.handle == 0 {
		return cmd, fmt.Errorf("Windows process isolation unavailable: Job Object could not be created")
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
	if err := cmd.Start(); err != nil {
		return cmd, err
	}

	failClosed := func(err error) (*exec.Cmd, error) {
		_ = windows.TerminateJobObject(scope.handle, 1)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return cmd, err
	}

	process, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false,
		uint32(cmd.Process.Pid),
	)
	if err != nil {
		return failClosed(fmt.Errorf("open suspended process for Job Object assignment: %w", err))
	}
	err = windows.AssignProcessToJobObject(scope.handle, process)
	_ = windows.CloseHandle(process)
	if err != nil {
		return failClosed(fmt.Errorf("assign process to Job Object: %w", err))
	}
	scope.active = true

	if err := resumePrimaryThread(uint32(cmd.Process.Pid)); err != nil {
		return failClosed(fmt.Errorf("resume isolated process: %w", err))
	}
	return cmd, nil
}

func resumePrimaryThread(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("enumerate suspended process thread: %w", err)
	}
	defer windows.CloseHandle(snapshot)

	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	err = windows.Thread32First(snapshot, &entry)
	for err == nil {
		if entry.OwnerProcessID == pid {
			thread, openErr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
			if openErr == nil {
				previous, resumeErr := windows.ResumeThread(thread)
				_ = windows.CloseHandle(thread)
				if resumeErr != nil {
					return resumeErr
				}
				if previous == 0 || previous == ^uint32(0) {
					return fmt.Errorf("primary thread was not in the expected suspended state")
				}
				return nil
			}
		}
		err = windows.Thread32Next(snapshot, &entry)
	}
	return fmt.Errorf("primary thread for process %d not found: %w", pid, err)
}
