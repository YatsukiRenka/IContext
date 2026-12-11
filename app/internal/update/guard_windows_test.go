package update

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallGuardExcludesStartupUntilReleased(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "client.exe")
	release, err := AcquireInstallGuard(executable)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, path := range []string{executable, strings.ToUpper(executable)} {
		otherRelease, err := AcquireInstallGuard(path)
		if otherRelease != nil {
			otherRelease()
		}
		if !errors.Is(err, ErrInstallActive) {
			t.Fatalf("active installation admitted another startup: %v", err)
		}
	}
	release()
	release()
	otherRelease, err := AcquireInstallGuard(executable)
	if err != nil {
		t.Fatalf("released installation still blocks startup: %v", err)
	}
	otherRelease()
}
