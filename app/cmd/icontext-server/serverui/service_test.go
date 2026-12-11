package serverui

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddClientExportsOnlyThroughNativeSave(t *testing.T) {
	service, core, desktop, _ := testService(t)
	desktop.path = strings.TrimSuffix(desktop.path, ".icontext-pair")
	result := service.AddClient(" laptop ")
	if !result.OK || result.Filename != "laptop.icontext-pair" || desktop.filename != result.Filename {
		t.Fatalf("export result: %+v; dialog filename: %s", result, desktop.filename)
	}
	if core.adds != 1 || desktop.writtenPath != desktop.path+".icontext-pair" || string(desktop.writtenData) != "fake-pairing-private-material" {
		t.Fatal("pairing bytes were not saved through the native adapter")
	}
	data, err := json.Marshal(result)
	if err != nil || strings.Contains(string(data), "private-material") {
		t.Fatal("pairing secrets exposed in binding result")
	}
}

func TestAddClientRejectsNameDuplicateAndMissingPairingSettings(t *testing.T) {
	service, core, desktop, _ := testService(t)
	result := service.AddClient("../bad")
	assertFailure(t, result, "validation")
	if result.Fields["name"] != "name" {
		t.Fatal("name error not attached to field")
	}
	if !service.AddClient("laptop").OK {
		t.Fatal("first client failed")
	}
	desktop.filename = ""
	result = service.AddClient("LAPTOP")
	assertFailure(t, result, "validation")
	if result.Fields["name"] != "duplicate" || desktop.filename != "" || core.adds != 1 {
		t.Fatal("duplicate name reached native dialog or core")
	}
	core.settings.Milvus.Password = ""
	assertFailure(t, service.AddClient("another"), "pairing_settings")
	if desktop.filename != "" || core.adds != 1 {
		t.Fatal("unconfigured pairing reached native dialog or core")
	}
}

func TestAddClientCancellationAndFailures(t *testing.T) {
	for _, mode := range []string{"cancel", "dialog", "core", "write", "rollback"} {
		t.Run(mode, func(t *testing.T) {
			service, core, desktop, _ := testService(t)
			switch mode {
			case "cancel":
				desktop.path = ""
			case "dialog":
				desktop.dialogErr = fakeError
			case "core":
				core.addErr = fakeError
			case "write":
				desktop.writeErr = fakeError
			case "rollback":
				desktop.writeErr = fakeError
				core.removeErr = errors.New("fake rollback failure")
			}
			result := service.AddClient("laptop")
			checkExportFailure(t, mode, result, core, desktop)
		})
	}
}

func checkExportFailure(t *testing.T, mode string, result Result, core *fakeCore, desktop *fakeDesktop) {
	t.Helper()
	if mode == "cancel" {
		if !result.Cancelled || core.adds != 0 {
			t.Fatal("cancelled dialog changed the registry")
		}
		return
	}
	code := map[string]string{"dialog": "dialog", "core": "add_client", "write": "export", "rollback": "export"}[mode]
	assertFailure(t, result, code)
	if mode == "dialog" && core.adds != 0 {
		t.Fatal("failed dialog created a client")
	}
	if mode == "core" && desktop.writtenPath != "" {
		t.Fatal("failed creation wrote a file")
	}
	if mode == "write" && (len(core.Clients()) != 0 || len(core.removed) != 1) {
		t.Fatal("failed file save left an authorized client")
	}
	if mode == "rollback" && !strings.Contains(result.Error, "fake rollback failure") {
		t.Fatal("rollback failure was lost")
	}
}

func TestClientControlsCallCoreAndReportFailures(t *testing.T) {
	service, core, _, _ := testService(t)
	for _, enabled := range []bool{false, true} {
		if !service.SetClientEnabled("fingerprint", enabled).OK || core.enabledID != "fingerprint" || core.enabled != enabled {
			t.Fatal("client authorization was not delegated")
		}
	}
	if !service.RemoveClient("fingerprint").OK || len(core.removed) != 1 || core.removed[0] != "fingerprint" {
		t.Fatal("client deletion was not delegated")
	}
	core.enableErr, core.removeErr = fakeError, fakeError
	assertFailure(t, service.SetClientEnabled("fingerprint", false), "client_update")
	assertFailure(t, service.RemoveClient("fingerprint"), "client_remove")
}

func TestDesktopActionsUseConfiguredPortsAndFixedDestinations(t *testing.T) {
	service, core, desktop, _ := testService(t)
	core.settings.GatewayPort, core.settings.DiscoveryPort = 28000, 28001
	if !service.AllowLAN().OK || len(desktop.firewallPorts) != 2 || desktop.firewallPorts[0] != 28000 || desktop.firewallPorts[1] != 28001 {
		t.Fatal("firewall action did not use current ports")
	}
	if !service.OpenGrafana().OK || desktop.url != "http://127.0.0.1:3000" {
		t.Fatal("Grafana action opened a different URL")
	}
	if !service.OpenLogs().OK || desktop.directory != filepath.Dir(service.logPath) {
		t.Fatal("log action opened a different directory")
	}
	desktop.actionErr = fakeError
	assertFailure(t, service.AllowLAN(), "firewall")
	assertFailure(t, service.OpenGrafana(), "open_grafana")
	assertFailure(t, service.OpenLogs(), "open_logs")
}

func TestActionErrorsAndLogsNeverEchoSecrets(t *testing.T) {
	service, core, desktop, output := testService(t)
	settings := core.Settings()
	secrets := []string{settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password, settings.Embedding.APIKey, settings.PKI.CAKeyPEM, settings.PKI.ServerKeyPEM}
	desktop.actionErr = errors.New(strings.Join(secrets, " "))
	result := service.OpenGrafana()
	for _, secret := range secrets {
		if strings.Contains(result.Error, secret) || strings.Contains(output.String(), secret) {
			t.Fatal("secret echoed by action failure")
		}
	}
}
