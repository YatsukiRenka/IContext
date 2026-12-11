package serverui

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"icontext/internal/gui"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type fakeTray struct {
	mu     sync.Mutex
	states []gui.State
	texts  []string
}

func (tray *fakeTray) SetState(state gui.State, text string) error {
	tray.mu.Lock()
	defer tray.mu.Unlock()
	tray.states = append(tray.states, state)
	tray.texts = append(tray.texts, text)
	return nil
}

func TestLifecycleStartsCoreAndStopsMonitorAndCore(t *testing.T) {
	service, core, _, _ := testService(t)
	core.status.Running = false
	service.tray = &fakeTray{}
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := service.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if core.starts != 1 || core.stops != 1 || core.startCtx.Err() == nil {
		t.Fatal("lifecycle did not own core and monitor context")
	}
	select {
	case <-service.monitorDone:
	default:
		t.Fatal("monitor still running after shutdown")
	}
}

func TestLifecycleKeepsSettingsAvailableAfterGatewayStartFailure(t *testing.T) {
	service, core, _, _ := testService(t)
	core.status.Running, core.startErr = false, fakeError
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal("gateway failure aborted the settings window")
	}
	view := service.Status()
	if view.State != "offline" || view.Error == "" || view.Services[3].LastError == "" || service.Settings().GatewayPort == 0 {
		t.Fatal("offline settings recovery unavailable")
	}
	if err := service.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
}

func TestTrayUpdatesWithoutFrontendPollingAndSuppressesDuplicates(t *testing.T) {
	service, core, _, _ := testService(t)
	tray := &fakeTray{}
	service.tray = tray
	core.status = healthyStatus()
	previous := service.publishState("")
	service.publishState(previous)
	core.status.Health.TEI.Healthy = false
	previous = service.publishState(previous)
	core.status.Running = false
	service.publishState(previous)
	if !reflect.DeepEqual(tray.states, []gui.State{gui.OK, gui.Degraded, gui.Offline}) {
		t.Fatalf("tray state sequence: %v", tray.states)
	}
	for _, text := range tray.texts {
		if len(text) <= len("IContext") {
			t.Fatal("tray tooltip lacks status text")
		}
	}
}

func TestEveryBoundMethodReturnsPlainStruct(t *testing.T) {
	service, _, _, _ := testService(t)
	serviceType := reflect.TypeOf(service)
	lifecycle := map[string]bool{"ServiceStartup": true, "ServiceShutdown": true}
	count := 0
	for index := range serviceType.NumMethod() {
		method := serviceType.Method(index)
		if lifecycle[method.Name] {
			continue
		}
		if method.Type.NumOut() != 1 || method.Type.Out(0).Kind() != reflect.Struct {
			t.Errorf("%s must return one plain JSON struct", method.Name)
		}
		count++
	}
	if count != 13 {
		t.Fatalf("unexpected binding surface: %d methods", count)
	}
}
