package serverui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogsMergeServerAndRelayChronologically(t *testing.T) {
	service, _, _, _ := testService(t)
	if err := os.WriteFile(service.logPath, []byte("2026-12-07 12:00:00.000 [server] start\n2026-12-07 12:00:02.000 [server] healthy\n"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(service.logPath), "frp.log")
	if err := os.WriteFile(path, []byte("2026-12-07 12:00:01.000 [I] relay login fake-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	view := service.Logs()
	if view.Error != "" || len(view.Lines) != 3 || !strings.Contains(view.Lines[1], "relay login [redacted]") || !strings.Contains(view.Lines[2], "healthy") {
		t.Fatal("server panel did not merge both logs by time")
	}
}

func TestLogsReturnLast200LinesWhileWriterIsOpen(t *testing.T) {
	service, _, _, _ := testService(t)
	file, err := os.OpenFile(service.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for index := range 250 {
		if _, err := fmt.Fprintf(file, "%03d %s fake-secret\r\n", index, strings.Repeat("log", 80)); err != nil {
			t.Fatal(err)
		}
	}
	view := service.Logs()
	if view.Error != "" || len(view.Lines) != 200 || !strings.HasPrefix(view.Lines[0], "050 ") || !strings.HasPrefix(view.Lines[199], "249 ") {
		t.Fatalf("wrong tail: %d lines, error=%s", len(view.Lines), view.Error)
	}
	if strings.Contains(strings.Join(view.Lines, ""), "fake-secret") || strings.Contains(view.Lines[0], "\r") {
		t.Fatal("log tail leaked secret or retained CRLF")
	}
	if _, err := file.WriteString("partial final line"); err != nil {
		t.Fatal(err)
	}
	view = service.Logs()
	if len(view.Lines) != 200 || view.Lines[199] != "partial final line" {
		t.Fatal("unterminated final line was lost")
	}
}

func TestLogsHandleMissingEmptyAndUnreadableFiles(t *testing.T) {
	service, _, _, _ := testService(t)
	if view := service.Logs(); view.Error != "" || len(view.Lines) != 0 || view.Lines == nil {
		t.Fatal("missing log is not an empty JSON array")
	}
	if err := os.WriteFile(service.logPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if view := service.Logs(); view.Error != "" || len(view.Lines) != 0 {
		t.Fatal("empty log failed")
	}
	service.logPath = t.TempDir()
	if service.Logs().Error == "" {
		t.Fatal("unreadable log did not return an error")
	}
}

func TestLogsRedactPrivateKeyLinesAndReplacedSecrets(t *testing.T) {
	service, core, _, _ := testService(t)
	core.settings.PKI.CAKeyPEM = "-----BEGIN PRIVATE KEY-----\nFakePrivateKeyPayload\n-----END PRIVATE KEY-----"
	service.Settings()
	if err := os.WriteFile(service.logPath, []byte(core.settings.PKI.CAKeyPEM+"\nfake-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	update := updateFor(core.Settings())
	token := "replacement-token"
	update.RelayToken = &token
	if result := service.SaveSettings(update); !result.OK {
		t.Fatalf("secret replacement: %+v", result)
	}
	view := service.Logs()
	joined := strings.Join(view.Lines, "\n")
	if strings.Contains(joined, "FakePrivateKeyPayload") || strings.Contains(joined, "fake-token") {
		t.Fatal("log tail exposed a PEM body line or an old secret")
	}
}
