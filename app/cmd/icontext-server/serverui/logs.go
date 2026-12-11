package serverui

import (
	"path/filepath"

	"icontext/internal/applog"
)

func (service *Service) Logs() LogView {
	lines, err := applog.Tail(service.logPath, filepath.Join(filepath.Dir(service.logPath), "frp.log"))
	view := LogView{Lines: make([]string, 0, len(lines))}
	for _, line := range lines {
		view.Lines = append(view.Lines, service.redact(line))
	}
	if err != nil {
		view.Error = service.redact(err.Error())
	}
	return view
}
