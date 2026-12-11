package winutil

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func TestWindowsRunKeyOptIn(t *testing.T) {
	if os.Getenv("ICONTEXT_TEST_REGISTRY") != "1" {
		t.Skip("set ICONTEXT_TEST_REGISTRY=1 to test a temporary HKCU Run value")
	}
	name := fmt.Sprintf("IContext-Test-%d-%d", os.Getpid(), time.Now().UnixNano())
	autostart := newTestAutostart(t, name, WindowsRunKey{})
	if command, err := autostart.Get(); err != nil || command != "" {
		t.Fatalf("temporary value already exists or cannot be read: %q, %v", command, err)
	}
	t.Cleanup(func() {
		if err := autostart.Disable(); err != nil {
			t.Errorf("remove temporary Run value: %v", err)
		}
	})
	if err := autostart.Enable(`C:\IContext-Test\not-installed.exe`); err != nil {
		t.Fatal(err)
	}
	if command, err := autostart.Get(); err != nil || command != `"C:\IContext-Test\not-installed.exe" -minimized` {
		t.Fatalf("temporary command = %q, error = %v", command, err)
	}
	if err := autostart.Disable(); err != nil {
		t.Fatal(err)
	}
	if command, err := autostart.Get(); err != nil || command != "" {
		t.Fatalf("temporary command after delete = %q, error = %v", command, err)
	}
}
