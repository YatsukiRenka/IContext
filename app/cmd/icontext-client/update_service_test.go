package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"icontext/internal/appinfo"
	"icontext/internal/indexer"
	"icontext/internal/pathsel"
	"icontext/internal/update"
)

func stampedClient(t *testing.T) {
	t.Helper()
	previous := appinfo.BuildID
	appinfo.BuildID = "20261208.052100"
	t.Cleanup(func() { appinfo.BuildID = previous })
}

func updateServiceFixture(t *testing.T) (*ClientService, *fakeCore, *fakeIndexer) {
	t.Helper()
	stampedClient(t)
	service, core, _, _, _ := fakeClientService()
	service.options.executable = filepath.Join(t.TempDir(), "icontext-client.exe")
	if err := os.WriteFile(service.options.executable, []byte("old"), 0700); err != nil {
		t.Fatal(err)
	}
	core.updateData = []byte("verified-new-client")
	hash := sha256.Sum256(core.updateData)
	core.updateOffer = update.Manifest{BuildID: "20261208.052101", Size: int64(len(core.updateData)), SHA256: hex.EncodeToString(hash[:])}
	core.updateOffered = true
	queue := &fakeIndexer{status: indexer.Status{State: indexer.Idle}}
	service.options.indexer = queue
	return service, core, queue
}

func TestClientDownloadsWithAutoOffButWaitsForExplicitInstall(t *testing.T) {
	service, core, queue := updateServiceFixture(t)
	core.settings.AutoUpdate = false
	var installs atomic.Int32
	service.options.launchUpdate = func(update.Manifest) error { installs.Add(1); return nil }
	if err := service.checkUpdate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if status := service.Update(); status.State != "ready" || status.Percent != 100 || status.AutoEnabled || !queue.updateHeld {
		t.Fatalf("ready state = %+v hold=%v", status, queue.updateHeld)
	}
	service.installWhenIdle()
	if installs.Load() != 0 {
		t.Fatal("automatic installation ran with setting off")
	}
	queue.status = indexer.Status{State: indexer.Indexing}
	if result := service.RequestUpdateInstall(); !result.OK {
		t.Fatalf("manual install = %+v", result)
	}
	service.installWhenIdle()
	if installs.Load() != 0 || !service.Update().InstallRequested {
		t.Fatal("manual install did not wait for active index job")
	}
	queue.status = indexer.Status{State: indexer.Done}
	service.installWhenIdle()
	if installs.Load() != 1 || service.Update().State != "installing" {
		t.Fatal("idle client did not install requested build")
	}
}

func TestUpdateInstallWaitsForActiveAndQueuedUserJobs(t *testing.T) {
	for _, scenario := range []string{"starting", "user_active", "repair_active", "user_queued", "idle", "repairs_pending"} {
		t.Run(scenario, func(t *testing.T) {
			service, _, queue := updateServiceFixture(t)
			var installed bool
			service.options.launchUpdate = func(update.Manifest) error { installed = true; return nil }
			if err := service.checkUpdate(t.Context()); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "starting":
				queue.status.State = indexer.Starting
			case "user_active":
				queue.status.State = indexer.Indexing
			case "repair_active":
				queue.status = indexer.Status{State: indexer.Indexing, AutoRepair: true}
			case "user_queued":
				queue.status = indexer.Status{State: indexer.Done, Queue: []string{"user", "repair"}, AutoRepairQueue: []string{"repair"}}
			case "repairs_pending":
				queue.status = indexer.Status{State: indexer.Done, Queue: []string{"repair"}, AutoRepairQueue: []string{"repair"}}
			}
			service.installWhenIdle()
			wantInstall := scenario == "idle" || scenario == "repairs_pending"
			if installed != wantInstall {
				t.Fatalf("%s installed=%v", scenario, installed)
			}
			if !queue.updateHeld {
				t.Fatal("ready update did not hold repairs")
			}
			if !wantInstall {
				if result := service.StartIndex([]string{"next-user-job"}, false); !result.OK {
					t.Fatalf("queued user work blocked: %+v", result)
				}
			} else {
				if result := service.StartIndex([]string{"late-job"}, false); result.OK {
					t.Fatal("new indexing started during handoff")
				}
				if result := service.CheckMCPConnection(t.Context()); result.OK {
					t.Fatal("MCP connection check raced handoff")
				}
			}
		})
	}
}

func TestFailedInstallIsNotRetriedUntilStrictlyNewerBuild(t *testing.T) {
	service, core, queue := updateServiceFixture(t)
	service.options.launchUpdate = func(update.Manifest) error { return errors.New("helper startup timed out") }
	if err := service.checkUpdate(t.Context()); err != nil {
		t.Fatal(err)
	}
	service.installWhenIdle()
	if state := service.Update(); state.State != "failed" || state.FailedBuild != core.updateOffer.BuildID || queue.updateHeld || !strings.Contains(state.Error, "timed out") {
		t.Fatalf("failed install = %+v hold=%v", state, queue.updateHeld)
	}
	for _, build := range []string{core.updateOffer.BuildID, "20261208.052100"} {
		core.updateOffer.BuildID = build
		if err := service.checkUpdate(t.Context()); err != nil {
			t.Fatal(err)
		}
		if core.updateDownloads != 1 || service.Update().State != "failed" {
			t.Fatal("failed or earlier build retried")
		}
	}
	core.updateOffer.BuildID = "20261208.052102"
	if err := service.checkUpdate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if core.updateDownloads != 2 || service.Update().State != "ready" {
		t.Fatal("newer build was suppressed")
	}
}

func TestUnwritableFolderDoesNotDownloadOrElevate(t *testing.T) {
	service, core, _ := updateServiceFixture(t)
	service.options.canWrite = func(string) error { return os.ErrPermission }
	opened := false
	service.options.openInstall = func() error { opened = true; return nil }
	if err := service.checkUpdate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if service.Update().State != "unwritable" || core.updateDownloads != 0 {
		t.Fatal("unwritable folder was not exposed")
	}
	if result := service.OpenInstallFolder(); !result.OK || !opened {
		t.Fatal("install folder action unavailable")
	}
}

func TestUnstampedAndOldServerChecksStaySilent(t *testing.T) {
	service, core, _ := updateServiceFixture(t)
	appinfo.BuildID = ""
	if err := service.checkUpdate(t.Context()); err != nil {
		t.Fatal(err)
	}
	service.updateStatus = UpdateStatus{State: "ready", BuildID: core.updateOffer.BuildID}
	service.options.launchUpdate = func(update.Manifest) error { t.Fatal("unstamped build installed update"); return nil }
	service.installWhenIdle()
	if core.updateChecks != 0 || core.updateDownloads != 0 {
		t.Fatal("unstamped client checked updates")
	}
	appinfo.BuildID = "20261208.052100"
	service.updateStatus = UpdateStatus{State: "latest"}
	core.checkUpdateErr = update.ErrUnsupported
	if err := service.checkUpdate(t.Context()); err != nil || service.Update().State != "latest" || service.Update().Error != "" {
		t.Fatalf("old server was not silent: %v %+v", err, service.Update())
	}
}

func TestClientHealthNeedsListenersButNotConnection(t *testing.T) {
	service, core, queue := updateServiceFixture(t)
	service.updatedBuild, service.updateToken = appinfo.BuildID, "fake-health-token"
	service.updateHealthFile = update.Files(service.options.executable).Health
	core.status.Connection.Path = pathsel.PathOffline
	service.syncUpdateRepairHold()
	if !queue.updateHeld {
		t.Fatal("repairs started before health acknowledgement")
	}
	listener := core.status.Listeners["milvus"]
	listener.Listening = false
	core.status.Listeners["milvus"] = listener
	if result := service.ReadyForUpdate(); result.OK {
		t.Fatal("unready listeners passed health")
	}
	if core.Settings().UpdatedBuildID != "" {
		t.Fatal("unhealthy startup recorded success")
	}
	listener.Listening = true
	core.status.Listeners["milvus"] = listener
	healthFile := service.updateHealthFile
	if result := service.ReadyForUpdate(); !result.OK {
		t.Fatalf("offline healthy startup = %+v", result)
	}
	if token, err := update.ReadSignal(healthFile); err != nil || token != "fake-health-token" {
		t.Fatalf("health signal = %q %v", token, err)
	}
	if queue.updateHeld || core.Settings().UpdatedBuildID != appinfo.BuildID {
		t.Fatal("healthy startup did not record success or release repairs")
	}
	if result := service.DismissUpdatedBuild(); !result.OK || core.Settings().UpdatedBuildID != "" {
		t.Fatal("success notice dismissal was not saved")
	}
}

func TestNewSessionsTriggerChecksWithoutWaitingForPeriodicTimer(t *testing.T) {
	service, core, _ := updateServiceFixture(t)
	service.options.indexer = nil
	core.updateOffered = false
	core.sessionEvents, core.checkedUpdate = make(chan struct{}, 1), make(chan struct{}, 4)
	ctx, cancel := context.WithCancel(t.Context())
	service.ctx = ctx
	service.workers.Add(1)
	go service.updateLoop()
	t.Cleanup(func() { cancel(); service.workers.Wait() })
	for _, trigger := range []bool{false, true, true} {
		if trigger {
			core.sessionEvents <- struct{}{}
		}
		select {
		case <-core.checkedUpdate:
		case <-time.After(time.Second):
			t.Fatal("new-session update check was delayed")
		}
	}
	if updateCheckInterval != 15*time.Minute {
		t.Fatal("periodic check interval changed")
	}
}
