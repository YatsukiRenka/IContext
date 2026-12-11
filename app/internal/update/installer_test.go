package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeInstallProcess struct{ alive bool }

func (process *fakeInstallProcess) Alive() bool { return process.alive }
func (process *fakeInstallProcess) Stop() error { process.alive = false; return nil }

type fakeInstallOperations struct {
	parentErr, healthErr, startErr error
	moves                          []string
	starts                         [][]string
	processes                      []*fakeInstallProcess
	parentReady                    string
	parentToken                    string
}

func (operations *fakeInstallOperations) WaitForParent(context.Context, int) error {
	if operations.parentReady != "" {
		if err := WriteSignal(operations.parentReady, operations.parentToken+":install"); err != nil {
			return err
		}
	}
	return operations.parentErr
}
func (operations *fakeInstallOperations) Move(from, to string) error {
	operations.moves = append(operations.moves, filepath.Base(from)+"->"+filepath.Base(to))
	return os.Rename(from, to)
}
func (operations *fakeInstallOperations) Remove(path string) error { return os.Remove(path) }
func (operations *fakeInstallOperations) Start(_ string, args []string) (RunningProcess, error) {
	operations.starts = append(operations.starts, append([]string(nil), args...))
	if operations.startErr != nil && len(operations.starts) == 1 {
		return nil, operations.startErr
	}
	process := &fakeInstallProcess{alive: true}
	operations.processes = append(operations.processes, process)
	return process, nil
}
func (operations *fakeInstallOperations) WaitForHealth(_ context.Context, path, token string, process RunningProcess, _ time.Duration) error {
	if operations.healthErr != nil {
		return operations.healthErr
	}
	if err := WriteSignal(path, token); err != nil {
		return err
	}
	return nil
}

func TestRunHelperSwapsOnlyAfterParentAndKeepsHealthyBuild(t *testing.T) {
	options, oldContents := helperFixture(t)
	operations := &fakeInstallOperations{parentReady: options.ReadyFile, parentToken: options.Token}
	if err := RunHelper(context.Background(), options, operations); err != nil {
		t.Fatal(err)
	}
	assertFile(t, options.Executable, "new-client")
	if _, err := os.Stat(options.Backup); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup remains: %v", err)
	}
	if oldContents == "" || len(operations.starts) != 1 || operations.starts[0][0] != "-updated-build="+options.BuildID {
		t.Fatalf("new client args = %v", operations.starts)
	}
}

func TestRunHelperRollsBackOnHealthFailure(t *testing.T) {
	options, _ := helperFixture(t)
	operations := &fakeInstallOperations{healthErr: errors.New("health timeout"), parentReady: options.ReadyFile, parentToken: options.Token}
	if err := RunHelper(context.Background(), options, operations); err != nil {
		t.Fatalf("successful rollback returned error: %v", err)
	}
	assertFile(t, options.Executable, "old-client")
	if len(operations.starts) != 2 || operations.starts[1][0] != "-failed-update="+options.BuildID {
		t.Fatalf("rollback launch args = %v", operations.starts)
	}
	if operations.processes[0].alive {
		t.Fatal("failed update process remains alive")
	}
}

func TestRunHelperRestoresOldBuildWhenNewClientFailsToStart(t *testing.T) {
	options, _ := helperFixture(t)
	operations := &fakeInstallOperations{startErr: errors.New("first start fails"), parentReady: options.ReadyFile, parentToken: options.Token}
	err := RunHelper(context.Background(), options, operations)
	if err != nil {
		t.Fatalf("successful rollback returned error: %v", err)
	}
	assertFile(t, options.Executable, "old-client")
}

func TestCleanupLeftoversRecoversMissingExecutableAndRemovesStaging(t *testing.T) {
	directory := t.TempDir()
	executable := filepath.Join(directory, "client.exe")
	backup, staging := executable+".update-backup.exe", executable+".update-staging.exe"
	ready, health := executable+".update-helper-ready", executable+".update-health"
	for path, data := range map[string]string{backup: "old-client", staging: "partial", ready: "token", health: "token"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := CleanupLeftovers(executable); err != nil {
		t.Fatal(err)
	}
	assertFile(t, executable, "old-client")
	for _, path := range []string{backup, staging, ready, health} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("leftover %s: %v", filepath.Base(path), err)
		}
	}
}

func TestValidateHelperRejectsPathsOutsideInstallDirectory(t *testing.T) {
	options, _ := helperFixture(t)
	options.Staging = filepath.Join(t.TempDir(), "outside.exe")
	if err := validateHelperOptions(options); err == nil {
		t.Fatal("external staging file accepted")
	}
}

func TestCleanupRetainsBackupWhenCurrentExecutableIsNotAFile(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "client.exe")
	if err := os.Mkdir(executable, 0700); err != nil {
		t.Fatal(err)
	}
	backup := Files(executable).Backup
	if err := os.WriteFile(backup, []byte("last-good-client"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := CleanupLeftovers(executable); err == nil {
		t.Fatal("cleanup trusted an invalid current executable")
	}
	assertFile(t, backup, "last-good-client")
}

func helperFixture(t *testing.T) (HelperOptions, string) {
	t.Helper()
	directory := t.TempDir()
	executable := filepath.Join(directory, "client.exe")
	staging := executable + ".update-staging.exe"
	if err := os.WriteFile(executable, []byte("old-client"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staging, []byte("new-client"), 0700); err != nil {
		t.Fatal(err)
	}
	options := HelperOptions{Executable: executable, Staging: staging, Backup: executable + ".update-backup.exe", ReadyFile: executable + ".update-helper-ready", HealthFile: executable + ".update-health", Token: "fake-startup-token", BuildID: "20261208.010203", ParentPID: 1234}
	manifest := testManifest([]byte("new-client"), options.BuildID)
	options.Size, options.SHA256 = manifest.Size, manifest.SHA256
	return options, "old-client"
}

func assertFile(t *testing.T, path, expected string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != expected {
		t.Fatalf("%s = %q, %v; want %q", filepath.Base(path), data, err, expected)
	}
}
