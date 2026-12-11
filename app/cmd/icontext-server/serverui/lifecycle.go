package serverui

import (
	"context"
	"fmt"
	"time"

	"icontext/internal/gui"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type trayState interface {
	SetState(gui.State, string) error
}

func (service *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	service.actionsMu.Lock()
	defer service.actionsMu.Unlock()
	service.ctx, service.cancel = context.WithCancel(ctx)
	service.monitorDone = make(chan struct{})
	service.events.Change("app", "started", "server GUI started")
	if err := service.ensureStarted(); err != nil {
		service.failure("gateway_start", err)
	}
	go service.monitor(service.ctx, service.monitorDone)
	return nil
}

func (service *Service) ServiceShutdown() error {
	service.actionsMu.Lock()
	defer service.actionsMu.Unlock()
	if service.cancel != nil {
		service.cancel()
		<-service.monitorDone
		service.cancel = nil
	}
	service.core.Stop()
	service.events.Change("app", "stopped", "server GUI stopped")
	return nil
}

func (service *Service) ensureStarted() error {
	var err error
	if !service.core.Status().Running {
		err = service.core.Start(service.ctx)
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	service.startupError = ""
	if err != nil {
		service.startupError = err.Error()
	}
	return err
}

func (service *Service) monitor(ctx context.Context, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	previous := ""
	for {
		previous = service.publishState(previous)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (service *Service) publishState(previous string) string {
	status := service.core.Status()
	state := overallState(status)
	summary := fmt.Sprintf("state=%s gateway=%t milvus=%t embedding=%t relay=%t", state, status.Running, status.Health.Milvus.Healthy, status.Health.TEI.Healthy, status.Relay.LoggedIn)
	if summary == previous {
		return previous
	}
	if service.tray != nil {
		text := map[gui.State]string{gui.OK: "\u8fd0\u884c\u4e2d", gui.Degraded: "\u90e8\u5206\u5f02\u5e38", gui.Offline: "\u5df2\u505c\u6b62"}
		if err := service.tray.SetState(state, "IContext \u670d\u52a1\u7aef - "+text[state]); err != nil {
			service.failure("tray", err)
		}
	}
	return summary
}
