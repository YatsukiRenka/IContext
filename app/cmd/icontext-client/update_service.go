package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"icontext/internal/appinfo"
	"icontext/internal/indexer"
	"icontext/internal/pathsel"
	"icontext/internal/update"
)

type UpdateStatus struct {
	State            string `json:"state"`
	BuildID          string `json:"build_id"`
	CurrentBuild     string `json:"current_build"`
	Percent          int    `json:"percent"`
	AutoEnabled      bool   `json:"auto_enabled"`
	InstallRequested bool   `json:"install_requested"`
	Error            string `json:"error"`
	FailedBuild      string `json:"failed_build"`
	UpdatedBuild     string `json:"updated_build"`
}

const updateCheckInterval = 15 * time.Minute

func (service *ClientService) updateLoop() {
	defer service.workers.Done()
	checks := time.NewTicker(updateCheckInterval)
	defer checks.Stop()
	idle := time.NewTicker(time.Second)
	defer idle.Stop()
	_ = service.checkUpdate(service.ctx)
	for {
		select {
		case <-service.ctx.Done():
			return
		case <-service.options.core.SessionChanges():
			_ = service.checkUpdate(service.ctx)
		case check := <-service.updateRequests:
			if check {
				_ = service.checkUpdate(service.ctx)
			}
			service.installWhenIdle()
		case <-checks.C:
			_ = service.checkUpdate(service.ctx)
		case <-idle.C:
			service.installWhenIdle()
		}
	}
}

func (service *ClientService) Update() UpdateStatus {
	settings := service.options.core.Settings()
	service.mu.Lock()
	status := service.updateStatus
	service.mu.Unlock()
	status.CurrentBuild, status.AutoEnabled = appinfo.BuildID, settings.AutoUpdate
	if status.FailedBuild == "" {
		status.FailedBuild = settings.FailedUpdateBuild
	}
	status.UpdatedBuild = settings.UpdatedBuildID
	return status
}

func (service *ClientService) checkUpdate(parent context.Context) error {
	if !appinfo.IsValidBuildID(appinfo.BuildID) || service.options.core == nil || parent.Err() != nil {
		return nil
	}
	if service.options.core.Status().Connection.Path == pathsel.PathOffline {
		return nil
	}
	service.updateMu.Lock()
	defer service.updateMu.Unlock()
	if service.updateInstalling() {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	manifest, offered, err := service.options.core.CheckUpdate(ctx, appinfo.BuildID)
	cancel()
	if update.IsUnsupported(err) || parent.Err() != nil {
		return nil
	}
	if err != nil {
		service.checkUpdateFailed(err)
		return err
	}
	state := service.Update()
	if state.FailedBuild != "" && !appinfo.Newer(manifest.BuildID, state.FailedBuild) {
		service.showFailedBuild(state.FailedBuild)
		return nil
	}
	if !offered || !appinfo.Newer(manifest.BuildID, appinfo.BuildID) {
		service.setUpdate(UpdateStatus{State: "latest"})
		return nil
	}
	if state.State == "ready" && manifest == service.updateManifest {
		return nil
	}
	service.updateManifest = manifest
	if err := service.options.canWrite(filepath.Dir(service.options.executable)); err != nil {
		service.setUpdate(UpdateStatus{State: "unwritable", BuildID: manifest.BuildID, Error: err.Error()})
		return nil
	}
	service.setUpdate(UpdateStatus{State: "downloading", BuildID: manifest.BuildID})
	stage := update.Files(service.options.executable).Staging
	downloadCtx, cancelDownload := context.WithTimeout(parent, update.DownloadTimeout)
	defer cancelDownload()
	err = service.options.core.DownloadUpdate(downloadCtx, appinfo.BuildID, manifest, stage, func(percent int) {
		service.mu.Lock()
		service.updateStatus.Percent = percent
		service.mu.Unlock()
	})
	if err != nil {
		service.checkUpdateFailed(err)
		return err
	}
	service.setUpdate(UpdateStatus{State: "ready", BuildID: manifest.BuildID, Percent: 100})
	return nil
}

func (service *ClientService) checkUpdateFailed(err error) {
	state := service.Update()
	if state.State == "ready" {
		return
	}
	service.setUpdate(UpdateStatus{State: "failed", BuildID: service.updateManifest.BuildID, Error: err.Error()})
}

func (service *ClientService) showFailedBuild(build string) {
	reason := service.options.core.Settings().FailedUpdateError
	if reason == "" {
		reason = "\u6b64\u6784\u5efa\u5b89\u88c5\u5931\u8d25\uff0c\u7b49\u5f85\u66f4\u65b0\u7248\u672c"
	}
	service.setUpdate(UpdateStatus{State: "failed", BuildID: build, FailedBuild: build, Error: reason})
}

func (service *ClientService) setUpdate(status UpdateStatus) {
	settings := service.options.core.Settings()
	status.CurrentBuild, status.AutoEnabled = appinfo.BuildID, settings.AutoUpdate
	status.Error = redact(status.Error, settings)
	if service.options.indexer != nil && (status.State == "ready" || status.State == "installing") {
		service.options.indexer.HoldForUpdate(true)
	}
	service.mu.Lock()
	previous := service.updateStatus
	service.updateStatus = status
	service.mu.Unlock()
	if previous.State != status.State || previous.BuildID != status.BuildID || previous.Error != status.Error {
		service.note(fmt.Sprintf("update state=%s current=%s offered=%s error=%q", status.State, status.CurrentBuild, status.BuildID, status.Error))
	}
	service.syncUpdateRepairHold()
}

func (service *ClientService) syncUpdateRepairHold() {
	if service.options.indexer != nil {
		service.options.indexer.HoldForUpdate(service.autoRepairHeld())
	}
}

func (service *ClientService) CheckUpdate() ActionResult {
	if appinfo.IsValidBuildID(appinfo.BuildID) {
		select {
		case service.updateRequests <- true:
		default:
		}
	}
	return ActionResult{OK: true}
}

func (service *ClientService) RequestUpdateInstall() ActionResult {
	service.actions.Lock()
	if !appinfo.IsValidBuildID(appinfo.BuildID) || service.Update().State != "ready" {
		service.actions.Unlock()
		return service.actionResult(errors.New("update: update is not ready"))
	}
	service.mu.Lock()
	service.updateStatus.InstallRequested = true
	service.mu.Unlock()
	service.actions.Unlock()
	select {
	case service.updateRequests <- false:
	default:
	}
	return ActionResult{OK: true}
}

func (service *ClientService) OpenInstallFolder() ActionResult {
	return service.actionResult(service.options.openInstall())
}

// The frontend calls this only after React has mounted and read service status.
// Listener readiness is local; the server can be offline during startup.
func (service *ClientService) ReadyForUpdate() ActionResult {
	reclaim, result := service.acknowledgeUpdateHealth()
	if reclaim != nil {
		reclaim()
	}
	return result
}

func (service *ClientService) acknowledgeUpdateHealth() (func(), ActionResult) {
	service.actions.Lock()
	defer service.actions.Unlock()
	if service.updateHealthFile == "" || service.updateToken == "" {
		return nil, ActionResult{OK: true}
	}
	if !appinfo.IsValidBuildID(appinfo.BuildID) || service.updatedBuild != appinfo.BuildID {
		return nil, service.actionResult(errors.New("update: updated build identity is invalid"))
	}
	status := service.options.core.Status()
	if !status.Running {
		return nil, service.actionResult(errors.New("update: client services are not ready"))
	}
	for name, listener := range service.options.core.Settings().Listeners {
		if listener.Enabled && !status.Listeners[name].Listening {
			return nil, service.actionResult(errors.New("update: local listeners are not ready"))
		}
	}
	if err := service.options.core.RecordUpdateResult("", "", service.updatedBuild); err != nil {
		return nil, service.actionResult(err)
	}
	if err := update.WriteSignal(service.updateHealthFile, service.updateToken); err != nil {
		return nil, service.actionResult(err)
	}
	service.mu.Lock()
	service.updateHealthFile, service.updateToken = "", ""
	service.mu.Unlock()
	service.syncUpdateRepairHold()
	return service.options.reclaimHiddenProbe, ActionResult{OK: true}
}

func (service *ClientService) DismissUpdatedBuild() ActionResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	settings := service.options.core.Settings()
	return service.actionResult(service.options.core.RecordUpdateResult(settings.FailedUpdateBuild, settings.FailedUpdateError, ""))
}

func (service *ClientService) installWhenIdle() {
	service.updateMu.Lock()
	defer service.updateMu.Unlock()
	service.actions.Lock()
	defer service.actions.Unlock()
	state := service.Update()
	if !appinfo.Newer(state.BuildID, appinfo.BuildID) || state.State != "ready" || (!state.AutoEnabled && !state.InstallRequested) {
		return
	}
	if service.ctx.Err() != nil || service.options.launchUpdate == nil {
		return
	}
	if service.options.indexer != nil {
		status := service.options.indexer.Status()
		if status.State == indexer.Starting || status.State == indexer.Indexing || len(status.Queue) > len(status.AutoRepairQueue) {
			return
		}
	}
	service.mu.Lock()
	service.stopIndexOnIdle = true
	service.mu.Unlock()
	service.setUpdate(UpdateStatus{State: "installing", BuildID: state.BuildID, Percent: 100})
	stage := update.Files(service.options.executable).Staging
	if err := update.VerifyFile(stage, service.updateManifest); err != nil {
		service.failUpdate(state.BuildID, err)
		return
	}
	if err := service.options.launchUpdate(service.updateManifest); err != nil {
		service.failUpdate(state.BuildID, err)
	}
}

func (service *ClientService) failUpdate(build string, reason error) {
	err := service.options.core.RecordUpdateResult(build, reason.Error(), "")
	service.mu.Lock()
	service.stopIndexOnIdle = false
	service.mu.Unlock()
	service.setUpdate(UpdateStatus{State: "failed", BuildID: build, FailedBuild: build, Error: errors.Join(reason, err).Error()})
}

func (service *ClientService) updateInstalling() bool {
	service.mu.Lock()
	defer service.mu.Unlock()
	return service.stopIndexOnIdle
}

func (service *ClientService) autoRepairHeld() bool {
	service.mu.Lock()
	defer service.mu.Unlock()
	return service.stopIndexOnIdle || service.updateStatus.State == "ready" || service.updateHealthFile != ""
}
