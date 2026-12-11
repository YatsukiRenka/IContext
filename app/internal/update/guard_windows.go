package update

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
)

var ErrInstallActive = errors.New("update: installation is already active")

func AcquireInstallGuard(executable string) (func(), error) {
	path, err := filepath.Abs(executable)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(path))))
	name, err := windows.UTF16PtrFromString(`Local\IContext.Client.Update.` + hex.EncodeToString(digest[:]))
	if err != nil {
		return nil, err
	}
	// Object lifetime excludes ordinary startup until the helper finishes rollback.
	handle, err := windows.CreateEvent(nil, 1, 0, name)
	if err != nil {
		if handle != 0 {
			windows.CloseHandle(handle)
		}
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return nil, ErrInstallActive
		}
		return nil, err
	}
	var once sync.Once
	return func() { once.Do(func() { windows.CloseHandle(handle) }) }, nil
}
