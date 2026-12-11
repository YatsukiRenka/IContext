package serverui

import "path/filepath"

func (service *Service) OpenDataFolder() Result {
	if err := service.desktop.OpenDirectory(filepath.Dir(filepath.Dir(service.logPath))); err != nil {
		return service.failure("open_data", err)
	}
	return Result{OK: true}
}
