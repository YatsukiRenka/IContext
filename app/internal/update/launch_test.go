package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type launchOperations struct {
	*fakeInstallOperations
	executable string
	timeout    time.Duration
}

func (operations *launchOperations) Start(executable string, args []string) (RunningProcess, error) {
	operations.executable = executable
	return operations.fakeInstallOperations.Start(executable, args)
}

func (operations *launchOperations) WaitForHealth(ctx context.Context, path, token string, process RunningProcess, timeout time.Duration) error {
	operations.timeout = timeout
	return operations.fakeInstallOperations.WaitForHealth(ctx, path, token, process, timeout)
}

func TestLaunchStartsDownloadedHelperAndAuthorizesOnlyAfterConfirmation(t *testing.T) {
	options, _ := helperFixture(t)
	manifest := Manifest{BuildID: options.BuildID, Size: options.Size, SHA256: options.SHA256}
	operations := &launchOperations{fakeInstallOperations: &fakeInstallOperations{}}
	if err := LaunchHelper(t.Context(), options.Executable, manifest, true, filepath.Join(filepath.Dir(options.Executable), "custom data"), operations); err != nil {
		t.Fatal(err)
	}
	if operations.executable != options.Staging || operations.timeout != 15*time.Second {
		t.Fatalf("helper executable=%q timeout=%s", operations.executable, operations.timeout)
	}
	started, err := ParseHelperOptions(operations.starts[0])
	if err != nil || started.BuildID != manifest.BuildID || !started.Minimized || started.DataDir == "" {
		t.Fatalf("helper arguments = %+v %v", started, err)
	}
	if value, err := ReadSignal(options.ReadyFile); err != nil || value != started.Token+":install" {
		t.Fatalf("parent authorization = %q %v", value, err)
	}
	assertFile(t, options.Executable, "old-client")
}

func TestHelperStartupTimeoutLeavesOldClientAndStopsHelper(t *testing.T) {
	options, _ := helperFixture(t)
	manifest := Manifest{BuildID: options.BuildID, Size: options.Size, SHA256: options.SHA256}
	operations := &launchOperations{fakeInstallOperations: &fakeInstallOperations{healthErr: context.DeadlineExceeded}}
	if err := LaunchHelper(t.Context(), options.Executable, manifest, false, "", operations); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("startup timeout = %v", err)
	}
	if operations.processes[0].Alive() {
		t.Fatal("unconfirmed helper remains alive")
	}
	assertFile(t, options.Executable, "old-client")
	if _, err := os.Stat(options.ReadyFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("timed-out helper was authorized")
	}
}

func TestHelperNeverSwapsWithoutParentAuthorization(t *testing.T) {
	options, _ := helperFixture(t)
	operations := &fakeInstallOperations{}
	if err := RunHelper(t.Context(), options, operations); err == nil {
		t.Fatal("unconfirmed update installed after parent exit")
	}
	assertFile(t, options.Executable, "old-client")
	if len(operations.moves) != 0 || len(operations.starts) != 0 {
		t.Fatal("unconfirmed helper changed installation")
	}
}
