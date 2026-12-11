package clientapp

import (
	"errors"
	"path/filepath"

	"icontext/internal/config"
)

func (app *App) RememberFolder(path string) error {
	if path != "" && !filepath.IsAbs(path) {
		return errors.New("clientapp: folder path must be absolute")
	}
	if path != "" {
		path = filepath.Clean(path)
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.settings.LastFolder == path {
		return nil
	}
	next := config.CloneClient(app.settings)
	next.LastFolder = path
	if err := config.SaveClient(app.dataDir, next, app.options.Protector); err != nil {
		return err
	}
	app.settings = next
	return nil
}
