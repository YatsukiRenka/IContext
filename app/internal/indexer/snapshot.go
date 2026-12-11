package indexer

import (
	"encoding/json"
	"io"
	"math"
	"os"
	"sort"
	"time"

	"icontext/internal/config"
	"icontext/internal/folders"
)

type snapshotEntry struct {
	Status       string  `json:"status"`
	Percent      float64 `json:"indexingPercentage"`
	Files        int64   `json:"indexedFiles"`
	Chunks       int64   `json:"totalChunks"`
	Updated      string  `json:"lastUpdated"`
	ErrorMessage string  `json:"errorMessage"`
}

type LocalCodebase struct {
	Path          string `json:"path"`
	Status        string `json:"status"`
	Chunks        int64  `json:"chunks"`
	Files         int64  `json:"files"`
	LastUpdated   string `json:"last_updated"`
	Exists        bool   `json:"exists"`
	Incomplete    bool   `json:"incomplete"`
	CompletedHere bool   `json:"completed_here"`
	Recovered     bool   `json:"recovered"`
	CompletedAt   string `json:"completed_at,omitempty"`
	LastError     string `json:"last_error,omitempty"`
	RepairAfter   string `json:"repair_after,omitempty"`
}

func readSnapshot(path string) map[string]snapshotEntry {
	file, err := openSnapshot(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	const limit = 16 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) > limit {
		return nil
	}
	var snapshot struct {
		Version   string                   `json:"formatVersion"`
		Codebases map[string]snapshotEntry `json:"codebases"`
	}
	if json.Unmarshal(data, &snapshot) != nil || snapshot.Version != "v2" {
		return nil
	}
	return snapshot.Codebases
}

func (indexer *Indexer) LocalCodebases() []LocalCodebase {
	settings := indexer.options.Settings()
	indexer.remember(settings)
	rows := indexer.localCodebases(settings)
	for position := range rows {
		row := &rows[position]
		row.Path, row.Status = indexer.events.Redact(row.Path), indexer.events.Redact(row.Status)
		row.LastUpdated, row.LastError = indexer.events.Redact(row.LastUpdated), indexer.events.Redact(row.LastError)
	}
	return rows
}

func (indexer *Indexer) localCodebases(settings config.Client) []LocalCodebase {
	history := indexer.histories(settings)
	entries := readSnapshot(indexer.options.SnapshotPath)
	for _, value := range history {
		if _, found := snapshotPath(entries, value.path); !found && value.incomplete {
			entry := snapshotEntry{Status: "incomplete"}
			if entries == nil {
				entries = make(map[string]snapshotEntry)
			}
			entries[value.path] = entry
		}
	}
	rows := make([]LocalCodebase, 0, len(entries))
	for path, entry := range entries {
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			continue
		}
		value := history[folders.Key(path)]
		row := LocalCodebase{
			Path: path, Status: entry.Status,
			Chunks: max(entry.Chunks, 0), Files: max(entry.Files, 0),
			LastUpdated: entry.Updated, Exists: true,
			Incomplete: value.incomplete, CompletedHere: value.completion != nil && !value.incomplete,
		}
		if value.incomplete {
			row.Status = "incomplete"
		}
		if staleInterruptMark(entry, value) {
			row.Status, row.Files, row.Chunks = "indexed", value.completion.Files, value.completion.Chunks
		}
		row.Recovered = entry.Status == "indexed" && entry.Files == entry.Chunks && !row.CompletedHere && !row.Incomplete
		if row.CompletedHere {
			row.CompletedAt = value.completion.FinishedAt.Format(time.RFC3339)
		}
		if value.repairFailure != nil {
			row.LastError, row.RepairAfter = value.repairFailure.LastError, value.repairFailure.RetryAfter.Format(time.RFC3339)
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(left, right int) bool { return rows[left].Path < rows[right].Path })
	return rows
}

// A claude-context process that started during our job (Claude Code opened) keeps
// the "interrupted" mark in memory and writes it back over our finished entry.
// A mark older than our own completion record is that stale write, not a failure.
func staleInterruptMark(entry snapshotEntry, history indexHistory) bool {
	if !interruptedSnapshot(entry) || history.completion == nil || history.incomplete {
		return false
	}
	updated, err := time.Parse(time.RFC3339, entry.Updated)
	return err == nil && updated.Before(history.completion.FinishedAt)
}

func snapshotPath(entries map[string]snapshotEntry, path string) (snapshotEntry, bool) {
	for existing, entry := range entries {
		if folders.Key(existing) == folders.Key(path) {
			return entry, true
		}
	}
	return snapshotEntry{}, false
}

func (indexer *Indexer) progress(entry snapshotEntry) {
	indexer.mu.Lock()
	defer indexer.mu.Unlock()
	indexer.status.Percent = validPercent(entry.Percent)
	indexer.status.Files, indexer.status.Chunks = max(entry.Files, 0), max(entry.Chunks, 0)
}

func validPercent(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	return min(max(value, 0), 100)
}
