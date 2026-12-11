package serverui

import "icontext/internal/metrics"

func (service *Service) Dashboard(value string) metrics.Dashboard {
	dashboard, err := service.core.Dashboard(value)
	if err == nil {
		return dashboard
	}
	if dashboard.Errors == nil {
		dashboard.Errors = make(map[string]string)
	}
	dashboard.Errors["dashboard"] = service.redact(err.Error())
	return dashboard
}
