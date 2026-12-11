package main

import (
	"context"
	"errors"

	"icontext/internal/config"
	"icontext/internal/indexer"
	"icontext/internal/pathsel"
)

var errIndexUnavailable = errors.New("\u7d22\u5f15\u670d\u52a1\u6682\u4e0d\u53ef\u7528\uff0c\u8bf7\u91cd\u542f\u5ba2\u6237\u7aef\u540e\u91cd\u8bd5\u3002")

func (service *ClientService) refreshAutoRepair(parent context.Context) {
	service.actions.Lock()
	defer service.actions.Unlock()
	if service.autoRepairHeld() {
		return
	}
	service.checkAutoRepair(parent)
}

func (service *ClientService) checkAutoRepair(parent context.Context) error {
	if service.options.indexer == nil || parent.Err() != nil {
		return nil
	}
	err := service.options.indexer.CheckAutoRepair(parent)
	message, logLine := "", ""
	if err != nil {
		message = err.Error()
		logLine = "Automatic index repair check failed: " + message
	}
	service.rememberSecrets(service.options.core.Settings())
	service.events.Change("auto-repair/check", message, logLine)
	return err
}

func (service *ClientService) SetAutoRepairPaused(paused bool) ActionResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	if service.options.indexer == nil {
		return service.actionResult(errIndexUnavailable)
	}
	service.options.indexer.SetAutoRepairPaused(paused)
	return service.actionResult(service.checkAutoRepair(service.ctx))
}

func (service *ClientService) CancelAutoRepair() ActionResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	if service.options.indexer == nil {
		return service.actionResult(errIndexUnavailable)
	}
	service.options.indexer.CancelAutoRepair()
	return ActionResult{OK: true}
}

func (service *ClientService) StartIndex(paths []string, force bool) ActionResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	if service.updateInstalling() {
		return service.actionResult(errors.New("update: client is restarting to install an update"))
	}
	if service.options.indexer == nil {
		return service.actionResult(errIndexUnavailable)
	}
	err := service.options.indexer.Start(service.ctx, paths, force)
	result := service.actionResult(err)
	var batch *indexer.BatchError
	if errors.As(err, &batch) {
		settings := service.options.core.Settings()
		for _, reason := range batch.Reasons {
			reason.Path, reason.Error = redact(reason.Path, settings), redact(reason.Error, settings)
			result.PathErrors = append(result.PathErrors, reason)
		}
	}
	return result
}

func (service *ClientService) CancelIndex() ActionResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	if service.options.indexer == nil {
		return service.actionResult(errIndexUnavailable)
	}
	service.options.indexer.Cancel()
	return ActionResult{OK: true}
}

func (service *ClientService) CancelAllIndex() ActionResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	if service.options.indexer == nil {
		return service.actionResult(errIndexUnavailable)
	}
	service.options.indexer.CancelAll()
	return ActionResult{OK: true}
}

func (service *ClientService) RemoveQueued(path string) ActionResult {
	if service.options.indexer == nil {
		return service.actionResult(errIndexUnavailable)
	}
	return service.actionResult(service.options.indexer.RemoveQueued(path))
}

func (service *ClientService) IndexStatus() indexer.Status {
	if service.options.indexer == nil {
		return indexer.Status{State: indexer.Idle, Queue: []string{}, Recent: []indexer.Result{}}
	}
	status := service.options.indexer.Status()
	settings := service.options.core.Settings()
	status.Path, status.Message = redact(status.Path, settings), redact(status.Message, settings)
	status.Details = redactIndexDetails(status.Details, settings)
	status.Queue = append([]string{}, status.Queue...)
	status.AutoRepairQueue = append([]string{}, status.AutoRepairQueue...)
	status.Recent = append([]indexer.Result{}, status.Recent...)
	for index, path := range status.Queue {
		status.Queue[index] = redact(path, settings)
	}
	for index, path := range status.AutoRepairQueue {
		status.AutoRepairQueue[index] = redact(path, settings)
	}
	for index := range status.Recent {
		status.Recent[index].Path = redact(status.Recent[index].Path, settings)
		status.Recent[index].Message = redact(status.Recent[index].Message, settings)
		status.Recent[index].Details = redactIndexDetails(status.Recent[index].Details, settings)
	}
	return status
}

func redactIndexDetails(lines []string, settings config.Client) []string {
	safe := make([]string, 0, len(lines))
	for _, line := range lines {
		safe = append(safe, redact(line, settings))
	}
	return safe
}

func (service *ClientService) LocalCodebases() []indexer.LocalCodebase {
	if service.options.indexer == nil {
		return []indexer.LocalCodebase{}
	}
	rows := []indexer.LocalCodebase{}
	for _, row := range service.options.indexer.LocalCodebases() {
		if row.Exists {
			rows = append(rows, row)
		}
	}
	settings := service.options.core.Settings()
	for index := range rows {
		rows[index].Path = redact(rows[index].Path, settings)
		rows[index].Status = redact(rows[index].Status, settings)
		rows[index].LastUpdated = redact(rows[index].LastUpdated, settings)
		rows[index].LastError = redact(rows[index].LastError, settings)
	}
	return rows
}

func (service *ClientService) indexReadiness() indexer.Readiness {
	status := service.options.core.Status()
	return indexer.Readiness{
		Online: status.Running && status.Paired && (status.Connection.Path == pathsel.PathLAN || status.Connection.Path == pathsel.PathRelay),
		Milvus: status.Listeners["milvus"].Enabled && status.Listeners["milvus"].Listening,
		Embed:  status.Listeners["embed"].Enabled && status.Listeners["embed"].Listening,
	}
}
