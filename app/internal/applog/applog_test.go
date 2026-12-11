package applog_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"icontext/internal/applog"
	"icontext/internal/config"
)

func TestTransitionsWriteOnlyOnChangeAndRedactConfigSecrets(t *testing.T) {
	settings := config.DefaultServer()
	settings.Relay.Token, settings.Relay.SecretKey = "fake-token", "fake-secret"
	settings.Milvus.Password = "fake-password"
	settings.PKI.CAKeyPEM = "-----BEGIN PRIVATE KEY-----\nFakeCAPayload\n-----END PRIVATE KEY-----"
	settings.PKI.ServerKeyPEM = "fake-server-key"
	secrets := []string{settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password, settings.PKI.CAKeyPEM, settings.PKI.ServerKeyPEM}
	var lines []string
	recorder := applog.NewRecorder(func(line string) { lines = append(lines, line) })
	recorder.Remember(secrets...)
	message := "relay error: " + strings.Join(secrets, " ")
	for range 3 {
		recorder.Change("relay", "error", message)
	}
	recorder.Change("relay", "ready", "relay logged in")
	recorder.Change("relay", "error", message)
	if len(lines) != 3 {
		t.Fatalf("transition count = %d, want 3", len(lines))
	}
	joined := strings.Join(lines, "\n")
	for _, secret := range append(secrets, "FakeCAPayload") {
		if strings.Contains(joined, secret) {
			t.Fatal("transition log exposed a config secret")
		}
	}
	if strings.Count(joined, "\n") != 2 {
		t.Fatal("transition emitted more than one line")
	}
}

func TestConcurrentTransitionsDeduplicate(t *testing.T) {
	var lines []string
	recorder := applog.NewRecorder(func(line string) { lines = append(lines, line) })
	var workers sync.WaitGroup
	for range 20 {
		workers.Go(func() { recorder.Change("health", "up", "healthy") })
	}
	workers.Wait()
	if !reflect.DeepEqual(lines, []string{"healthy"}) {
		t.Fatalf("duplicate concurrent transitions: %v", lines)
	}
}

func TestMergedTailOrdersBothFormatsAndLimitsTo200WhileOpen(t *testing.T) {
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "server.log"), filepath.Join(dir, "frp.log")}
	files := make([]*os.File, 0, len(paths))
	for _, path := range paths {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		files = append(files, file)
	}
	start := time.Date(2026, 12, 7, 12, 0, 0, 0, time.Local)
	for index := range 300 {
		when := start.Add(time.Duration(index) * time.Millisecond)
		format := "2006-01-02 15:04:05.000"
		if index%2 == 0 {
			format = "IContext Server 2006/01/02 15:04:05.000"
		}
		if _, err := fmt.Fprintf(files[index%2], "%s [%03d]\r\n", when.Format(format), index); err != nil {
			t.Fatal(err)
		}
	}
	lines, err := applog.Tail(paths...)
	if err != nil || len(lines) != 200 {
		t.Fatalf("merged tail = %d lines, %v", len(lines), err)
	}
	for index, line := range lines {
		if !strings.HasSuffix(line, fmt.Sprintf("[%03d]", index+100)) {
			t.Fatalf("tail order at %d: %s", index, line)
		}
	}
}

func TestStartupRotationThresholdAndSingleBackup(t *testing.T) {
	for _, size := range []int64{applog.MaxSize - 1, applog.MaxSize, applog.MaxSize + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) { testRotation(t, size) })
	}
}

func testRotation(t *testing.T, size int64) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.log")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".1", []byte("older backup"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := applog.Open(path, "test")
	if err != nil {
		t.Fatal(err)
	}
	file.Append("new entry")
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if size <= applog.MaxSize {
		if string(backup) != "older backup" {
			t.Fatal("rotated at or below threshold")
		}
		return
	}
	if int64(len(backup)) != size || !strings.HasPrefix(string(backup), "original") {
		t.Fatal("rotation lost the previous log")
	}
	current, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(current), "new entry") || strings.Contains(string(current), "original") {
		t.Fatal("rotated log not reopened for append")
	}
	if _, err := os.Stat(path + ".2"); !os.IsNotExist(err) {
		t.Fatal("rotation kept more than one old log")
	}
}
