//go:build windows

package toolguard

import (
	"os"
	"os/exec"
)

func setProcessGroup(_ *exec.Cmd) {}

func killProcessGroup(p *os.Process) {
	_ = p.Kill()
}

func killProcessIDs(_ []int) {}
