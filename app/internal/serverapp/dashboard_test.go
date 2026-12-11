package serverapp_test

import (
	"strings"
	"testing"

	"icontext/internal/serverapp"
)

func TestDashboardRejectsNonLoopbackPrometheus(t *testing.T) {
	app, err := serverapp.Open(t.TempDir(), serverapp.Options{Protector: &protector{}})
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.Targets["prometheus"] = "192.0.2.1:9090"
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Dashboard("1h"); err == nil || !strings.Contains(err.Error(), "loopback IP address and port") {
		t.Fatalf("nonloopback Prometheus was not rejected before dialing: %v", err)
	}
}
