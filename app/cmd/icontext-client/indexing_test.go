package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"icontext/internal/indexer"
	"icontext/internal/pathsel"
)

type fakeIndexer struct {
	paths                         []string
	force                         bool
	parent                        context.Context
	startErr                      error
	canceled, canceledAll, closed bool
	removed                       string
	status                        indexer.Status
	rows                          []indexer.LocalCodebase
	repairPaused, repairCanceled  bool
	repairCheck                   func(context.Context) error
	updateHeld                    bool
}

func (core *fakeIndexer) Start(ctx context.Context, paths []string, force bool) error {
	core.parent, core.paths, core.force = ctx, append([]string{}, paths...), force
	return core.startErr
}

func (core *fakeIndexer) Cancel()                         { core.canceled = true }
func (core *fakeIndexer) SetAutoRepairPaused(paused bool) { core.repairPaused = paused }
func (core *fakeIndexer) HoldForUpdate(hold bool)         { core.updateHeld = hold }
func (core *fakeIndexer) CancelAutoRepair()               { core.repairCanceled = true }
func (core *fakeIndexer) CheckAutoRepair(ctx context.Context) error {
	if core.repairCheck != nil {
		return core.repairCheck(ctx)
	}
	return nil
}
func (core *fakeIndexer) CancelAll()                              { core.canceledAll = true }
func (core *fakeIndexer) RemoveQueued(path string) error          { core.removed = path; return nil }
func (core *fakeIndexer) Close()                                  { core.closed = true }
func (core *fakeIndexer) Status() indexer.Status                  { return core.status }
func (core *fakeIndexer) LocalCodebases() []indexer.LocalCodebase { return core.rows }

func TestIndexBindingsDelegateToCore(t *testing.T) {
	service, _, _, _, _ := fakeClientService()
	paths := []string{"D:\\Work\\project", "D:\\Work\\next"}
	core := &fakeIndexer{status: indexer.Status{State: indexer.Indexing, Path: paths[0], Percent: 45, Queue: paths[1:]},
		rows: []indexer.LocalCodebase{{Path: paths[0], Status: "indexed", Chunks: 24, Exists: true}}}
	service.options.indexer = core
	if result := service.StartIndex(paths, true); !result.OK || !reflect.DeepEqual(core.paths, paths) || !core.force || core.parent != service.ctx {
		t.Fatal("StartIndex did not use the app context and batch arguments")
	}
	if status := service.IndexStatus(); status.State != indexer.Indexing || status.Percent != 45 || len(status.Queue) != 1 {
		t.Fatalf("status = %+v", status)
	}
	rows := service.LocalCodebases()
	if len(rows) != 1 || rows[0].Chunks != 24 {
		t.Fatalf("local codebases = %+v", rows)
	}
	rows[0].Path = "changed"
	if core.rows[0].Path == "changed" {
		t.Fatal("binding mutated core slice")
	}
	if result := service.CancelIndex(); !result.OK || !core.canceled {
		t.Fatal("cancel did not reach core")
	}
	if result := service.CancelAllIndex(); !result.OK || !core.canceledAll {
		t.Fatal("cancel all did not reach core")
	}
	if result := service.RemoveQueued(paths[1]); !result.OK || core.removed != paths[1] {
		t.Fatal("queue removal did not reach core")
	}
	service.stop()
	if !core.closed {
		t.Fatal("shutdown did not close indexer")
	}
}

func TestIndexBindingsRedactErrorsStatusAndLogs(t *testing.T) {
	service, settings, _, _, _ := fakeClientService()
	secret := settings.settings.Milvus.Password
	core := &fakeIndexer{startErr: &indexer.BatchError{Reasons: []indexer.PathError{{Path: "path-" + secret, Error: "fake failure " + secret}}},
		status: indexer.Status{State: indexer.Failed, Message: "fake tool diagnostic " + secret, Path: "path-" + secret,
			Queue: []string{secret}, Details: []string{secret}, Recent: []indexer.Result{{Path: secret, Message: secret, Details: []string{secret}}}},
		rows: []indexer.LocalCodebase{{Path: "path-" + secret, Status: "indexed", LastUpdated: secret, Exists: true}}}
	service.options.indexer = core
	var logs []string
	service.options.log = func(line string) { logs = append(logs, line) }
	result := service.StartIndex([]string{"path"}, false)
	if result.OK || len(result.PathErrors) != 1 {
		t.Fatal("failed batch reported success or lost per-path reasons")
	}
	data, _ := json.Marshal([]any{result, service.IndexStatus(), service.LocalCodebases()})
	assertNoSecrets(t, string(data)+strings.Join(logs, "\n"), settings.settings)
	if core.status.Queue[0] != secret || core.status.Recent[0].Path != secret {
		t.Fatal("binding mutated core status")
	}
}

func TestIndexLogBindingUsesSeparateRedactedTail(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	if result := service.IndexLogs(); len(result.Lines) != 0 || result.Error != "" {
		t.Fatal("missing index log should be empty")
	}
	service.options.readLogs = func() ([]string, error) {
		t.Error("index log read application log")
		return nil, nil
	}
	service.options.readIndexLogs = func() ([]string, error) {
		lines := make([]string, 220)
		for position := range lines {
			lines[position] = fmt.Sprintf("%03d [mcp-index] %s %s", position, core.settings.Milvus.Password, core.settings.Relay.Token)
		}
		return lines, nil
	}
	result := service.IndexLogs()
	if len(result.Lines) != 200 || !strings.HasPrefix(result.Lines[0], "020 ") || !strings.HasPrefix(result.Lines[199], "219 ") {
		t.Fatal("index log lost its bounded ordered tail")
	}
	assertNoSecrets(t, result, core.settings)
	service.options.readIndexLogs = func() ([]string, error) { return nil, errors.New("denied " + core.settings.Relay.SecretKey) }
	result = service.IndexLogs()
	if result.Error == "" || len(result.Lines) != 0 {
		t.Fatal("index log read error swallowed")
	}
	assertNoSecrets(t, result, core.settings)
}

func TestLocalCodebaseBindingIgnoresMissingPaths(t *testing.T) {
	service, _, _, _, _ := fakeClientService()
	service.options.indexer = &fakeIndexer{rows: []indexer.LocalCodebase{
		{Path: "D:\\Work\\present", Exists: true, Incomplete: true},
		{Path: "D:\\OtherMachine\\missing", Exists: false},
	}}
	rows := service.LocalCodebases()
	if len(rows) != 1 || rows[0].Path != "D:\\Work\\present" || !rows[0].Incomplete {
		t.Fatalf("local rows = %+v", rows)
	}
}

func TestMissingIndexerReturnsClearActions(t *testing.T) {
	service, _, _, _, _ := fakeClientService()
	for _, result := range []ActionResult{service.StartIndex([]string{"path"}, false), service.CancelIndex(), service.CancelAllIndex(), service.RemoveQueued("path")} {
		if result.OK || result.Error == "" {
			t.Fatal("missing core reported success")
		}
	}
	if service.IndexStatus().State != indexer.Idle {
		t.Fatal("missing core status")
	}
}

func TestIndexReadinessRequiresConnectionAndBothListeners(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	if ready := service.indexReadiness(); !ready.Online || !ready.Milvus || !ready.Embed {
		t.Fatalf("connected readiness = %+v", ready)
	}
	core.status.Connection.Path = pathsel.PathOffline
	if service.indexReadiness().Online {
		t.Fatal("offline client appears online")
	}
	core.status.Connection.Path = pathsel.PathRelay
	listener := core.status.Listeners["embed"]
	listener.Listening = false
	core.status.Listeners["embed"] = listener
	if ready := service.indexReadiness(); !ready.Online || ready.Embed {
		t.Fatalf("listener readiness = %+v", ready)
	}
}
