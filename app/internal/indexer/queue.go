package indexer

import (
	"context"
	"errors"
	"strings"

	"icontext/internal/config"
	"icontext/internal/folders"
	"icontext/internal/mcpreg"
)

type PathError struct {
	Path  string `json:"path"`
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

type BatchError struct{ Reasons []PathError }

func (err *BatchError) Error() string {
	lines := []string{"\u672a\u6dfb\u52a0\u4efb\u4f55\u4efb\u52a1\uff0c\u8bf7\u4fee\u6b63\u4ee5\u4e0b\u8def\u5f84\uff1a"}
	for _, reason := range err.Reasons {
		lines = append(lines, reason.Path+": "+reason.Error)
	}
	return strings.Join(lines, "\n")
}

func (err *BatchError) Is(target error) bool {
	for _, reason := range err.Reasons {
		if target == ErrRunning && reason.Code == "duplicate" {
			return true
		}
	}
	return false
}

func (indexer *Indexer) Start(parent context.Context, paths []string, force bool) error {
	cleaned, failures := indexer.validatePaths(paths)
	if len(failures) > 0 {
		return &BatchError{Reasons: failures}
	}
	settings := indexer.options.Settings()
	indexer.remember(settings)
	if err := checkReady(indexer.options.Ready(), settings.Embedding); err != nil {
		return err
	}
	_, err := mcpreg.Environment(settings)
	if err != nil {
		return errors.New("\u8bf7\u5148\u542f\u7528\u6709\u6548\u7684 Milvus \u548c Embedding \u672c\u5730\u7aef\u53e3\u3002")
	}
	if err := mcpreg.CheckRuntime(indexer.options.LookPath); err != nil {
		return err
	}
	forced := indexer.forcePaths(cleaned, settings)
	indexer.mu.Lock()
	defer indexer.mu.Unlock()
	if indexer.closed || parent.Err() != nil {
		return errors.New("\u5ba2\u6237\u7aef\u6b63\u5728\u5173\u95ed\uff0c\u65e0\u6cd5\u542f\u52a8\u7d22\u5f15\u3002")
	}
	if failures := indexer.duplicates(cleaned); len(failures) > 0 {
		return &BatchError{Reasons: failures}
	}
	indexer.enqueueUsers(parent, cleaned, force, forced)
	indexer.next()
	return nil
}

func newJob(parent context.Context, path string, force, autoRepair bool) *job {
	ctx, cancel := context.WithCancel(parent)
	return &job{ctx: ctx, cancel: cancel, done: make(chan struct{}), path: path, force: force, autoRepair: autoRepair}
}

func (indexer *Indexer) forcePaths(paths []string, settings config.Client) map[string]bool {
	history := indexer.histories(settings)
	entries := readSnapshot(indexer.options.SnapshotPath)
	forced := make(map[string]bool, len(paths))
	for _, path := range paths {
		value := history[folders.Key(path)]
		entry, _ := snapshotPath(entries, path)
		// A failed entry may still own a partial collection; without force the MCP
		// would recover it as indexed and skip the job.
		failed := entry.Status == "indexfailed" && !staleInterruptMark(entry, value)
		forced[folders.Key(path)] = value.incomplete || failed || entry.Status == "incomplete" || entry.Status == "indexed" && entry.Files == entry.Chunks && value.completion == nil
	}
	return forced
}

// User requests take ownership of matching pending repairs and keep their force flag.
func (indexer *Indexer) enqueueUsers(parent context.Context, paths []string, force bool, forced map[string]bool) {
	wanted := make(map[string]bool, len(paths))
	for _, path := range paths {
		wanted[folders.Key(path)] = true
	}
	users, repairs := []*job{}, []*job{}
	for _, run := range indexer.pending {
		key := folders.Key(run.path)
		switch {
		case run.autoRepair && wanted[key]:
			forced[key] = true
			run.cancel()
			close(run.done)
		case run.autoRepair:
			repairs = append(repairs, run)
		default:
			users = append(users, run)
		}
	}
	for _, path := range paths {
		users = append(users, newJob(parent, path, force || forced[folders.Key(path)], false))
	}
	indexer.pending = append(users, repairs...)
}

func (indexer *Indexer) validatePaths(paths []string) ([]string, []PathError) {
	if len(paths) == 0 {
		return nil, []PathError{{Error: "\u8bf7\u81f3\u5c11\u9009\u62e9\u4e00\u4e2a\u6587\u4ef6\u5939\u3002"}}
	}
	cleaned := make([]string, 0, len(paths))
	failures := []PathError{}
	for _, path := range paths {
		value, err := cleanPath(path, indexer.options.ProfilePath)
		if err != nil {
			failures = append(failures, PathError{Path: path, Error: err.Error()})
			continue
		}
		cleaned = append(cleaned, value)
	}
	return cleaned, failures
}

func (indexer *Indexer) duplicates(paths []string) []PathError {
	seen := make(map[string]bool)
	if indexer.active != nil {
		seen[folders.Key(indexer.active.path)] = true
	}
	for _, run := range indexer.pending {
		if !run.autoRepair {
			seen[folders.Key(run.path)] = true
		}
	}
	failures := []PathError{}
	for _, path := range paths {
		key := folders.Key(path)
		if seen[key] {
			failures = append(failures, PathError{Path: path, Error: ErrRunning.Error(), Code: "duplicate"})
		}
		seen[key] = true
	}
	return failures
}

// Called with mu held; promotion and completion are atomic to status readers.
func (indexer *Indexer) next() {
	if indexer.active != nil || indexer.closed || len(indexer.pending) == 0 {
		return
	}
	run := indexer.pending[0]
	if run.autoRepair && (indexer.updatePending || !indexer.repair.enabled || indexer.repair.paused || !indexer.repair.ready) {
		return
	}
	indexer.pending = indexer.pending[1:]
	indexer.active = run
	now := indexer.options.Now()
	run.startedAt = now
	indexer.status = Status{State: Starting, Path: run.path, AutoRepair: run.autoRepair, StartedAt: &now, Message: "\u6b63\u5728\u542f\u52a8\u7d22\u5f15\u670d\u52a1\u2026"}
	go indexer.run(run)
}

func (indexer *Indexer) addRecent(result Result) {
	indexer.recent = append(indexer.recent, result)
	if len(indexer.recent) > 32 {
		indexer.recent = append([]Result{}, indexer.recent[len(indexer.recent)-32:]...)
	}
}

func (indexer *Indexer) clearPending() {
	indexer.cancelPending(false)
}

func (indexer *Indexer) cancelPending(autoOnly bool) {
	now := indexer.options.Now()
	kept := make([]*job, 0, len(indexer.pending))
	for _, run := range indexer.pending {
		if autoOnly && !run.autoRepair {
			kept = append(kept, run)
			continue
		}
		run.cancel()
		indexer.addRecent(Result{Path: run.path, AutoRepair: run.autoRepair, State: Canceled, Message: "\u5df2\u4ece\u961f\u5217\u4e2d\u53d6\u6d88\u3002", FinishedAt: &now})
		close(run.done)
	}
	indexer.pending = kept
	indexer.queueDrained()
}

func (indexer *Indexer) CancelAll() {
	indexer.mu.Lock()
	indexer.repair.paused = true
	indexer.clearPending()
	run := indexer.active
	if run != nil {
		run.cancel()
	}
	indexer.mu.Unlock()
	stopJob(run)
}

func (indexer *Indexer) RemoveQueued(path string) error {
	indexer.mu.Lock()
	defer indexer.mu.Unlock()
	for position, run := range indexer.pending {
		if folders.Key(run.path) != folders.Key(path) {
			continue
		}
		indexer.pending = append(indexer.pending[:position], indexer.pending[position+1:]...)
		run.cancel()
		close(run.done)
		indexer.queueDrained()
		return nil
	}
	return errors.New("\u6b64\u6587\u4ef6\u5939\u4e0d\u5728\u7b49\u5f85\u961f\u5217\u4e2d\uff0c\u8bf7\u5237\u65b0\u3002")
}

func (indexer *Indexer) alreadyIndexed(ctx context.Context, path string) (snapshotEntry, bool) {
	for existing, entry := range readSnapshot(indexer.options.SnapshotPath) {
		if folders.Key(existing) == folders.Key(path) && entry.Status == "indexed" {
			return entry, true
		}
	}
	if indexer.options.KnownIndexed != nil {
		chunks, found := indexer.options.KnownIndexed(ctx, path)
		return snapshotEntry{Chunks: chunks}, found
	}
	return snapshotEntry{}, false
}
