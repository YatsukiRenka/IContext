package update

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"time"

	"golang.org/x/sys/windows"
)

type windowsOperations struct{}
type windowsProcess struct {
	process *os.Process
	done    chan struct{}
}

func NewPlatformHelperOperations() HelperOperations { return windowsOperations{} }

func (windowsOperations) WaitForParent(ctx context.Context, pid int) error {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		result, err := windows.WaitForSingleObject(handle, 0)
		if err != nil {
			return err
		}
		if result == windows.WAIT_OBJECT_0 {
			return nil
		}
	}
}
func (windowsOperations) Move(from, to string) error { return os.Rename(from, to) }
func (windowsOperations) Remove(path string) error   { return os.Remove(path) }
func (windowsOperations) Start(executable string, args []string) (RunningProcess, error) {
	// No HideWindow: SW_HIDE in STARTUPINFO overrides the client's first ShowWindow,
	// so a restarted client would stay hidden. Both binaries are GUI subsystem, so
	// no console appears; visibility comes from the -minimized flag alone.
	command := exec.Command(executable, args...)
	if err := command.Start(); err != nil {
		return nil, err
	}
	process := &windowsProcess{process: command.Process, done: make(chan struct{})}
	go func() { _ = command.Wait(); close(process.done) }()
	return process, nil
}
func (ops windowsOperations) WaitForHealth(ctx context.Context, path, token string, process RunningProcess, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		value, err := ReadSignal(path)
		if err == nil && value == token {
			return nil
		}
		if !process.Alive() {
			return errors.New("process exited before startup signal")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
func (process *windowsProcess) Alive() bool {
	select {
	case <-process.done:
		return false
	default:
		return true
	}
}
func (process *windowsProcess) Stop() error {
	if !process.Alive() {
		return nil
	}
	err := process.process.Kill()
	if err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	<-process.done
	return nil
}
