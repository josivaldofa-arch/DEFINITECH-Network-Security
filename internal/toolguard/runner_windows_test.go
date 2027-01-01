//go:build windows

package toolguard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWindowsJobObjectTerminatesDescendantsOnTimeout(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "descendant.pid")
	cmd := exec.Command(os.Args[0], "-test.run=^TestGuardChild$")
	cmd.Env = append(os.Environ(),
		"ARTEX_TEST_GUARD_CHILD=spawn",
		"ARTEX_TEST_CHILD_PID_FILE="+pidFile,
	)

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	res := Run(ctx, Config{MemoryLimitMB: 256, PidsLimit: 8}, cmd)
	if !res.TimedOut {
		t.Fatalf("expected timeout, got %+v", res)
	}

	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("descendant did not start before timeout: %v; result: %+v", err, res)
	}
	var pid uint32
	if _, err := fmt.Sscanf(string(raw), "%d", &pid); err != nil || pid == 0 {
		t.Fatalf("invalid descendant PID %q: %v", raw, err)
	}

	const synchronizeAccess = 0x00100000
	process, err := windows.OpenProcess(synchronizeAccess, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return // The process object was already fully released.
	}
	if err != nil {
		t.Fatalf("open descendant process %d: %v", pid, err)
	}
	defer windows.CloseHandle(process)

	wait, err := windows.WaitForSingleObject(process, 3000)
	if err != nil {
		t.Fatalf("wait for descendant termination: %v", err)
	}
	if wait != windows.WAIT_OBJECT_0 {
		t.Fatalf("descendant %d survived Job Object termination (wait=%d)", pid, wait)
	}
}

func TestWindowsJobObjectCreationFailsClosed(t *testing.T) {
	scope := newCgroupScope(0, 0)
	if scope == nil {
		t.Fatal("expected a Job Object even when resource caps are disabled")
	}
	defer scope.Cleanup()
	if scope.handle == 0 {
		t.Fatal("Job Object handle is invalid")
	}
}

func TestWindowsManagedProcessCloseTerminatesChild(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestGuardChild$")
	cmd.Env = append(os.Environ(), "ARTEX_TEST_GUARD_CHILD=sleep")
	managed, err := StartManagedProcess(cmd)
	if err != nil {
		t.Fatalf("start managed child: %v", err)
	}
	if managed.Command().Process == nil {
		t.Fatal("managed process did not expose its process handle")
	}
	_ = managed.Close() // Forced termination is expected to produce a non-zero exit status.
	if managed.Command().ProcessState == nil || managed.Command().ProcessState.Success() {
		t.Fatal("managed child was not terminated")
	}
}

func TestWindowsJobObjectEnforcesAggregateMemoryLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res := Run(ctx, Config{MemoryLimitMB: 64, PidsLimit: 4}, child("memory-large"))
	if !res.MemoryKilled || res.TimedOut {
		t.Fatalf("expected Job Object memory-limit termination, got %+v", res)
	}
	if res.PeakMemoryBytes == 0 {
		t.Fatalf("expected peak Job Object memory accounting, got %+v", res)
	}
}
