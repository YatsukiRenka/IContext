package serverui

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestFirewallUsesSingleElevationAndPrivateSubnetRules(t *testing.T) {
	calls := 0
	desktop := &nativeDesktop{run: func(executable string, args ...string) error {
		calls++
		if !strings.HasSuffix(strings.ToLower(executable), `system32\windowspowershell\v1.0\powershell.exe`) {
			t.Fatalf("unexpected helper: %s", executable)
		}
		if len(args) != 7 || args[5] != "-EncodedCommand" || args[4] != "Hidden" {
			t.Fatalf("unexpected helper arguments: %v", args)
		}
		launcher := decodePowerShell(t, args[6])
		if strings.Count(launcher, "-Verb RunAs") != 1 || !strings.Contains(launcher, "$process.WaitForExit()") || !strings.Contains(launcher, "exit $process.ExitCode") {
			t.Fatal("helper does not elevate once and wait for the result")
		}
		if !strings.Contains(launcher, encodePowerShell(firewallScript(28000, 28001))) {
			t.Fatal("helper lost the firewall commands")
		}
		return nil
	}}
	if err := desktop.AllowLAN(28000, 28001); err != nil || calls != 1 {
		t.Fatalf("firewall helper: %v; calls=%d", err, calls)
	}
	script := firewallScript(28000, 28001)
	for _, want := range []string{"firewall delete rule 'name=IContext Gateway'", "protocol=TCP localport=28000", "protocol=UDP localport=28001"} {
		if !strings.Contains(script, want) {
			t.Fatalf("missing command: %s", want)
		}
	}
	if strings.Index(script, "firewall delete") > strings.Index(script, "firewall add") || strings.Count(script, "profile=private remoteip=localsubnet") != 2 {
		t.Fatal("firewall command ordering or scope is unsafe")
	}
}

func TestFirewallRejectsInvalidPortsAndReportsRunnerFailure(t *testing.T) {
	calls := 0
	desktop := &nativeDesktop{run: func(string, ...string) error { calls++; return fakeError }}
	if desktop.AllowLAN(0, 27201) == nil || desktop.AllowLAN(27200, 65536) == nil || calls != 0 {
		t.Fatal("invalid port reached the OS runner")
	}
	if desktop.AllowLAN(27200, 27201) == nil || calls != 1 {
		t.Fatal("runner failure was hidden")
	}
}

func decodePowerShell(t *testing.T, encoded string) string {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	words := make([]uint16, len(data)/2)
	for index := range words {
		words[index] = binary.LittleEndian.Uint16(data[index*2:])
	}
	return string(utf16.Decode(words))
}
