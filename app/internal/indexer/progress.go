package indexer

import (
	"strings"
	"time"
)

type snapshotProgress struct {
	last         snapshotEntry
	lastProgress time.Time
	interrupted  bool
}

func interruptedSnapshot(entry snapshotEntry) bool {
	return entry.Status == "indexfailed" && strings.Contains(entry.ErrorMessage, "interrupted (MCP server restarted)")
}

func (progress *snapshotProgress) observe(entry snapshotEntry, now time.Time) {
	interrupted := interruptedSnapshot(entry)
	if interrupted && !progress.interrupted || !interrupted && entry != progress.last {
		progress.lastProgress = now
	}
	if interrupted && (entry.Percent > progress.last.Percent || entry.Files > progress.last.Files || entry.Chunks > progress.last.Chunks) {
		progress.lastProgress = now
	}
	progress.last, progress.interrupted = entry, interrupted
}
