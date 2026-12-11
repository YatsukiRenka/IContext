package headless

import (
	"bytes"
	"context"
	"encoding/base64"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"icontext/internal/clientapp"
	"icontext/internal/config"
	"icontext/internal/registry"
	"icontext/internal/serverapp"
)

type protector struct{}

func (protector) Protect(data []byte) ([]byte, error) {
	return []byte(base64.StdEncoding.EncodeToString(data)), nil
}
func (protector) Unprotect(data []byte) ([]byte, error) {
	return base64.StdEncoding.DecodeString(string(data))
}

func TestPairingScriptingFlagsAndSecretEnvironment(t *testing.T) {
	setSecrets(t)
	root := t.TempDir()
	serverDir, clientDir := filepath.Join(root, "server data"), filepath.Join(root, "client data")
	pairPath := filepath.Join(root, "test-laptop.icontext-pair")
	var output bytes.Buffer
	args := []string{"-headless", "-data", serverDir, "-set-relay", "127.0.0.1:7000", "-set-milvus-user", "fake-user", "-add-client", "test-laptop", "-out", pairPath}
	if err := RunServer(context.Background(), args, &output, serverapp.Options{Protector: protector{}}); err != nil {
		t.Fatal(err)
	}
	settings, err := config.LoadServer(serverDir, protector{})
	if err != nil {
		t.Fatal(err)
	}
	if settings.Relay.Addr != "127.0.0.1" || settings.Relay.Port != 7000 || !settings.Relay.Enabled || settings.Relay.Token != "fake-environment-token" || settings.Relay.SecretKey != "fake-environment-secret" || settings.Milvus.User != "fake-user" || settings.Milvus.Password != "fake-environment-password" {
		t.Fatal("scripting settings not persisted")
	}
	args = []string{"-headless", "-data", clientDir, "-import", pairPath}
	if err := RunClient(context.Background(), args, &output, clientapp.Options{Protector: protector{}}); err != nil {
		t.Fatal(err)
	}
	client, err := config.LoadClient(clientDir, protector{})
	if err != nil {
		t.Fatal(err)
	}
	if client.ServerID == "" || client.Relay.Token != settings.Relay.Token || client.Milvus.Password != settings.Milvus.Password {
		t.Fatal("pairing import failed")
	}
	if strings.Contains(output.String(), "headless started") {
		t.Fatal("one-shot command started listeners")
	}
	for _, secret := range []string{settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password, settings.PKI.CAKeyPEM, client.ClientKeyPEM} {
		if strings.Contains(output.String(), secret) {
			t.Fatal("command printed a secret")
		}
	}
}

func TestExportFailureRemovesNewRegistryEntry(t *testing.T) {
	setSecrets(t)
	root := t.TempDir()
	dir := filepath.Join(root, "data")
	args := []string{"-headless", "-data", dir, "-set-relay", "127.0.0.1:7000", "-set-milvus-user", "fake-user", "-add-client", "unexported-client", "-out", root}
	if err := RunServer(context.Background(), args, &bytes.Buffer{}, serverapp.Options{Protector: protector{}}); err == nil {
		t.Fatal("export to directory succeeded")
	}
	clients, err := registry.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(clients.List()) != 0 {
		t.Fatal("failed export left an authorized client")
	}
}

func TestHeadlessCoresRunUntilTimeout(t *testing.T) {
	clearSecrets(t)
	root := t.TempDir()
	serverDir := filepath.Join(root, "server")
	settings := config.DefaultServer()
	settings.GatewayPort, settings.LANEnabled, settings.Targets = freePort(t), false, map[string]string{}
	if err := config.SaveServer(serverDir, settings, protector{}); err != nil {
		t.Fatal(err)
	}
	var serverOutput bytes.Buffer
	if err := RunServer(context.Background(), []string{"-headless", "-data", serverDir, "-timeout=50ms"}, &serverOutput, serverapp.Options{Protector: protector{}}); err != nil {
		t.Fatal(err)
	}
	var clientOutput bytes.Buffer
	if err := RunClient(context.Background(), []string{"-headless", "-data", filepath.Join(root, "client"), "-timeout=50ms"}, &clientOutput, clientapp.Options{Protector: protector{}}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, output string }{{"IContext Server", serverOutput.String()}, {"IContext Client", clientOutput.String()}} {
		if !strings.Contains(test.output, `"app":"`+test.name+`"`) || !strings.Contains(test.output, "headless stopped: context deadline exceeded") || !strings.Contains(test.output, `"running":true`) {
			t.Fatal("missing core lifecycle status")
		}
	}
}

func TestFlagsRejectMissingOutputsAndSecretFlags(t *testing.T) {
	for _, args := range [][]string{
		{"-headless", "-add-client", "test"},
		{"-headless", "-out", "test.icontext-pair"},
		{"-headless", "-set-relay", "invalid"},
		{"-headless", "-timeout=-1s"},
		{"-headless", "-frp-token", "fake-secret"},
		{"-headless", "-frp-secret", "fake-secret"},
		{"-headless", "-milvus-password", "fake-secret"},
	} {
		if _, err := parseServer(args, &bytes.Buffer{}); err == nil {
			t.Fatal("invalid flags accepted")
		}
	}
	if _, err := parseClient([]string{"-headless", "-timeout=-1s"}, &bytes.Buffer{}); err == nil {
		t.Fatal("negative timeout accepted")
	}
}

func TestRequestedAndHelp(t *testing.T) {
	for _, test := range []struct {
		args []string
		want bool
	}{
		{nil, false}, {[]string{"-minimized"}, false}, {[]string{"-headless"}, true},
		{[]string{"--headless=true"}, true}, {[]string{"-headless=false"}, false},
		{[]string{"--", "-headless"}, false}, {[]string{"-headless=invalid"}, true},
	} {
		if Requested(test.args) != test.want {
			t.Fatalf("headless dispatch mismatch: %v", test.args)
		}
	}
	if err := RunServer(context.Background(), []string{"-headless", "-h"}, &bytes.Buffer{}, serverapp.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := RunClient(context.Background(), []string{"-headless", "-h"}, &bytes.Buffer{}, clientapp.Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestMonitorLogsOnlyChanges(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2100*time.Millisecond)
	defer cancel()
	var output bytes.Buffer
	if err := monitor(ctx, "Test", func() any { return "same" }, &output); err != nil {
		t.Fatal(err)
	}
	if strings.Count(output.String(), `"status":"same"`) != 1 {
		t.Fatal("unchanged status logged repeatedly")
	}
}

func setSecrets(t *testing.T) {
	t.Helper()
	t.Setenv("ICONTEXT_FRP_TOKEN", "fake-environment-token")
	t.Setenv("ICONTEXT_FRP_SECRET", "fake-environment-secret")
	t.Setenv("ICONTEXT_MILVUS_PASSWORD", "fake-environment-password")
}

func clearSecrets(t *testing.T) {
	t.Helper()
	for _, name := range []string{"ICONTEXT_FRP_TOKEN", "ICONTEXT_FRP_SECRET", "ICONTEXT_MILVUS_PASSWORD"} {
		value, exists := os.LookupEnv(name)
		os.Unsetenv(name)
		t.Cleanup(func() {
			if exists {
				os.Setenv(name, value)
			} else {
				os.Unsetenv(name)
			}
		})
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}
