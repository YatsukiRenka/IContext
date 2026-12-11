package serverui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"icontext/internal/metrics"
)

func TestBoundDashboardCallsCoreForEachRange(t *testing.T) {
	service, core, _, _ := testService(t)
	for _, value := range []string{"1h", "6h", "24h", "7d"} {
		core.dashboard = metrics.Dashboard{Range: value, KPI: metrics.KPI{Chunks: 42, ClientsOnline: 2}, Errors: map[string]string{"series.insert_rate": "fake partial failure"}}
		got := service.Dashboard(value)
		if core.dashboardRange != value || !reflect.DeepEqual(got, core.dashboard) {
			t.Fatalf("range %s was not delegated: %+v", value, got)
		}
	}
}

func TestBoundDashboardReportsCoreErrorWithoutLosingPartialData(t *testing.T) {
	service, core, _, _ := testService(t)
	core.dashboard = metrics.Dashboard{KPI: metrics.KPI{ClientsOnline: 2}, Errors: map[string]string{"kpi.chunks": "fake query failure"}}
	core.dashboardErr = errors.New("fake-token fake-password Prometheus unavailable")
	got := service.Dashboard("1h")
	if got.KPI.ClientsOnline != 2 || got.Errors["kpi.chunks"] != "fake query failure" || !strings.Contains(got.Errors["dashboard"], "Prometheus unavailable") {
		t.Fatalf("dashboard failure or partial data missing: %+v", got)
	}
	for _, secret := range []string{"fake-token", "fake-password"} {
		if strings.Contains(got.Errors["dashboard"], secret) {
			t.Fatal("dashboard error exposed a secret")
		}
	}
	core.dashboard, core.dashboardErr = metrics.Dashboard{}, metrics.ErrInvalidRange
	if got := service.Dashboard("invalid"); got.Errors["dashboard"] != metrics.ErrInvalidRange.Error() {
		t.Fatal("invalid range error was hidden")
	}
}
