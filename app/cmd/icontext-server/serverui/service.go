package serverui

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"sync"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/metrics"
	"icontext/internal/registry"
	"icontext/internal/serverapp"
)

type serverCore interface {
	Start(context.Context) error
	Stop()
	Status() serverapp.Status
	Dashboard(string) (metrics.Dashboard, error)
	Settings() config.Server
	UpdateSettings(config.Server) error
	Clients() []serverapp.Client
	AddClient(string) ([]byte, error)
	SetClientEnabled(string, bool) error
	RemoveClient(string) error
}

type desktopActions interface {
	PairingPath(filename string) (string, error)
	WritePairing(path string, data []byte) error
	AutostartEnabled() (bool, error)
	SetAutostart(bool) error
	AllowLAN(gatewayPort, discoveryPort int) error
	OpenURL(string) error
	OpenDirectory(string) error
}

type Service struct {
	actionsMu    sync.Mutex
	mu           sync.Mutex
	core         serverCore
	desktop      desktopActions
	logger       *log.Logger
	logPath      string
	version      string
	secrets      applog.Redactor
	events       *applog.Recorder
	startupError string
	ctx          context.Context
	cancel       context.CancelFunc
	monitorDone  chan struct{}
	tray         trayState
}

func newService(core serverCore, desktop desktopActions, logger *log.Logger, logPath, version string) *Service {
	service := &Service{core: core, desktop: desktop, logger: logger, logPath: logPath, version: version, ctx: context.Background()}
	service.events = applog.NewRecorder(func(message string) { service.logger.Print(service.redact(message)) })
	if core != nil {
		service.rememberSecrets(core.Settings())
	}
	return service
}

func (service *Service) AddClient(name string) Result {
	service.actionsMu.Lock()
	defer service.actionsMu.Unlock()
	name = strings.TrimSpace(name)
	if err := registry.ValidateName(name); err != nil {
		return Result{Code: "validation", Fields: map[string]string{"name": "name"}}
	}
	for _, client := range service.core.Clients() {
		if strings.EqualFold(client.Name, name) {
			return Result{Code: "validation", Fields: map[string]string{"name": "duplicate"}}
		}
	}
	if !pairingConfigured(service.core.Settings()) {
		return Result{Code: "pairing_settings"}
	}
	path, err := service.desktop.PairingPath(name + ".icontext-pair")
	if err != nil {
		return service.failure("dialog", err)
	}
	if path == "" {
		return Result{Cancelled: true}
	}
	if !strings.HasSuffix(strings.ToLower(path), ".icontext-pair") {
		path += ".icontext-pair"
	}
	return service.exportClient(name, path)
}

func pairingConfigured(settings config.Server) bool {
	return (!settings.Relay.Enabled || settings.Relay.Addr != "" && settings.Relay.Port > 0 && settings.Relay.Token != "" && settings.Relay.SecretKey != "") && settings.Milvus.User != "" && settings.Milvus.Password != ""
}

func (service *Service) exportClient(name, path string) Result {
	data, err := service.core.AddClient(name)
	if err != nil {
		return service.failure("add_client", err)
	}
	if err := service.desktop.WritePairing(path, data); err != nil {
		return service.failure("export", errors.Join(err, service.undoClient(name)))
	}
	service.logger.Print("pairing file exported")
	return Result{OK: true, Filename: filepath.Base(path)}
}

func (service *Service) undoClient(name string) error {
	for _, client := range service.core.Clients() {
		if strings.EqualFold(client.Name, name) {
			return service.core.RemoveClient(client.Fingerprint)
		}
	}
	return errors.New("new client was not found during export rollback")
}

func (service *Service) SetClientEnabled(fingerprint string, enabled bool) Result {
	service.actionsMu.Lock()
	defer service.actionsMu.Unlock()
	if err := service.core.SetClientEnabled(fingerprint, enabled); err != nil {
		return service.failure("client_update", err)
	}
	return Result{OK: true}
}

func (service *Service) RemoveClient(fingerprint string) Result {
	service.actionsMu.Lock()
	defer service.actionsMu.Unlock()
	if err := service.core.RemoveClient(fingerprint); err != nil {
		return service.failure("client_remove", err)
	}
	return Result{OK: true}
}

func (service *Service) AllowLAN() Result {
	service.actionsMu.Lock()
	defer service.actionsMu.Unlock()
	settings := service.core.Settings()
	if err := service.desktop.AllowLAN(settings.GatewayPort, settings.DiscoveryPort); err != nil {
		return service.failure("firewall", err)
	}
	service.logger.Print("private LAN firewall rules updated")
	return Result{OK: true}
}

func (service *Service) OpenGrafana() Result {
	if err := service.desktop.OpenURL("http://127.0.0.1:3000"); err != nil {
		return service.failure("open_grafana", err)
	}
	return Result{OK: true}
}

func (service *Service) OpenLogs() Result {
	if err := service.desktop.OpenDirectory(filepath.Dir(service.logPath)); err != nil {
		return service.failure("open_logs", err)
	}
	return Result{OK: true}
}

func (service *Service) failure(code string, err error) Result {
	message := service.redact(err.Error())
	service.logger.Printf("%s failed: %s", code, message)
	return Result{Code: code, Error: message}
}

func (service *Service) rememberSecrets(settings config.Server) {
	service.secrets.Remember(settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password, settings.PKI.CAKeyPEM, settings.PKI.ServerKeyPEM)
	if apiKey := settings.Embedding.APIKey; apiKey != "" && apiKey != "local-tei" {
		service.secrets.Remember(apiKey)
	}
}

func (service *Service) redact(message string) string {
	return service.secrets.Redact(message)
}
