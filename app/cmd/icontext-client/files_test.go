package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"icontext/internal/gui"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestPairingFileReadsOnlyAllowedSizedTransferFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.icontext-pair")
	if err := os.WriteFile(path, []byte("fake-pair"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := readPairingFile(path)
	if err != nil || string(data) != "fake-pair" {
		t.Fatalf("read pair = %q, %v", data, err)
	}
	if _, err := readPairingFile(filepath.Join(dir, "not-a-pair.txt")); err == nil {
		t.Fatal("non-pairing file accepted")
	}
	for _, content := range [][]byte{{}, bytes.Repeat([]byte{'x'}, maxPairingSize+1)} {
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readPairingFile(path); err == nil {
			t.Fatal("invalid pairing file size accepted")
		}
	}
}

func TestLogTailReadsWhileWriterOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.log")
	log, err := openClientLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	for index := range 215 {
		log.Append(strings.Repeat("x", index+1))
	}
	lines, err := tailLogFiles(path, filepath.Join(t.TempDir(), "absent.log"))
	if err != nil || len(lines) != 200 || !strings.HasSuffix(lines[len(lines)-1], strings.Repeat("x", 215)) {
		t.Fatalf("tail count = %d, error = %v", len(lines), err)
	}
}

func TestLogTailKeeps200LongLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long.log")
	line := strings.Repeat("x", 3000)
	if err := os.WriteFile(path, []byte(strings.Repeat(line+"\n", 220)), 0600); err != nil {
		t.Fatal(err)
	}
	lines, err := tailLogFile(path)
	if err != nil || len(lines) != 200 || lines[0] != line || lines[199] != line {
		t.Fatalf("long log tail count = %d, error = %v", len(lines), err)
	}
}

func TestStartupFailureLeavesClientWindowServiceAvailable(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	core.status.Running, core.status.Connection.Path = false, "offline"
	core.startErr = errors.New("fake local port conflict")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := service.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal("core startup failure must not prevent GUI startup")
	}
	defer service.ServiceShutdown()
	if status := service.Status(); status.Tray != "offline" || status.LastError != "fake local port conflict" {
		t.Fatalf("failed startup status = %+v", status)
	}
	if response := service.Settings(); response.Error != "" || response.Settings.MilvusPort != 19530 {
		t.Fatal("settings unavailable after startup failure")
	}
}

func TestGUIFlagsAndHelpWithoutNativeStartup(t *testing.T) {
	options, err := parseGUIOptions([]string{"-minimized", "-data", "test-data"}, io.Discard)
	if err != nil || !options.minimized || options.dataDir != "test-data" {
		t.Fatalf("flags = %+v, %v", options, err)
	}
	for _, args := range [][]string{{"-timeout=1s"}, {"-unknown"}, {"extra"}} {
		if _, err := parseGUIOptions(args, io.Discard); err == nil {
			t.Fatalf("invalid flags accepted: %v", args)
		}
	}
	if err := runClientGUI([]string{"-help"}, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateHelperDispatchIsExplicit(t *testing.T) {
	for _, argument := range []string{"-update-helper", "--update-helper", "-update-helper=true"} {
		if !updateHelperRequested([]string{argument}) {
			t.Fatalf("helper flag %q was not recognized", argument)
		}
	}
	for _, args := range [][]string{{}, {"-updated-build=20261208.010203"}, {"-update-helper=false"}} {
		if updateHelperRequested(args) {
			t.Fatalf("normal launch selected helper mode: %v", args)
		}
	}
}

type fakeClientTray struct {
	states chan gui.State
}

func (tray *fakeClientTray) SetState(state gui.State, _ string) error {
	tray.states <- state
	return nil
}

func TestServiceLifecycleWithFakeCoreAndTray(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	tray := &fakeClientTray{states: make(chan gui.State, 10)}
	service.tray = tray
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := service.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	select {
	case state := <-tray.states:
		if state != gui.OK {
			t.Fatalf("tray = %s", state)
		}
	case <-time.After(time.Second):
		t.Fatal("tray was not updated")
	}
	if err := service.ServiceShutdown(); err != nil || !core.stopped {
		t.Fatalf("shutdown = %v, stopped = %v", err, core.stopped)
	}
}
