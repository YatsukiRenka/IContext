//go:build !windows

package indexer

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func hideTestCommand(command *exec.Cmd) {}

func assertProcessesGone(t *testing.T, pids []int) {
	t.Helper()
	for _, pid := range pids {
		process, _ := os.FindProcess(pid)
		for deadline := time.Now().Add(2 * time.Second); process.Signal(syscall.Signal(0)) == nil && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
		if process.Signal(syscall.Signal(0)) == nil {
			process.Kill()
			t.Fatalf("process %d survived cancellation", pid)
		}
	}
}
