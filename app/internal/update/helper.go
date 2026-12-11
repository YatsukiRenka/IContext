package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"icontext/internal/appinfo"
)

const (
	HelperReadyTimeout  = 15 * time.Second
	ClientHealthTimeout = 60 * time.Second
)

type HelperOptions struct {
	Executable string
	Staging    string
	Backup     string
	ReadyFile  string
	HealthFile string
	DataDir    string
	Token      string
	BuildID    string
	Size       int64
	SHA256     string
	ParentPID  int
	Minimized  bool
}

type RunningProcess interface {
	Alive() bool
	Stop() error
}

type HelperOperations interface {
	WaitForParent(context.Context, int) error
	Move(string, string) error
	Remove(string) error
	Start(string, []string) (RunningProcess, error)
	WaitForHealth(context.Context, string, string, RunningProcess, time.Duration) error
}

func RunHelper(ctx context.Context, options HelperOptions, operations HelperOperations) error {
	if operations == nil {
		return errors.New("update: helper operations are required")
	}
	if err := validateHelperOptions(options); err != nil {
		return err
	}
	files := Files(options.Executable)
	if err := prepareReplacement(options, files.Candidate); err != nil {
		return err
	}
	if err := WriteSignal(options.ReadyFile, options.Token); err != nil {
		return fmt.Errorf("update: confirm helper startup: %w", err)
	}
	if err := operations.WaitForParent(ctx, options.ParentPID); err != nil {
		return err
	}
	if value, err := ReadSignal(options.ReadyFile); err != nil || value != options.Token+":install" {
		return errors.New("update: parent did not authorize installation")
	}
	backedUp, err := replaceClient(options, operations)
	if err != nil {
		if backedUp {
			return rollbackUpdate(operations, options, nil, err)
		}
		return restartPrevious(options, operations, err)
	}
	return verifyReplacement(ctx, options, operations)
}

func prepareReplacement(options HelperOptions, candidate string) error {
	manifest := Manifest{BuildID: options.BuildID, Size: options.Size, SHA256: options.SHA256}
	if err := VerifyFile(options.Staging, manifest); err != nil {
		return fmt.Errorf("update: verify helper executable: %w", err)
	}
	// The helper runs from Staging, which Windows locks until it exits.
	// Copy once before acknowledgement so the replacement can be renamed freely.
	if err := copyExecutable(options.Staging, candidate); err != nil {
		return fmt.Errorf("update: prepare replacement: %w", err)
	}
	return VerifyFile(candidate, manifest)
}

func copyExecutable(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, io.LimitReader(input, MaxSize+1))
	return errors.Join(copyErr, output.Sync(), output.Close())
}

func replaceClient(options HelperOptions, operations HelperOperations) (bool, error) {
	if err := operations.Remove(options.Backup); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("update: clear previous backup: %w", err)
	}
	if err := operations.Move(options.Executable, options.Backup); err != nil {
		return false, fmt.Errorf("update: preserve current executable: %w", err)
	}
	if err := operations.Move(Files(options.Executable).Candidate, options.Executable); err != nil {
		return true, fmt.Errorf("update: install replacement: %w", err)
	}
	return true, nil
}

func verifyReplacement(ctx context.Context, options HelperOptions, operations HelperOperations) error {
	removeSignals(options, operations)
	process, err := operations.Start(options.Executable, updatedArguments(options))
	if err != nil {
		return rollbackUpdate(operations, options, nil, err)
	}
	err = operations.WaitForHealth(ctx, options.HealthFile, options.Token, process, ClientHealthTimeout)
	if err == nil && !process.Alive() {
		err = errors.New("new client exited after health signal")
	}
	if err != nil {
		return rollbackUpdate(operations, options, process, err)
	}
	if err := operations.Remove(options.Backup); err != nil {
		return fmt.Errorf("update: client is healthy but backup cleanup failed: %w", err)
	}
	removeSignals(options, operations)
	return nil
}

func updatedArguments(options HelperOptions) []string {
	args := []string{"-updated-build=" + options.BuildID, "-update-health=" + options.HealthFile, "-update-token=" + options.Token}
	return appendClientArguments(args, options)
}

func failedArguments(options HelperOptions, reason error) []string {
	args := []string{"-failed-update=" + options.BuildID, "-update-failure=" + reason.Error()}
	return appendClientArguments(args, options)
}

func appendClientArguments(args []string, options HelperOptions) []string {
	if options.Minimized {
		args = append(args, "-minimized")
	}
	if options.DataDir != "" {
		args = append(args, "-data="+options.DataDir)
	}
	return args
}

func restartPrevious(options HelperOptions, operations HelperOperations, cause error) error {
	removeSignals(options, operations)
	_, err := operations.Start(options.Executable, failedArguments(options, cause))
	return wrapRestartError(err, cause)
}

func rollbackUpdate(operations HelperOperations, options HelperOptions, process RunningProcess, cause error) error {
	if process != nil {
		if err := process.Stop(); err != nil {
			return fmt.Errorf("update: cannot stop failed client; backup retained: %w", err)
		}
	}
	if err := operations.Remove(options.Executable); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("update: cannot remove failed client; backup retained: %w", err)
	}
	if err := operations.Move(options.Backup, options.Executable); err != nil {
		return fmt.Errorf("update: cannot restore backup after %v: %w", cause, err)
	}
	removeSignals(options, operations)
	_, err := operations.Start(options.Executable, failedArguments(options, cause))
	return wrapRestartError(err, cause)
}

func wrapRestartError(err, cause error) error {
	if err == nil {
		return nil
	}
	return errors.Join(fmt.Errorf("update: cannot restart previous client: %w", err), cause)
}

func removeSignals(options HelperOptions, operations HelperOperations) {
	_ = operations.Remove(options.HealthFile)
	_ = operations.Remove(options.ReadyFile)
}

func validateHelperOptions(options HelperOptions) error {
	if !appinfo.IsValidBuildID(options.BuildID) || !ValidManifest(Manifest{BuildID: options.BuildID, Size: options.Size, SHA256: options.SHA256}) {
		return errors.New("update: helper manifest is invalid")
	}
	if options.ParentPID <= 0 || options.Token == "" {
		return errors.New("update: helper parent and startup token are required")
	}
	if !filepath.IsAbs(options.Executable) {
		return errors.New("update: helper executable path must be absolute")
	}
	files := Files(options.Executable)
	if options.Staging != files.Staging || options.Backup != files.Backup || options.ReadyFile != files.Ready || options.HealthFile != files.Health {
		return errors.New("update: helper paths must match installation paths")
	}
	return nil
}

func (options HelperOptions) Arguments() []string {
	return []string{"-update-helper", "-helper-executable=" + options.Executable, "-helper-stage=" + options.Staging,
		"-helper-backup=" + options.Backup, "-helper-ready=" + options.ReadyFile, "-helper-health=" + options.HealthFile,
		"-helper-data=" + options.DataDir, "-helper-token=" + options.Token, "-helper-build=" + options.BuildID,
		"-helper-size=" + strconv.FormatInt(options.Size, 10), "-helper-sha256=" + options.SHA256,
		"-helper-parent=" + strconv.Itoa(options.ParentPID), "-helper-minimized=" + strconv.FormatBool(options.Minimized)}
}
