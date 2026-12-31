package main

import (
	"context"
	"errors"
	"time"

	"icontext/internal/folders"
	"icontext/internal/indexer"
	"icontext/internal/metrics"
)

const folderInventoryTimeout = time.Second

func (service *ClientService) Locations() (folders.Places, error) {
	if service.options.folders == nil {
		return folders.Places{}, errIndexUnavailable
	}
	locations, err := service.options.folders.Locations(service.ctx)
	locations.LastPath = service.options.core.Settings().LastFolder
	return locations, err
}

func (service *ClientService) ListFolder(path string, showHidden bool) (folders.Listing, error) {
	if service.options.folders == nil {
		return folders.Listing{}, errIndexUnavailable
	}
	listing, err := service.options.folders.ListFolder(service.ctx, path, showHidden)
	if err != nil {
		return listing, err
	}
	if err := service.options.core.RememberFolder(listing.Path); err != nil {
		return listing, errors.New("\u6587\u4ef6\u5939\u5df2\u6253\u5f00\uff0c\u4f46\u65e0\u6cd5\u4fdd\u5b58\u6700\u540e\u4f4d\u7f6e\uff0c\u8bf7\u68c0\u67e5\u6570\u636e\u76ee\u5f55\u6743\u9650\u3002")
	}
	return listing, nil
}

func (service *ClientService) knownServerCodebases(ctx context.Context) []metrics.Codebase {
	if service.options.core == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rows, err := service.options.core.CodebaseInventory(ctx)
	if err != nil {
		return nil
	}
	return rows
}

func (service *ClientService) serverIndexed(ctx context.Context, path string) (int64, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return 0, false
	}
	for _, row := range service.knownServerCodebases(ctx) {
		if folders.Key(row.Path) == folders.Key(path) {
			return int64(max(row.Chunks, 0)), true
		}
	}
	return 0, false
}

func (service *ClientService) folderSources() []folders.Record {
	parent := service.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, folderInventoryTimeout)
	defer cancel()

	records := make(map[string]folders.Record)
	for _, row := range service.knownServerCodebases(ctx) {
		records[folders.Key(row.Path)] = folders.Record{Path: row.Path, State: folders.Indexed, Chunks: int64(max(row.Chunks, 0)), ServerOnly: true}
	}
	if service.options.indexer == nil {
		return recordValues(records)
	}
	for _, row := range service.options.indexer.LocalCodebases() {
		if !row.Exists {
			continue
		}
		state := folders.None
		switch row.Status {
		case "indexed":
			state = folders.Indexed
		case "indexing":
			state = folders.Indexing
		case "indexfailed":
			state = folders.Failed
		case "incomplete":
			state = folders.Incomplete
		}
		if row.Incomplete {
			state = folders.Incomplete
		}
		records[folders.Key(row.Path)] = folders.Record{Path: row.Path, State: state, Chunks: row.Chunks, Recovered: row.Recovered, CompletedHere: row.CompletedHere}
	}
	status := service.options.indexer.Status()
	for _, result := range status.Recent {
		record := folders.Record{Path: result.Path, Chunks: result.Chunks, State: folders.None}
		switch result.State {
		case indexer.Done, indexer.AlreadyIndexed:
			record.State = folders.Indexed
		case indexer.Failed:
			record.State = folders.Failed
		}
		previous, hasPrevious := records[folders.Key(result.Path)]
		if previous.State == folders.Incomplete {
			continue
		}
		if result.State == indexer.AlreadyIndexed && (!hasPrevious || previous.State != folders.Indexed) {
			continue
		}
		record.Recovered, record.CompletedHere = previous.Recovered, previous.CompletedHere
		if result.State == indexer.Done {
			record.CompletedHere, record.Recovered = true, false
		}
		if result.State == indexer.AlreadyIndexed {
			record.ServerOnly = previous.ServerOnly
			if record.Chunks == 0 {
				record.Chunks = previous.Chunks
			}
		}
		if result.State != indexer.Canceled || previous.State == folders.Indexing {
			records[folders.Key(result.Path)] = record
		}
	}
	for _, path := range status.Queue {
		records[folders.Key(path)] = folders.Record{Path: path, State: folders.Queued}
	}
	if status.State == indexer.Starting || status.State == indexer.Indexing {
		records[folders.Key(status.Path)] = folders.Record{Path: status.Path, State: folders.Indexing, Chunks: status.Chunks}
	}
	return recordValues(records)
}

func recordValues(records map[string]folders.Record) []folders.Record {
	result := make([]folders.Record, 0, len(records))
	for _, record := range records {
		result = append(result, record)
	}
	return result
}
