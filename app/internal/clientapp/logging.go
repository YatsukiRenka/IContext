package clientapp

import (
	"fmt"
	"net"
	"strconv"
	"sync"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/pathsel"
)

func (app *App) rememberSecrets(settings config.Client) {
	app.events.Remember(settings.ClientKeyPEM, settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password)
	if settings.Embedding.APIKey != "" && settings.Embedding.APIKey != "local-tei" {
		app.events.Remember(settings.Embedding.APIKey)
	}
}

func pathTransitions(events *applog.Recorder) func(pathsel.Status) {
	var mu sync.Mutex
	lastAddress := ""
	return func(status pathsel.Status) {
		mu.Lock()
		defer mu.Unlock()
		if status.Address != "" {
			lastAddress = status.Address
		}
		message := fmt.Sprintf("path %s address=%q", status.Path, lastAddress)
		events.Change("path", status.Path+" "+status.Address, message)
		errorMessage := ""
		if status.LastError != "" {
			errorMessage = "connection error: " + status.LastError
		}
		events.Change("path/error", status.LastError, errorMessage)
	}
}

func (run *runtime) logListener(name string, status ListenerStatus) {
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(status.Port))
	state := fmt.Sprintf("enabled=%t listening=%t address=%s error=%s", status.Enabled, status.Listening, address, status.LastError)
	run.events.Change("listener/"+name, state, "listener "+name+" "+state)
}
