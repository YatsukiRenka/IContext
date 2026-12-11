package serverapp

import (
	"fmt"
	"sync"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/tunnel"
)

func (app *App) rememberSecrets(settings config.Server) {
	app.events.Remember(settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password, settings.PKI.CAKeyPEM, settings.PKI.ServerKeyPEM)
	if apiKey := settings.Embedding.APIKey; apiKey != "" && apiKey != "local-tei" {
		app.events.Remember(apiKey)
	}
}

func updateChecks(events *applog.Recorder) func(string, string, string) {
	return func(name, current, offered string) {
		if current == "" {
			current = "unknown"
		}
		if offered == "" {
			offered = "none"
		}
		events.Print(fmt.Sprintf("update check name=%q current=%q offered=%q", name, current, offered))
	}
}

func clientTransitions(events *applog.Recorder) func(tunnel.ClientSnapshot) {
	var mu sync.Mutex
	previous := make(map[string]tunnel.ClientSnapshot)
	return func(current tunnel.ClientSnapshot) {
		mu.Lock()
		defer mu.Unlock()
		last := previous[current.Fingerprint]
		previous[current.Fingerprint] = current
		message := clientTransition(last, current)
		if message != "" {
			events.Print(message)
		}
	}
}

func clientTransition(previous, current tunnel.ClientSnapshot) string {
	if !previous.Connected && !current.Connected {
		return ""
	}
	if previous.Connected == current.Connected && previous.Path == current.Path && previous.RemoteAddr == current.RemoteAddr {
		return ""
	}
	event := "disconnected"
	if current.Connected {
		event = "connected"
		if previous.Connected {
			event = "path changed"
		}
	}
	return fmt.Sprintf("client %s name=%q path=%s remote=%s", event, current.Name, current.Path, current.RemoteAddr)
}

func (run *runtime) logLAN(listening bool) {
	state, message := "off", "LAN listener off"
	if listening && run.settings.LANEnabled {
		state = run.listener.Addr().String()
		message = "LAN listener on address=" + state
	}
	run.events.Change("lan/listener", state, message)
}

func (run *runtime) logHealth(health Health) {
	run.logHealthCheck("milvus", health.Milvus)
	run.logHealthCheck("TEI", health.TEI)
}

func (run *runtime) logHealthCheck(name string, health HealthCheck) {
	state := fmt.Sprintf("healthy=%t tcp=%t error=%s", health.Healthy, health.TCP, health.LastError)
	run.events.Change("health/"+name, state, "health "+name+" "+state)
}
