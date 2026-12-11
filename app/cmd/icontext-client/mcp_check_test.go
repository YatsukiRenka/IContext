package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"icontext/internal/config"
	"icontext/internal/indexer"
	"icontext/internal/mcpreg"
)

type countingMCPRunner struct {
	calls     atomic.Int32
	listCalls atomic.Int32
}

type countedRegistration struct {
	*mcpreg.Registrar
	checks atomic.Int32
}

func (registrar *countedRegistration) Check(settings config.Client) mcpreg.Status {
	status := registrar.Registrar.Check(settings)
	registrar.checks.Add(1)
	return status
}

func TestMCPCommandsRefusedWhileIndexRunningOrQueued(t *testing.T) {
	for _, status := range []indexer.Status{
		{State: indexer.Starting}, {State: indexer.Indexing}, {State: indexer.Done, Queue: []string{"pending"}},
	} {
		t.Run(status.State, func(t *testing.T) {
			service, _, _, _, _ := fakeClientService()
			runner := &countingMCPRunner{}
			service.options.mcp = mcpreg.New(runner)
			service.options.indexer = &fakeIndexer{status: status}
			for _, action := range []func(context.Context) MCPResult{service.CheckMCPConnection, service.RegisterMCP, service.RemoveMCP} {
				result := action(t.Context())
				if result.OK || !strings.Contains(result.Error, "\u7d22\u5f15") || result.MCP.LastCheckedAt != nil {
					t.Fatalf("MCP action not refused: %+v", result)
				}
			}
			if runner.calls.Load() != 0 {
				t.Fatal("blocked MCP action invoked CLI")
			}
		})
	}
}

func TestOnlyExplicitConnectionTestChangesHealthAndTime(t *testing.T) {
	service, _, _, _, _ := fakeClientService()
	runner := &countingMCPRunner{}
	service.options.mcp = mcpreg.New(runner)
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	service.refreshMCP(t.Context())
	if status := service.Status().MCP; status.State != mcpreg.Missing || status.Connected || status.LastCheckedAt != nil || runner.calls.Load() != 0 {
		t.Fatalf("background check changed health: %+v", status)
	}
	before := time.Now()
	result := service.CheckMCPConnection(t.Context())
	if !result.OK || result.MCP.LastCheckedAt == nil || result.MCP.LastCheckedAt.Before(before) || result.MCP.ConnectionState != mcpreg.Connected || runner.calls.Load() != 1 {
		t.Fatalf("explicit check did not record result: %+v", result)
	}
	service.refreshMCP(t.Context())
	if after := service.Status().MCP; after.LastCheckedAt == nil || !after.LastCheckedAt.Equal(*result.MCP.LastCheckedAt) || runner.calls.Load() != 1 {
		t.Fatal("background check reran connection test or changed test time")
	}
}

func TestExplicitConnectionSuccessSurvivesReadOnlyRefresh(t *testing.T) {
	service, _, mcp, _, _ := fakeClientService()
	service.refreshMCP(t.Context())
	if status := service.Status().MCP; status.State != mcpreg.Registered || status.Connected || status.LastCheckedAt != nil {
		t.Fatalf("registration implies health: %+v", status)
	}
	result := service.CheckMCPConnection(t.Context())
	if !result.OK || !result.MCP.Connected || result.MCP.LastCheckedAt == nil {
		t.Fatalf("explicit health = %+v", result)
	}
	service.refreshMCP(t.Context())
	if status := service.Status().MCP; !status.Connected || !status.LastCheckedAt.Equal(*result.MCP.LastCheckedAt) {
		t.Fatalf("read-only refresh lost explicit health: %+v", status)
	}
	mcp.status = mcpreg.Status{State: mcpreg.Stale, Registered: true}
	service.refreshMCP(t.Context())
	if status := service.Status().MCP; status.State != mcpreg.Stale || status.Connected {
		t.Fatal("stale registration retained current healthy state")
	}
	result = service.RegisterMCP(t.Context())
	if !result.OK || result.MCP.Connected || result.MCP.LastCheckedAt == nil || result.MCP.ConnectionState != "" {
		t.Fatal("registration synthesized connection health or lost last test time")
	}
}

func TestFailedExplicitCheckKeepsRegistrationAndRecordsTime(t *testing.T) {
	service, core, mcp, _, _ := fakeClientService()
	mcp.status = mcpreg.Status{State: mcpreg.Failed, Registered: true, LastError: "fake failure " + core.settings.Milvus.Password}
	result := service.CheckMCPConnection(t.Context())
	if result.OK || result.MCP.State != mcpreg.Registered || result.MCP.ConnectionState != mcpreg.Failed || result.MCP.Connected || result.MCP.LastCheckedAt == nil {
		t.Fatalf("explicit failure replaced registration or lost time: %+v", result)
	}
	assertNoSecrets(t, result, core.settings)
	service.refreshMCP(t.Context())
	status := service.Status().MCP
	if status.State != mcpreg.Registered || status.ConnectionState != mcpreg.Failed || status.Connected || !status.LastCheckedAt.Equal(*result.MCP.LastCheckedAt) {
		t.Fatal("read-only refresh changed explicit failed result")
	}
	assertNoSecrets(t, status, core.settings)
}

func TestRegisterAndRemoveNeverAutomaticallyTestConnection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	service, _, _, _, _ := fakeClientService()
	runner := &countingMCPRunner{}
	service.options.mcp = mcpreg.New(runner)
	for _, action := range []func(context.Context) MCPResult{service.RegisterMCP, service.RemoveMCP} {
		result := action(t.Context())
		if !result.OK || result.MCP.LastCheckedAt != nil || result.MCP.Connected {
			t.Fatalf("registration action synthesized connection health: %+v", result)
		}
	}
	if runner.calls.Load() != 4 || runner.listCalls.Load() != 0 {
		t.Fatal("register/remove did not use expected CLI commands or ran a health check")
	}
	service.CheckMCPConnection(t.Context())
	if runner.listCalls.Load() != 1 {
		t.Fatal("explicit connection test did not run mcp list once")
	}
}

func (runner *countingMCPRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	runner.calls.Add(1)
	if len(args) == 2 && args[0] == "mcp" && args[1] == "list" {
		runner.listCalls.Add(1)
	}
	return []byte("claude-context: cmd /c npx -y fake - Connected"), nil
}

func TestPeriodicMCPRefreshNeverStartsProcess(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	service, _, _, _, _ := fakeClientService()
	runner := &countingMCPRunner{}
	registrar := &countedRegistration{Registrar: mcpreg.New(runner)}
	service.options.mcp = registrar
	ctx, cancel := context.WithCancel(t.Context())
	service.ctx = ctx
	service.workers.Add(1)
	go service.checkLoop(time.Millisecond, service.refreshMCP)
	for deadline := time.Now().Add(time.Second); registrar.checks.Load() < 3 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	cancel()
	service.workers.Wait()
	if registrar.checks.Load() < 3 {
		t.Fatal("periodic registration check never repeated")
	}
	if calls := runner.calls.Load(); calls != 0 {
		t.Fatalf("background refresh started %d processes", calls)
	}
	if service.Status().MCP.State == "checking" {
		t.Fatal("periodic registration refresh never ran")
	}
}
