package serverui

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf16"

	"icontext/internal/config"
)

func (desktop *nativeDesktop) AllowLAN(gatewayPort, discoveryPort int) error {
	if err := config.ValidatePort("gateway", gatewayPort); err != nil {
		return err
	}
	if err := config.ValidatePort("discovery", discoveryPort); err != nil {
		return err
	}
	script := firewallScript(gatewayPort, discoveryPort)
	launcher := `$ErrorActionPreference = 'Stop'
try {
    $process = Start-Process -FilePath (Join-Path $PSHOME 'powershell.exe') -Verb RunAs -WindowStyle Hidden -PassThru -ArgumentList @('-NoLogo', '-NoProfile', '-NonInteractive', '-WindowStyle', 'Hidden', '-EncodedCommand', '` + encodePowerShell(script) + `')
    $null = $process.Handle
    $process.WaitForExit()
    exit $process.ExitCode
} catch { exit 1 }`
	executable := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	return desktop.run(executable, "-NoLogo", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encodePowerShell(launcher))
}

func firewallScript(gatewayPort, discoveryPort int) string {
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$netsh = Join-Path $env:SystemRoot 'System32\netsh.exe'
& $netsh advfirewall firewall delete rule 'name=IContext Gateway' | Out-Null
& $netsh advfirewall firewall add rule 'name=IContext Gateway' dir=in action=allow protocol=TCP localport=%d profile=private remoteip=localsubnet
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
& $netsh advfirewall firewall add rule 'name=IContext Gateway' dir=in action=allow protocol=UDP localport=%d profile=private remoteip=localsubnet
exit $LASTEXITCODE`, gatewayPort, discoveryPort)
}

func encodePowerShell(script string) string {
	words := utf16.Encode([]rune(script))
	data := make([]byte, len(words)*2)
	for index, word := range words {
		binary.LittleEndian.PutUint16(data[index*2:], word)
	}
	return base64.StdEncoding.EncodeToString(data)
}
