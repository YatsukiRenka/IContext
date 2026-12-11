package headless

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"icontext/internal/metrics"
)

type fakeDashboardCore struct {
	value string
	err   error
}

func (core *fakeDashboardCore) Dashboard(value string) (metrics.Dashboard, error) {
	core.value = value
	return metrics.Dashboard{Range: value, KPI: metrics.KPI{Chunks: 42}}, core.err
}

func TestHeadlessDashboardSnapshotUsesCore(t *testing.T) {
	core := &fakeDashboardCore{}
	var output bytes.Buffer
	if err := writeDashboard(core, "", &output); err != nil || core.value != "" || output.Len() != 0 {
		t.Fatal("dashboard ran without an explicit flag")
	}
	if err := writeDashboard(core, "1h", &output); err != nil {
		t.Fatal(err)
	}
	var got struct{ Dashboard metrics.Dashboard }
	if err := json.Unmarshal(output.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if core.value != "1h" || got.Dashboard.Range != "1h" || got.Dashboard.KPI.Chunks != 42 {
		t.Fatal("snapshot did not use core dashboard data")
	}
	core.err = errors.New("fake unavailable metrics")
	output.Reset()
	if err := writeDashboard(core, "6h", &output); !errors.Is(err, core.err) || output.Len() != 0 {
		t.Fatal("snapshot failure was hidden")
	}
}

func TestHeadlessDashboardFlagValidatesRange(t *testing.T) {
	for _, value := range []string{"1h", "6h", "24h", "7d"} {
		options, err := parseServer([]string{"-headless", "-dashboard=" + value}, &bytes.Buffer{})
		if err != nil || options.dashboardRange != value {
			t.Fatalf("dashboard flag rejected %s: %v", value, err)
		}
	}
	if _, err := parseServer([]string{"-headless", "-dashboard=invalid"}, &bytes.Buffer{}); !errors.Is(err, metrics.ErrInvalidRange) {
		t.Fatal("invalid dashboard range was accepted")
	}
}
