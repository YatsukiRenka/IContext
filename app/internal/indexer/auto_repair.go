package indexer

import (
	"context"
	"time"

	"icontext/internal/config"
	"icontext/internal/folders"
	"icontext/internal/mcpreg"
)

const repairInterval = 10 * time.Minute

type autoRepairState struct {
	enabled, paused, ready, checking, due bool
	next                                  time.Time
}

// CheckAutoRepair is called under the service's action lock, so explicit MCP
// connection checks and automatic indexing cannot start together.
func (indexer *Indexer) CheckAutoRepair(parent context.Context) error {
	settings := indexer.options.Settings()
	ready := checkReady(indexer.options.Ready(), settings.Embedding) == nil
	now := indexer.options.Now()
	if !indexer.beginRepairCheck(parent, settings.AutoRepairEnabled, ready, now) {
		return nil
	}
	defer func() {
		indexer.mu.Lock()
		indexer.repair.checking = false
		indexer.mu.Unlock()
	}()
	indexer.remember(settings)
	paths, retry := indexer.repairCandidates(settings, now)
	if len(paths) > 0 {
		if _, err := mcpreg.Environment(settings); err != nil {
			return err
		}
		if err := mcpreg.CheckRuntime(indexer.options.LookPath); err != nil {
			return err
		}
	}
	enabled := indexer.options.Settings().AutoRepairEnabled
	ready = checkReady(indexer.options.Ready(), indexer.options.Settings().Embedding) == nil
	indexer.mu.Lock()
	defer indexer.mu.Unlock()
	if !retry.IsZero() && retry.Before(indexer.repair.next) {
		indexer.repair.next = retry
	}
	if !enabled || !ready || indexer.repair.paused || indexer.updatePending || indexer.closed || parent.Err() != nil || indexer.active != nil || len(indexer.pending) != 0 {
		return nil
	}
	for _, path := range paths {
		indexer.pending = append(indexer.pending, newJob(parent, path, true, true))
	}
	indexer.next()
	return nil
}

func (indexer *Indexer) beginRepairCheck(parent context.Context, enabled, ready bool, now time.Time) bool {
	indexer.mu.Lock()
	defer indexer.mu.Unlock()
	if enabled && !indexer.repair.enabled {
		indexer.repair.due, indexer.repair.paused = true, false
	}
	if ready && !indexer.repair.ready {
		indexer.repair.due = true
	}
	indexer.repair.enabled, indexer.repair.ready = enabled, ready
	if !enabled {
		indexer.cancelPending(true)
	}
	if !enabled || !ready || indexer.repair.paused || indexer.updatePending || indexer.closed || parent.Err() != nil {
		return false
	}
	if len(indexer.pending) > 0 {
		indexer.next()
	}
	if indexer.active != nil || len(indexer.pending) != 0 || indexer.repair.checking {
		return false
	}
	if !indexer.repair.due && now.Before(indexer.repair.next) {
		return false
	}
	indexer.repair.checking, indexer.repair.due, indexer.repair.next = true, false, now.Add(repairInterval)
	return true
}

func (indexer *Indexer) repairCandidates(settings config.Client, now time.Time) ([]string, time.Time) {
	history := indexer.histories(settings)
	paths, seen := []string{}, map[string]bool{}
	var retry time.Time
	for _, row := range indexer.localCodebases(settings) {
		key := folders.Key(row.Path)
		if seen[key] || !row.Exists || !row.Incomplete && row.Status != "incomplete" && !row.Recovered {
			continue
		}
		seen[key] = true
		failure := history[key].repairFailure
		if failure != nil && now.Before(failure.RetryAfter) {
			if retry.IsZero() || failure.RetryAfter.Before(retry) {
				retry = failure.RetryAfter
			}
			continue
		}
		if path, err := cleanPath(row.Path, indexer.options.ProfilePath); err == nil {
			paths = append(paths, path)
		}
	}
	return paths, retry
}

func (indexer *Indexer) SetAutoRepairPaused(paused bool) {
	indexer.mu.Lock()
	defer indexer.mu.Unlock()
	indexer.repair.paused = paused
	if !paused {
		indexer.repair.due = true
	}
}

// Updates hold automatic work independently of the user's pause preference.
// Pending repairs can be rediscovered; the running job and user queue stay intact.
func (indexer *Indexer) HoldForUpdate(hold bool) {
	indexer.mu.Lock()
	defer indexer.mu.Unlock()
	if indexer.updatePending == hold {
		return
	}
	indexer.updatePending = hold
	indexer.repair.due = true
	if !hold {
		return
	}
	kept := make([]*job, 0, len(indexer.pending))
	for _, run := range indexer.pending {
		if !run.autoRepair {
			kept = append(kept, run)
			continue
		}
		run.cancel()
		close(run.done)
	}
	indexer.pending = kept
}

func (indexer *Indexer) CancelAutoRepair() {
	indexer.mu.Lock()
	indexer.repair.paused = true
	indexer.cancelPending(true)
	run := indexer.active
	if run != nil && !run.autoRepair {
		run = nil
	}
	if run != nil {
		run.cancel()
	}
	indexer.mu.Unlock()
	stopJob(run)
}

func (indexer *Indexer) queueDrained() {
	if indexer.active == nil && len(indexer.pending) == 0 {
		indexer.repair.due = true
	}
}
