package serverapp

import (
	"strings"
	"testing"

	"icontext/internal/applog"
)

func TestEveryUpdateCheckLogsClientCurrentAndOfferedBuild(t *testing.T) {
	var lines []string
	log := updateChecks(applog.NewRecorder(func(line string) { lines = append(lines, line) }))
	log("work laptop", "20261208.052100", "20261208.052101")
	log("work laptop", "20261208.052100", "20261208.052101")
	log("old laptop", "", "")
	if len(lines) != 3 {
		t.Fatalf("checks were deduplicated: %v", lines)
	}
	for _, field := range []string{`name="work laptop"`, `current="20261208.052100"`, `offered="20261208.052101"`} {
		if !strings.Contains(lines[0], field) {
			t.Fatalf("log lacks %s: %s", field, lines[0])
		}
	}
	if !strings.Contains(lines[2], `current="unknown" offered="none"`) {
		t.Fatalf("unknown build log = %q", lines[2])
	}
}
