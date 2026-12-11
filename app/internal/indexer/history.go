package indexer

import (
	"time"

	"icontext/internal/config"
	"icontext/internal/folders"
)

type indexHistory struct {
	path          string
	completion    *config.IndexCompletion
	incomplete    bool
	repairFailure *config.AutoRepairFailure
}

func (indexer *Indexer) histories(settings config.Client) map[string]indexHistory {
	entries := make(map[string]indexHistory)
	for _, completion := range settings.CompletedIndexes {
		value := completion
		entries[folders.Key(value.Path)] = indexHistory{path: value.Path, completion: &value}
	}
	for _, path := range settings.IncompleteIndexes {
		entries[folders.Key(path)] = indexHistory{path: path, incomplete: true}
	}
	for _, failure := range settings.AutoRepairFailures {
		value := failure
		entries[folders.Key(value.Path)] = indexHistory{path: value.Path, incomplete: true, repairFailure: &value}
	}
	indexer.historyMu.Lock()
	defer indexer.historyMu.Unlock()
	for key, history := range indexer.history {
		entries[key] = history
	}
	return entries
}

func (indexer *Indexer) record(path string, completion *config.IndexCompletion, incomplete bool) error {
	value := indexer.histories(indexer.options.Settings())[folders.Key(path)]
	if completion != nil {
		copy := *completion
		completion = &copy
		value.repairFailure = nil
	}
	incomplete = incomplete || value.repairFailure != nil
	value.path, value.completion, value.incomplete = path, completion, incomplete
	indexer.historyMu.Lock()
	indexer.history[folders.Key(path)] = value
	indexer.historyMu.Unlock()
	if indexer.options.SaveIndexState != nil {
		return indexer.options.SaveIndexState(path, completion, incomplete)
	}
	return nil
}

func (indexer *Indexer) recordAutoRepairFailure(path, message string) error {
	failure := config.AutoRepairFailure{Path: path, RetryAfter: indexer.options.Now().Add(24 * time.Hour), LastError: indexer.events.Redact(message)}
	indexer.historyMu.Lock()
	indexer.history[folders.Key(path)] = indexHistory{path: path, incomplete: true, repairFailure: &failure}
	indexer.historyMu.Unlock()
	if indexer.options.SaveAutoRepairFailure != nil {
		return indexer.options.SaveAutoRepairFailure(failure)
	}
	return nil
}
