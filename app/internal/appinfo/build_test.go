package appinfo

import (
	"testing"
	"time"
)

func TestNewerBuildIdentity(t *testing.T) {
	tests := []struct {
		candidate, current string
		newer              bool
	}{
		{"20261208.052101", "20261208.052100", true},
		{"20261208.052100", "20261208.052100", false},
		{"20261208.052059", "20261208.052100", false},
		{"", "20261208.052100", false},
		{"20261208.052100", "", false},
		{"20261308.052100", "20261208.052100", false},
	}
	for _, test := range tests {
		if got := Newer(test.candidate, test.current); got != test.newer {
			t.Errorf("Newer(%q, %q) = %v, want %v", test.candidate, test.current, got, test.newer)
		}
	}
}

func TestDisplayVersion(t *testing.T) {
	previous := BuildID
	defer func() { BuildID = previous }()
	BuildID = ""
	if got := DisplayVersion(); got != Version {
		t.Fatalf("unstamped version = %q", got)
	}
	BuildID = "20261208.052100"
	local := time.Date(2026, 12, 8, 5, 21, 0, 0, time.UTC).Local().Format("2006-01-02 15:04")
	if got, want := DisplayVersion(), "0.1.0 \u00b7 \u6784\u5efa "+local; got != want {
		t.Fatalf("DisplayVersion() = %q, want %q", got, want)
	}
}
