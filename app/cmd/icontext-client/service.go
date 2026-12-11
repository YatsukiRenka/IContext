package main

import (
	"context"
	"sync"
	"time"

	"icontext/internal/appinfo"
	"icontext/internal/applog"
	"icontext/internal/clientapp"
	"icontext/internal/config"
	"icontext/internal/folders"
	"icontext/internal/indexer"
	"icontext/internal/mcpreg"
	"icontext/internal/metrics"
	"icontext/internal/update"
)

type clientCore interface {
	Start(context.Context) error
	Stop()
	Status() clientapp.Status
	Dashboard(string) (metrics.Dashboard, error)
	Settings() config.Client
	SessionChanges() <-chan struct{}
	CheckUpdate(context.Context, string) (update.Manifest, bool, error)
	DownloadUpdate(context.Context, string, update.Manifest, string, update.Progress) error
	RecordUpdateResult(string, string, string) error
	UpdateSettings(config.Client) error
	ImportPairing([]byte) error
	RememberFolder(string) error
}

type mcpManager interface {
	Register(context.Context, config.Client) error
	Remove(context.Context) error
	Check(config.Client) mcpreg.Status
	CheckConnection(context.Context) mcpreg.Status
}

type autostartManager interface {
	Get() (string, error)
	Enable(string) error
	Disable() error
}

type indexManager interface {
	Start(context.Context, []string, bool) error
	CheckAutoRepair(context.Context) error
	SetAutoRepairPaused(bool)
	HoldForUpdate(bool)
	CancelAutoRepair()
	Cancel()
	CancelAll()
	RemoveQueued(string) error
	Close()
	Status() indexer.Status
	LocalCodebases() []indexer.LocalCodebase
}

type folderManager interface {
	Locations(context.Context) (folders.Places, error)
	ListFolder(context.Context, string, bool) (folders.Listing, error)
}

type serviceOptions struct {
	core          clientCore
	indexer       indexManager
	folders       folderManager
	mcp           mcpManager
	migration     migrationSystem
	autostart     autostartManager
	pickPairing   func() ([]byte, error)
	readLogs      func() ([]string, error)
	readIndexLogs func() ([]string, error)
	openData      func() error
	openInstall   func() error
	launchUpdate  func(update.Manifest) error
	canWrite      func(string) error
	log           func(string)
	executable    string
}

type ClientService struct {
	updateRequests    chan bool
	options           serviceOptions
	mu                sync.Mutex
	actions           sync.Mutex
	mcpActions        sync.Mutex
	ctx               context.Context
	cancel            context.CancelFunc
	workers           sync.WaitGroup
	mcp               mcpreg.Status
	migration         MigrationStatus
	lastError         string
	tray              trayController
	events            *applog.Recorder
	serverCodebases   []metrics.Codebase
	codebasesServerID string
	updateMu          sync.Mutex
	updateStatus      UpdateStatus
	updateManifest    update.Manifest
	updateToken       string
	updateHealthFile  string
	updatedBuild      string
	stopIndexOnIdle   bool
}

func newClientService(options serviceOptions) *ClientService {
	if options.canWrite == nil {
		options.canWrite = update.CanWrite
	}
	service := &ClientService{
		updateStatus:   UpdateStatus{State: "latest", CurrentBuild: appinfo.BuildID},
		updateRequests: make(chan bool, 4),
		options:        options, ctx: context.Background(),
		mcp:       mcpreg.Status{State: "checking"},
		migration: MigrationStatus{Conflicts: []PortConflict{}},
	}
	service.events = applog.NewRecorder(func(message string) {
		if service.options.log != nil {
			service.options.log(message)
		}
	})
	if options.core != nil {
		service.updateStatus = UpdateStatus{State: "latest", BuildID: appinfo.BuildID, AutoEnabled: options.core.Settings().AutoUpdate}
	}
	if options.core != nil {
		service.rememberSecrets(options.core.Settings())
	}
	return service
}

func (service *ClientService) start(ctx context.Context) {
	service.ctx, service.cancel = context.WithCancel(ctx)
	service.ensureStarted()
	service.workers.Add(3)
	go service.checkLoop(15*time.Second, service.refreshMigration)
	go service.checkLoop(30*time.Second, service.refreshMCP)
	go service.checkLoop(2*time.Second, service.refreshAutoRepair)
	service.workers.Add(1)
	go service.updateLoop()
}

func (service *ClientService) stop() {
	if service.cancel != nil {
		service.cancel()
	}
	if service.options.indexer != nil {
		service.options.indexer.Close()
	}
	service.workers.Wait()
	service.options.core.Stop()
}

func (service *ClientService) checkLoop(interval time.Duration, refresh func(context.Context)) {
	defer service.workers.Done()
	refresh(service.ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-service.ctx.Done():
			return
		case <-ticker.C:
			refresh(service.ctx)
		}
	}
}

func (service *ClientService) refreshMigration(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	status := inspectMigration(ctx, service.options.migration, service.options.core.Settings())
	service.mu.Lock()
	service.migration = status
	service.mu.Unlock()
}

func (service *ClientService) refreshMCP(parent context.Context) {
	service.mcpActions.Lock()
	defer service.mcpActions.Unlock()
	if parent.Err() == nil {
		service.checkMCP()
	}
}

func (service *ClientService) checkMCP() mcpreg.Status {
	status := service.options.mcp.Check(service.options.core.Settings())
	service.mu.Lock()
	status.LastCheckedAt = service.mcp.LastCheckedAt
	status.ConnectionState, status.LastError = service.mcp.ConnectionState, service.mcp.LastError
	status.Connected = status.State == mcpreg.Registered && service.mcp.Connected
	service.mcp = status
	service.mu.Unlock()
	return status
}

func (service *ClientService) ensureStarted() error {
	var err error
	if !service.options.core.Status().Running {
		err = service.options.core.Start(service.ctx)
	}
	service.mu.Lock()
	service.lastError = ""
	if err != nil {
		service.lastError = err.Error()
	}
	service.mu.Unlock()
	return err
}

func (service *ClientService) note(message string) {
	service.rememberSecrets(service.options.core.Settings())
	service.events.Print(message)
}

func (service *ClientService) rememberSecrets(settings config.Client) {
	service.events.Remember(settings.ClientKeyPEM, settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password)
	if apiKey := settings.Embedding.APIKey; apiKey != "" && apiKey != "local-tei" {
		service.events.Remember(apiKey)
	}
}
