package clientapp

import (
	"sync"
	"time"

	"icontext/internal/pathsel"
)

func (app *App) SessionChanges() <-chan struct{} { return app.sessionChanges }

func (app *App) observeSessions(log func(pathsel.Status)) func(pathsel.Status) {
	var mu sync.Mutex
	var last time.Time
	return func(status pathsel.Status) {
		log(status)
		mu.Lock()
		defer mu.Unlock()
		if status.Path == pathsel.PathOffline || status.ChangedAt.Equal(last) {
			return
		}
		last = status.ChangedAt
		select {
		case app.sessionChanges <- struct{}{}:
		default:
		}
	}
}
