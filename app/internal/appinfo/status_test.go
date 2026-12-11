package appinfo

import (
	"encoding/json"
	"testing"
	"time"
)

func TestStatusReturnsAppVersionAndCurrentTime(t *testing.T) {
	for _, name := range []string{"IContext Server", "IContext Client"} {
		before := time.Now()
		encoded, err := NewStatusService(name, Version).Status()
		if err != nil {
			t.Fatal(err)
		}
		var result statusResult
		if err := json.Unmarshal([]byte(encoded), &result); err != nil {
			t.Fatal(err)
		}
		if result.App != name || result.Version != Version {
			t.Fatalf("wrong status identity: %+v", result)
		}
		timestamp, err := time.Parse(time.RFC3339Nano, result.Time)
		if err != nil || timestamp.Before(before) || timestamp.After(time.Now()) {
			t.Fatalf("invalid status timestamp %q: %v", result.Time, err)
		}
	}
}
