package toolguard

import (
	"fmt"
	"os/exec"
	"runtime"
	"sync"
)

// ManagedProcess keeps the platform process scope alive for a long-running
// child such as an MCP stdio server. On Windows the scope is a Job Object.
type ManagedProcess struct {
	cmd      *exec.Cmd
	scope    *cgroupScope
	waitOnce sync.Once
	waitErr  error
}

// StartManagedProcess starts a child through the same platform isolation path
// used by one-shot commands. On Windows, the child is assigned to a Job Object
// before its primary thread is resumed.
func StartManagedProcess(cmd *exec.Cmd) (*ManagedProcess, error) {
	scope := newCgroupScope(0, 0)
	if runtime.GOOS == "windows" && scope == nil {
		return nil, fmt.Errorf("Windows process isolation unavailable: Job Object could not be created")
	}
	started, err := startCommand(cmd, scope)
	if err != nil {
		if scope != nil {
			scope.Cleanup()
		}
		return nil, err
	}
	return &ManagedProcess{cmd: started, scope: scope}, nil
}

// Command returns the started command for access to its standard pipes and PID.
func (p *ManagedProcess) Command() *exec.Cmd {
	if p == nil {
		return nil
	}
	return p.cmd
}

// Kill terminates the managed process and, when available, its entire process tree.
func (p *ManagedProcess) Kill() error {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return nil
	}
	if p.scope != nil && p.scope.active {
		p.scope.Kill()
		return nil
	}
	return p.cmd.Process.Kill()
}

// Wait reaps the direct child and releases its process scope exactly once.
func (p *ManagedProcess) Wait() error {
	if p == nil || p.cmd == nil {
		return nil
	}
	p.waitOnce.Do(func() {
		p.waitErr = p.cmd.Wait()
		if p.scope != nil {
			p.scope.Cleanup()
		}
	})
	return p.waitErr
}

// Close terminates the process tree and waits for the direct child to exit.
func (p *ManagedProcess) Close() error {
	if p == nil {
		return nil
	}
	_ = p.Kill()
	return p.Wait()
}
