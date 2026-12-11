package clientapp

import (
	"errors"
	"reflect"
	"sort"

	"icontext/internal/config"
)

func (app *App) updateRunning(previous, next config.Client) error {
	run := app.run
	run.lifecycle.Lock()
	defer run.lifecycle.Unlock()
	if err := app.applyChanges(run, previous, next); err != nil {
		persistErr := config.SaveClient(app.dataDir, previous, app.options.Protector)
		return errors.Join(err, persistErr, app.applyChanges(run, next, previous))
	}
	app.settings = next
	app.events.Print("client settings saved")
	return nil
}

func (app *App) applyChanges(run *runtime, previous, next config.Client) error {
	if next.ServerID == "" {
		return nil
	}
	if previous.Relay != next.Relay || previous.VisitorPort != next.VisitorPort {
		if err := run.relay.UpdateConfig(next.Relay, next.VisitorPort); err != nil {
			return err
		}
	}
	if pathSettingsChanged(previous, next) {
		run.manager.UpdateCandidates(app.candidates(run, next))
		run.notify()
	}
	for _, name := range changedListeners(previous, next) {
		run.stopForwarder(name)
		if err := app.startForwarder(run, name, next.Listeners[name]); err != nil {
			return err
		}
	}
	return nil
}

func pathSettingsChanged(previous, next config.Client) bool {
	return previous.Relay != next.Relay || previous.VisitorPort != next.VisitorPort || previous.DiscoveryPort != next.DiscoveryPort || !reflect.DeepEqual(previous.ManualLANAddresses, next.ManualLANAddresses)
}

func changedListeners(previous, next config.Client) []string {
	names := make(map[string]bool)
	for name := range previous.Listeners {
		names[name] = true
	}
	for name := range next.Listeners {
		names[name] = true
	}
	changed := []string{}
	for name := range names {
		if previous.Listeners[name] != next.Listeners[name] {
			changed = append(changed, name)
		}
	}
	sort.Strings(changed)
	return changed
}

func (run *runtime) stopForwarder(name string) {
	local := run.forwarders[name]
	if local == nil {
		return
	}
	local.listener.Close()
	local.forwarder.Close()
	<-local.done
	delete(run.forwarders, name)
}
