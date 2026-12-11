package clientapp

import (
	"errors"
	"path/filepath"
	"slices"

	"icontext/internal/config"
	"icontext/internal/folders"
)

// UpdateIndexState merges one outcome into the latest settings so concurrent
// picker and settings saves cannot overwrite another job's history.
func (app *App) UpdateIndexState(path string, completion *config.IndexCompletion, incomplete bool) error {
	if !filepath.IsAbs(path) {
		return errors.New("clientapp: index path must be absolute")
	}
	path = filepath.Clean(path)
	app.mu.Lock()
	defer app.mu.Unlock()
	next := config.CloneClient(app.settings)
	key := folders.Key(path)
	next.IncompleteIndexes = slices.DeleteFunc(next.IncompleteIndexes, func(value string) bool { return folders.Key(value) == key })
	next.CompletedIndexes = slices.DeleteFunc(next.CompletedIndexes, func(value config.IndexCompletion) bool { return folders.Key(value.Path) == key })
	if incomplete {
		next.IncompleteIndexes = append(next.IncompleteIndexes, path)
	}
	if completion != nil && !incomplete {
		value := *completion
		value.Path = path
		next.CompletedIndexes = append(next.CompletedIndexes, value)
		next.AutoRepairFailures = slices.DeleteFunc(next.AutoRepairFailures, func(value config.AutoRepairFailure) bool { return folders.Key(value.Path) == key })
	}
	if err := config.SaveClient(app.dataDir, next, app.options.Protector); err != nil {
		return err
	}
	app.settings = next
	return nil
}

func (app *App) UpdateAutoRepairFailure(failure config.AutoRepairFailure) error {
	if !filepath.IsAbs(failure.Path) {
		return errors.New("clientapp: index path must be absolute")
	}
	failure.Path = filepath.Clean(failure.Path)
	app.mu.Lock()
	defer app.mu.Unlock()
	next := config.CloneClient(app.settings)
	key := folders.Key(failure.Path)
	next.AutoRepairFailures = slices.DeleteFunc(next.AutoRepairFailures, func(value config.AutoRepairFailure) bool { return folders.Key(value.Path) == key })
	next.AutoRepairFailures = append(next.AutoRepairFailures, failure)
	next.CompletedIndexes = slices.DeleteFunc(next.CompletedIndexes, func(value config.IndexCompletion) bool { return folders.Key(value.Path) == key })
	next.IncompleteIndexes = slices.DeleteFunc(next.IncompleteIndexes, func(value string) bool { return folders.Key(value) == key })
	next.IncompleteIndexes = append(next.IncompleteIndexes, failure.Path)
	if err := config.SaveClient(app.dataDir, next, app.options.Protector); err != nil {
		return err
	}
	app.settings = next
	return nil
}
