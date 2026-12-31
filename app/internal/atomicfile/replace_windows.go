//go:build windows

package atomicfile

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

var replaceBackoffs = []time.Duration{
	5 * time.Millisecond,
	10 * time.Millisecond,
	20 * time.Millisecond,
	40 * time.Millisecond,
	80 * time.Millisecond,
	160 * time.Millisecond,
}

func replaceFile(src, dst string) error {
	err := os.Rename(src, dst)
	for _, delay := range replaceBackoffs {
		if !isTransientReplaceError(err, dst) {
			return err
		}
		time.Sleep(delay)
		err = os.Rename(src, dst)
	}
	return err
}

func isTransientReplaceError(err error, dst string) bool {
	if err == nil {
		return false
	}
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return false
	}
	info, statErr := os.Stat(dst)
	return statErr != nil || !info.IsDir()
}
