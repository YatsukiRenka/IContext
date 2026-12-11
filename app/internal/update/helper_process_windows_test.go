package update

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"icontext/internal/atomicfile"
)

const updateFixtureEnvironment = "ICONTEXT_UPDATE_TEST_PROCESS"

type fixtureProcessReport struct {
	PID                            int
	Build, Reason, DataDir, Marker string
	Minimized                      bool
}

func TestMain(main *testing.M) {
	if os.Getenv(updateFixtureEnvironment) == "1" {
		os.Exit(runUpdateFixture())
	}
	os.Exit(main.Run())
}

func runUpdateFixture() int {
	args := os.Args[1:]
	if containsArgument(args, "-update-helper") {
		options, err := ParseHelperOptions(args)
		if err == nil {
			var release func()
			release, err = AcquireInstallGuard(options.Executable)
			if err == nil {
				defer release()
				err = RunHelper(context.Background(), options, fixtureHealthOperations{NewPlatformHelperOperations()})
			}
		}
		if err != nil {
			_ = atomicfile.Write(filepath.Join(os.Getenv("ICONTEXT_UPDATE_TEST_REPORTS"), "helper-error"), []byte(err.Error()))
			return 11
		}
		return 0
	}
	if containsArgument(args, "-fixture-parent") {
		for {
			time.Sleep(time.Hour)
		}
	}
	role, build := "new", argumentValue(args, "-updated-build")
	if build == "" {
		role, build = "restored", argumentValue(args, "-failed-update")
	}
	if build == "" {
		return 12
	}
	self, _ := os.Executable()
	data, _ := os.ReadFile(self)
	marker := string(data[max(0, len(data)-12):])
	report := fixtureProcessReport{PID: os.Getpid(), Build: build, Reason: argumentValue(args, "-update-failure"),
		DataDir: argumentValue(args, "-data"), Minimized: containsArgument(args, "-minimized"), Marker: marker}
	encoded, _ := json.Marshal(report)
	if err := atomicfile.Write(filepath.Join(os.Getenv("ICONTEXT_UPDATE_TEST_REPORTS"), role+".json"), encoded); err != nil {
		return 13
	}
	if role == "new" && os.Getenv("ICONTEXT_UPDATE_TEST_MODE") == "crash" {
		return 42
	}
	if role == "new" && os.Getenv("ICONTEXT_UPDATE_TEST_MODE") != "timeout" {
		if err := WriteSignal(argumentValue(args, "-update-health"), argumentValue(args, "-update-token")); err != nil {
			return 14
		}
	}
	for {
		time.Sleep(time.Hour)
	}
}

func containsArgument(args []string, wanted string) bool {
	for _, value := range args {
		if value == wanted {
			return true
		}
	}
	return false
}

func argumentValue(args []string, name string) string {
	for _, value := range args {
		if found, ok := strings.CutPrefix(value, name+"="); ok {
			return found
		}
	}
	return ""
}

type fixtureHealthOperations struct{ HelperOperations }

func (operations fixtureHealthOperations) WaitForHealth(ctx context.Context, path, token string, process RunningProcess, timeout time.Duration) error {
	if timeout != ClientHealthTimeout {
		return errors.New("production health budget is not 60 seconds")
	}
	return operations.HelperOperations.WaitForHealth(ctx, path, token, process, 600*time.Millisecond)
}

func TestHelperProcessSwapsAndRollsBackRealGUIExecutables(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binaryData, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	makeFixtureGUISubsystem(t, binaryData)
	for _, mode := range []string{"success", "crash", "timeout"} {
		t.Run(mode, func(t *testing.T) { testHelperProcess(t, binaryData, mode) })
	}
}

func makeFixtureGUISubsystem(t *testing.T, data []byte) {
	t.Helper()
	if len(data) < 0x40 {
		t.Fatal("test binary has no DOS header")
	}
	peOffset := int(binary.LittleEndian.Uint32(data[0x3c:]))
	subsystem := peOffset + 4 + 20 + 68
	if subsystem+2 > len(data) || string(data[peOffset:peOffset+4]) != "PE\x00\x00" {
		t.Fatal("test binary has no PE header")
	}
	// Fixtures use the same GUI subsystem as release clients, with no console.
	binary.LittleEndian.PutUint16(data[subsystem:], 2)
}

func testHelperProcess(t *testing.T, binaryData []byte, mode string) {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "portable client")
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(updateFixtureEnvironment, "1")
	t.Setenv("ICONTEXT_UPDATE_TEST_MODE", mode)
	t.Setenv("ICONTEXT_UPDATE_TEST_REPORTS", directory)
	files := Files(filepath.Join(directory, "icontext-client.exe"))
	oldData := append(append([]byte{}, binaryData...), []byte("ICONTEXT-OLD")...)
	newData := append(append([]byte{}, binaryData...), []byte("ICONTEXT-NEW")...)
	for path, data := range map[string][]byte{files.Executable: oldData, files.Staging: newData} {
		if err := os.WriteFile(path, data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	manifest := testManifest(newData, "20261208.052101")
	operations := NewPlatformHelperOperations()
	parent, err := operations.Start(files.Executable, []string{"-fixture-parent"})
	if err != nil {
		t.Fatal(err)
	}
	parentProcess := parent.(*windowsProcess)
	options := HelperOptions{Executable: files.Executable, Staging: files.Staging, Backup: files.Backup,
		ReadyFile: files.Ready, HealthFile: files.Health, Token: "fake-process-health-token", BuildID: manifest.BuildID,
		Size: manifest.Size, SHA256: manifest.SHA256, ParentPID: parentProcess.process.Pid, Minimized: mode == "crash", DataDir: filepath.Join(directory, "custom data")}
	helper, err := operations.Start(files.Staging, options.Arguments())
	if err != nil {
		_ = parent.Stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { stopFixtureProcesses(directory); _ = helper.Stop(); _ = parent.Stop() })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := WaitSignal(ctx, files.Ready, options.Token, HelperReadyTimeout); err != nil {
		t.Fatal(err)
	}
	if release, err := AcquireInstallGuard(options.Executable); !errors.Is(err, ErrInstallActive) {
		if release != nil {
			release()
		}
		t.Fatalf("ordinary startup could enter active installation: %v", err)
	}
	if !parent.Alive() {
		t.Fatal("parent exited before helper confirmation")
	}
	oldManifest := testManifest(oldData, "20261208.052100")
	if err := VerifyFile(files.Executable, oldManifest); err != nil {
		t.Fatalf("helper changed live executable: %v", err)
	}
	if _, err := os.Stat(files.Backup); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("helper swapped before parent exit")
	}
	if err := WriteSignal(files.Ready, options.Token+":install"); err != nil {
		t.Fatal(err)
	}
	if err := parent.Stop(); err != nil {
		t.Fatal(err)
	}
	waitFixtureProcessExit(t, helper, directory)
	verifyFixtureResult(t, directory, options, manifest, oldManifest, mode)
}

func verifyFixtureResult(t *testing.T, directory string, options HelperOptions, manifest, oldManifest Manifest, mode string) {
	t.Helper()
	role, expected, marker := "new", manifest, "ICONTEXT-NEW"
	if mode != "success" {
		role, expected, marker = "restored", oldManifest, "ICONTEXT-OLD"
	}
	report := readFixtureReport(t, filepath.Join(directory, role+".json"))
	if report.Build != options.BuildID || report.Minimized != options.Minimized || report.DataDir != options.DataDir || report.Marker != marker {
		t.Fatalf("restart lost identity or visibility: %+v", report)
	}
	if mode != "success" && report.Reason == "" {
		t.Fatal("rollback did not preserve failure reason")
	}
	if mode == "timeout" && !strings.Contains(report.Reason, "deadline exceeded") {
		t.Fatalf("timeout reason = %q", report.Reason)
	}
	if err := VerifyFile(options.Executable, expected); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(options.Backup); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup remains after %s: %v", mode, err)
	}
	if mode != "success" {
		failed := readFixtureReport(t, filepath.Join(directory, "new.json"))
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := NewPlatformHelperOperations().WaitForParent(ctx, failed.PID); err != nil {
			t.Fatalf("failed new client still alive: %v", err)
		}
	}
	if err := CleanupLeftovers(options.Executable); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{options.Staging, Files(options.Executable).Candidate, options.ReadyFile, options.HealthFile} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("startup cleanup left %s: %v", path, err)
		}
	}
}

func waitFixtureProcessExit(t *testing.T, process RunningProcess, directory string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for process.Alive() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if process.Alive() {
		t.Fatal("update helper did not exit")
	}
	if data, err := os.ReadFile(filepath.Join(directory, "helper-error")); err == nil {
		t.Fatalf("helper failed: %s", data)
	}
}

func readFixtureReport(t *testing.T, path string) fixtureProcessReport {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		var report fixtureProcessReport
		if err == nil && json.Unmarshal(data, &report) == nil {
			return report
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("client report missing: %s", path)
	return fixtureProcessReport{}
}

func stopFixtureProcesses(directory string) {
	for _, role := range []string{"new", "restored"} {
		data, err := os.ReadFile(filepath.Join(directory, role+".json"))
		var report fixtureProcessReport
		if err != nil || json.Unmarshal(data, &report) != nil || report.PID <= 0 {
			continue
		}
		process, err := os.FindProcess(report.PID)
		if err != nil {
			continue
		}
		_ = process.Kill()
		_ = process.Release()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = NewPlatformHelperOperations().WaitForParent(ctx, report.PID)
		cancel()
	}
}
