package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"icontext/internal/clientapp"
	"icontext/internal/metrics"
	"icontext/internal/pathsel"
)

func TestBoundDashboardCallsCoreForEachRange(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	for _, value := range []string{"1h", "6h", "24h", "7d"} {
		core.dashboard = metrics.Dashboard{Range: value, KPI: metrics.KPI{Chunks: 42, ClientsOnline: -1}, Errors: map[string]string{"series.insert_rate": "fake partial failure"}}
		got := service.Dashboard(value)
		if core.dashboardRange != value || !reflect.DeepEqual(got, core.dashboard) {
			t.Fatalf("range %s was not delegated: %+v", value, got)
		}
	}
}

func TestBoundDashboardReportsCoreErrorsWithoutMockData(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	for _, failure := range []error{pathsel.ErrOffline, clientapp.ErrPrometheusTarget, metrics.ErrInvalidRange} {
		core.dashboard, core.dashboardErr = metrics.Dashboard{}, failure
		got := service.Dashboard("1h")
		if got.Errors["dashboard"] != failure.Error() || got.Sources.Prometheus || got.KPI.Chunks != 0 {
			t.Fatalf("failure was hidden: %+v", got)
		}
	}
	core.dashboardErr = errors.New("fake-password dashboard unavailable")
	got := service.Dashboard("1h")
	if !strings.Contains(got.Errors["dashboard"], "dashboard unavailable") {
		t.Fatal("dashboard error detail was lost")
	}
	assertNoSecrets(t, got, core.settings)
}

func TestBoundStatusReturnsRTTHistorySnapshot(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	core.status.RTTSamplesMS = []float64{1.25, 2.5, 3.75}
	status := service.Status()
	if !reflect.DeepEqual(status.RTTSamplesMS, core.status.RTTSamplesMS) || status.Version == "" {
		t.Fatalf("RTT history or version missing: %+v", status)
	}
	status.RTTSamplesMS[0] = 999
	if core.status.RTTSamplesMS[0] != 1.25 {
		t.Fatal("bound status exposed mutable core history")
	}
}

func TestOpenDataFolderUsesInjectedAction(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	called := false
	service.options.openData = func() error { called = true; return nil }
	if result := service.OpenDataFolder(); !result.OK || !called {
		t.Fatal("open data action was not delegated")
	}
	service.options.openData = func() error { return errors.New("fake-password folder unavailable") }
	result := service.OpenDataFolder()
	if result.OK || result.Error == "" {
		t.Fatal("folder failure was hidden")
	}
	assertNoSecrets(t, result, core.settings)
}
