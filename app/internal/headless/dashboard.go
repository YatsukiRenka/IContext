package headless

import (
	"encoding/json"
	"io"

	"icontext/internal/metrics"
)

type dashboardCore interface {
	Dashboard(string) (metrics.Dashboard, error)
}

func writeDashboard(core dashboardCore, value string, output io.Writer) error {
	if value == "" {
		return nil
	}
	dashboard, err := core.Dashboard(value)
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(struct {
		Dashboard metrics.Dashboard `json:"dashboard"`
	}{Dashboard: dashboard})
}
