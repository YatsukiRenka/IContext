package indexer

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func hideTestCommand(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

func processAlive(pid int) bool {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)
	state, err := windows.WaitForSingleObject(handle, 0)
	return err == nil && state == uint32(windows.WAIT_TIMEOUT)
}

func assertProcessesGone(t *testing.T, pids []int) {
	t.Helper()
	for _, pid := range pids {
		for deadline := time.Now().Add(2 * time.Second); processAlive(pid) && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
		if processAlive(pid) {
			t.Fatalf("process %d survived job termination", pid)
		}
	}
}

func TestJobKillsTreeWhenOwnerExits(t *testing.T) {
	fixture := newFixture(t, "unused")
	command := fixtureCommand(nil, "", fixture.snapshot, fixture.path)
	command.Env = append(command.Env, helperFlag+"=owner")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("owner failed: %v (%s)", err, output)
	}
	pids := fakePIDs(fixture.snapshot)
	if len(pids) != 2 {
		t.Fatal("owner never created process tree")
	}
	assertProcessesGone(t, pids)
}

func TestSnapshotReadSharesWriterHandle(t *testing.T) {
	fixture := newFixture(t, "unused")
	writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{Status: "indexed", Chunks: 3})
	name, _ := windows.UTF16PtrFromString(fixture.snapshot)
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	file := os.NewFile(uintptr(handle), fixture.snapshot)
	defer file.Close()
	if rows := fixture.indexer.LocalCodebases(); len(rows) != 1 || rows[0].Chunks != 3 {
		t.Fatal("cannot read snapshot held by writer")
	}
}
