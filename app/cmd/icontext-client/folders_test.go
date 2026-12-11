package main

import (
	"context"
	"errors"
	"testing"

	"icontext/internal/folders"
	"icontext/internal/indexer"
	"icontext/internal/metrics"
)

type fakeFolders struct {
	path   string
	hidden bool
	parent context.Context
	err    error
}

func (core *fakeFolders) Locations(ctx context.Context) (folders.Places, error) {
	core.parent = ctx
	return folders.Places{ProfilePath: "C:\\Users\\Fake"}, core.err
}
func (core *fakeFolders) ListFolder(ctx context.Context, path string, hidden bool) (folders.Listing, error) {
	core.parent, core.path, core.hidden = ctx, path, hidden
	return folders.Listing{Path: path, Entries: []folders.Entry{{Name: "project", Path: path + "\\project", State: folders.Indexed}}}, core.err
}

func TestFolderBindingsUseFakeCoreAndRememberPath(t *testing.T) {
	service, settings, _, _, _ := fakeClientService()
	core := &fakeFolders{}
	service.options.folders = core
	settings.settings.LastFolder = "D:\\Work"
	places, err := service.Locations()
	if err != nil || places.LastPath != "D:\\Work" || core.parent != service.ctx {
		t.Fatalf("locations = %+v, %v", places, err)
	}
	listing, err := service.ListFolder("D:\\Work\\next", true)
	if err != nil || len(listing.Entries) != 1 || !core.hidden || core.path != listing.Path || settings.Settings().LastFolder != listing.Path {
		t.Fatalf("listing = %+v, %v", listing, err)
	}
	if settings.starts != 0 || len(settings.updates) != 0 {
		t.Fatal("folder navigation restarted or reconfigured the client")
	}
	core.err = errors.New("fake denied")
	if _, err := service.ListFolder("D:\\denied", false); err == nil {
		t.Fatal("list error was swallowed")
	}
	if settings.Settings().LastFolder != listing.Path {
		t.Fatal("failed navigation replaced last folder")
	}
}

func TestFolderSourcesMergeServerSnapshotAndQueue(t *testing.T) {
	service, settings, _, _, _ := fakeClientService()
	settings.dashboard = metrics.Dashboard{Codebases: []metrics.Codebase{{Path: "D:\\Work\\remote", Chunks: 80}, {Path: "D:\\Work\\LOCAL\\", Chunks: 30}}}
	service.Dashboard("1h")
	service.options.indexer = &fakeIndexer{rows: []indexer.LocalCodebase{{Path: "d:\\work\\local", Status: "indexed", Chunks: 24, Exists: true}, {Path: "D:\\Work\\bad", Status: "indexed", Exists: true}, {Path: "D:\\Work\\canceled", Status: "indexing", Exists: true}},
		status: indexer.Status{State: indexer.Indexing, Path: "D:\\Work\\running", Queue: []string{"D:\\Work\\waiting"}, Recent: []indexer.Result{{Path: "D:\\Work\\bad", State: indexer.Failed}, {Path: "D:\\Work\\canceled", State: indexer.Canceled}}}}
	records := map[string]folders.Record{}
	for _, record := range service.folderSources() {
		records[folders.Key(record.Path)] = record
	}
	for _, test := range []struct {
		name, state string
		remote      bool
		chunks      int64
	}{{"remote", folders.Indexed, true, 80}, {"local", folders.Indexed, false, 24}, {"bad", folders.Failed, false, 0}, {"running", folders.Indexing, false, 0}, {"waiting", folders.Queued, false, 0}, {"canceled", folders.None, false, 0}} {
		record := records[folders.Key("D:\\Work\\"+test.name)]
		if record.State != test.state || record.ServerOnly != test.remote || record.Chunks != test.chunks {
			t.Fatalf("%s = %+v", test.name, record)
		}
	}
	if chunks, ok := service.serverIndexed("d:/work/REMOTE/"); !ok || chunks != 80 {
		t.Fatal("server path identity mismatch")
	}
	settings.settings.ServerID = "another-server"
	if _, ok := service.serverIndexed("D:\\Work\\remote"); ok {
		t.Fatal("old server paths leaked across pairing")
	}
}

func TestFolderSourcesPreserveIndexProvenance(t *testing.T) {
	service, _, _, _, _ := fakeClientService()
	service.options.indexer = &fakeIndexer{rows: []indexer.LocalCodebase{
		{Path: "D:\\Work\\partial", Status: "indexed", Exists: true, Incomplete: true},
		{Path: "D:\\Work\\recovered", Status: "indexed", Exists: true, Recovered: true},
		{Path: "D:\\Work\\done", Status: "indexed", Exists: true, CompletedHere: true},
		{Path: "D:\\Work\\missing", Status: "indexed", Exists: false},
	}, status: indexer.Status{Recent: []indexer.Result{
		{Path: "D:\\Work\\partial", State: indexer.Failed},
		{Path: "D:\\Work\\recovered", State: indexer.AlreadyIndexed},
		{Path: "D:\\Work\\done", State: indexer.Done},
	}}}
	records := map[string]folders.Record{}
	for _, record := range service.folderSources() {
		records[folders.Key(record.Path)] = record
	}
	if len(records) != 3 || records[folders.Key("D:\\Work\\partial")].State != folders.Incomplete {
		t.Fatal("incomplete or missing state lost")
	}
	if record := records[folders.Key("D:\\Work\\recovered")]; !record.Recovered || record.CompletedHere {
		t.Fatal("recovered entry became a local completion")
	}
	if record := records[folders.Key("D:\\Work\\done")]; !record.CompletedHere || record.Recovered {
		t.Fatal("local completion provenance lost")
	}
}
