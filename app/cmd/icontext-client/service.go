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
	CodebaseInventory(context.Context) ([]metrics.Codebase, error)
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
	core               clientCore
	indexer            indexManager
	folders            folderManager
	mcp                mcpManager
	migration          migrationSystem
	autostart          autostartManager
	pickPairing        func() ([]byte, error)
	readLogs           func() ([]string, error)
	readIndexLogs      func() ([]string, error)
	openData           func() error
	openInstall        func() error
	launchUpdate       func(update.Manifest) error
	reclaimHiddenProbe func()
	canWrite           func(string) error
	log                func(string)
	executable         string
	now                func() time.Time
}

type ClientService struct {
	updateRequests     chan bool
	migrationWake      chan struct{}
	options            serviceOptions
	mu                 sync.Mutex
	actions            sync.Mutex
	mcpActions         sync.Mutex
	migrationMu        sync.Mutex
	ctx                context.Context
	cancel             context.CancelFunc
	workers            sync.WaitGroup
	mcp                mcpreg.Status
	migration          MigrationStatus
	migrationCheckedAt time.Time
	migrationRunning   bool
	migrationForce     bool
	lastError          string
	tray               trayController
	events             *applog.Recorder
	updateMu           sync.Mutex
	updateStatus       UpdateStatus
	updateManifest     update.Manifest
	updateToken        string
	updateHealthFile   string
	updatedBuild       string
	stopIndexOnIdle    bool
}

func newClientService(options serviceOptions) *ClientService {
	if options.canWrite == nil {
		options.canWrite = update.CanWrite
	}
	if options.now == nil {
		options.now = time.Now
	}
	service := &ClientService{
		updateStatus:   UpdateStatus{State: "latest", CurrentBuild: appinfo.BuildID},
		updateRequests: make(chan bool, 4),
		migrationWake:  make(chan struct{}, 1),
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
	service.mu.Lock()
	service.migrationRunning = true
	service.migrationForce = true
	service.mu.Unlock()
	service.workers.Add(4)
	go service.migrationLoop()
	go service.checkLoop(30*time.Second, service.refreshMCP)
	go service.checkLoop(2*time.Second, service.refreshAutoRepair)
	go service.updateLoop()
	service.requestMigrationRefresh(true)
}

func (service *ClientService) stop() {
	service.mu.Lock()
	service.migrationRunning = false
	service.mu.Unlock()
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

func (service *ClientService) now() time.Time {
	if service.options.now != nil {
		return service.options.now()
	}
	return time.Now()
}

func (service *ClientService) migrationStaleLocked(now time.Time) bool {
	if !service.migration.Checked || service.migrationCheckedAt.IsZero() {
		return true
	}
	return !now.Before(service.migrationCheckedAt.Add(migrationCooldown(service.migration)))
}

func (service *ClientService) requestMigrationRefresh(force bool) {
	service.mu.Lock()
	if !service.migrationRunning {
		service.mu.Unlock()
		return
	}
	if force {
		service.migrationForce = true
	} else if !service.migrationStaleLocked(service.now()) {
		service.mu.Unlock()
		return
	}
	select {
	case service.migrationWake <- struct{}{}:
	default:
	}
	service.mu.Unlock()
}

func (service *ClientService) migrationLoop() {
	defer service.workers.Done()
	for {
		select {
		case <-service.ctx.Done():
			return
		case <-service.migrationWake:
			service.runQueuedMigration(service.ctx)
		}
	}
}

func (service *ClientService) runQueuedMigration(parent context.Context) {
	service.migrationMu.Lock()
	defer service.migrationMu.Unlock()
	if parent.Err() != nil {
		return
	}
	service.mu.Lock()
	forced := service.migrationForce
	service.migrationForce = false
	shouldRun := forced || service.migrationStaleLocked(service.now())
	service.mu.Unlock()
	if !shouldRun {
		return
	}
	service.inspectMigrationLocked(parent, 0)
}

func (service *ClientService) refreshMigration(parent context.Context) {
	service.migrationMu.Lock()
	defer service.migrationMu.Unlock()
	service.mu.Lock()
	service.migrationForce = false
	service.mu.Unlock()
	service.inspectMigrationLocked(parent, 0)
}

func (service *ClientService) diagnoseBindFailure(parent context.Context, err error, bindErr *clientapp.ListenerBindError) error {
	service.migrationMu.Lock()
	defer service.migrationMu.Unlock()
	service.mu.Lock()
	service.migrationForce = false
	service.mu.Unlock()
	owners := service.inspectMigrationLocked(parent, bindErr.Port)
	return annotateBindError(err, bindErr, owners)
}

// Caller must hold migrationMu and must not hold service.mu.
func (service *ClientService) inspectMigrationLocked(parent context.Context, extraPort int) []portOwner {
	ctx, cancel := context.WithTimeout(parent, migrationInspectTimeout)
	defer cancel()
	status, owners := inspectMigrationAttempt(ctx, service.options.migration, service.options.core.Settings(), extraPort)
	if parent.Err() != nil {
		return nil
	}
	service.mu.Lock()
	service.migration = status
	service.migrationCheckedAt = service.now()
	service.mu.Unlock()
	return owners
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
