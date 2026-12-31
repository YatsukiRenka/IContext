package main

import "icontext/internal/metrics"

func (service *ClientService) Dashboard(value string) metrics.Dashboard {
	dashboard, err := service.options.core.Dashboard(value)
	if err == nil {
		return dashboard
	}
	if dashboard.Errors == nil {
		dashboard.Errors = make(map[string]string)
	}
	dashboard.Errors["dashboard"] = redact(err.Error(), service.options.core.Settings())
	return dashboard
}
