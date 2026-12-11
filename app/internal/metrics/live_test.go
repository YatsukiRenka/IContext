package metrics

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestRealPrometheus(t *testing.T) {
	if os.Getenv("ICONTEXT_TEST_PROMETHEUS") != "1" {
		t.Skip("set ICONTEXT_TEST_PROMETHEUS=1 to query loopback Prometheus")
	}
	client, err := NewClient(DefaultBaseURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	value, err := client.Dashboard(ctx, "1h")
	requireDashboard(t, value, err)
	if !value.Sources.Prometheus || value.KPI.Chunks <= 0 || value.KPI.TokensTotal <= 0 {
		t.Fatalf("live metrics missing: chunks=%g tokens_total=%g", value.KPI.Chunks, value.KPI.TokensTotal)
	}
	t.Logf("chunks=%.0f tokens_total=%.0f", value.KPI.Chunks, value.KPI.TokensTotal)
}
