package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"icontext/internal/atomicfile"
)

func WriteSignal(path, token string) error { return atomicfile.Write(path, []byte(token)) }

func ReadSignal(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4096))
	return string(data), err
}

func WaitSignal(ctx context.Context, path, token string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		value, err := ReadSignal(path)
		if err == nil && value == token {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func CleanupLeftovers(executable string) error {
	files := Files(executable)
	info, err := os.Stat(files.Executable)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("update: inspect current executable before cleanup: %w", err)
	}
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("update: current executable is not a regular file; backup retained")
	}
	if errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(files.Backup, files.Executable); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("update: recover previous executable: %w", err)
		}
	}
	var problems []error
	for _, path := range []string{files.Staging, files.Candidate, files.Ready, files.Health, files.Backup} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}
