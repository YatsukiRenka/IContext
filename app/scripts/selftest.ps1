# Requires Windows PowerShell 5.1. Run manually against the existing stack and relay.
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][ValidateNotNullOrEmpty()][string]$SecretsFile,
    [Parameter(Mandatory = $true)][ValidateNotNullOrEmpty()][string]$RelayAddress,
    [ValidateRange(15, 600)][int]$TimeoutSeconds = 90,
    [string]$LANAddress = ''
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
# Local checks must not go through the system proxy.
[System.Net.WebRequest]::DefaultWebProxy = $null

function Read-TestSecrets {
    param([string]$Path)

    $required = @('FRP_TOKEN', 'FRP_STCP_SECRET', 'MILVUS_USER', 'MILVUS_PASSWORD')
    $values = @{}
    try {
        $lines = [System.IO.File]::ReadAllLines($Path)
    } catch {
        throw 'Unable to read the secrets file.'
    }
    $lineNumber = 0
    foreach ($line in $lines) {
        $lineNumber++
        if ([string]::IsNullOrWhiteSpace($line) -or $line.TrimStart().StartsWith('#')) {
            continue
        }
        $separator = $line.IndexOf('=')
        if ($separator -lt 1) {
            throw ('Invalid secrets entry at line {0}.' -f $lineNumber)
        }
        $key = $line.Substring(0, $separator).Trim()
        if ($required -notcontains $key -or $values.ContainsKey($key)) {
            throw ('Unknown or duplicate secrets key at line {0}.' -f $lineNumber)
        }
        $values[$key] = $line.Substring($separator + 1)
    }
    foreach ($key in $required) {
        if (-not $values.ContainsKey($key) -or $values[$key].Length -eq 0) {
            throw ('Missing required secrets key: {0}.' -f $key)
        }
    }
    return $values
}

function Write-JsonFile {
    param([string]$Path, [object]$Value)

    $json = ConvertTo-Json -InputObject $Value -Depth 20
    [System.IO.File]::WriteAllText($Path, $json, (New-Object System.Text.UTF8Encoding($false)))
}

function Invoke-Go {
    param([string[]]$Arguments)

    & go @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw ('Go build failed with exit code {0}.' -f $LASTEXITCODE)
    }
}

function ConvertTo-NativeArgument {
    param([AllowEmptyString()][string]$Value)

    if ($Value.Length -gt 0 -and $Value -notmatch '[\s"]') {
        return $Value
    }
    $escaped = [regex]::Replace($Value, '(\\*)"', '$1$1\"')
    $escaped = [regex]::Replace($escaped, '(\\+)$', '$1$1')
    return '"' + $escaped + '"'
}

function Start-Core {
    param(
        [string]$Executable,
        [string[]]$Arguments,
        [string]$LogPrefix,
        [hashtable]$EnvironmentValues
    )

    $saved = @{}
    try {
        foreach ($name in $EnvironmentValues.Keys) {
            $saved[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
            [Environment]::SetEnvironmentVariable($name, $EnvironmentValues[$name], 'Process')
        }
        $argumentLine = ($Arguments | ForEach-Object { ConvertTo-NativeArgument -Value $_ }) -join ' '
        $parameters = @{
            FilePath = $Executable
            ArgumentList = $argumentLine
            WorkingDirectory = $projectRoot
            WindowStyle = 'Hidden'
            PassThru = $true
            RedirectStandardOutput = $LogPrefix + '.stdout.log'
            RedirectStandardError = $LogPrefix + '.stderr.log'
        }
        $process = Start-Process @parameters
        $null = $process.Handle
        return $process
    } finally {
        foreach ($name in $saved.Keys) {
            [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process')
        }
    }
}

function Stop-Core {
    param([System.Diagnostics.Process]$Process)

    if ($null -eq $Process) {
        return
    }
    try {
        if (-not $Process.HasExited) {
            $Process.Kill()
        }
        $Process.WaitForExit()
    } finally {
        $Process.Dispose()
    }
}

function Invoke-OneShot {
    param([string]$Executable, [string[]]$Arguments, [string]$LogPrefix, [hashtable]$EnvironmentValues)

    $process = Start-Core -Executable $Executable -Arguments $Arguments -LogPrefix $LogPrefix -EnvironmentValues $EnvironmentValues
    try {
        if (-not $process.WaitForExit(30000)) {
            throw 'Pairing command timed out. See the test logs.'
        }
        $process.WaitForExit()
        if ($process.ExitCode -ne 0) {
            throw ('Pairing command failed with exit code {0}. See the test logs.' -f $process.ExitCode)
        }
    } finally {
        Stop-Core -Process $process
    }
}

function Assert-FreePorts {
    foreach ($port in @(27290, 19532, 8092, 27292)) {
        $listener = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, $port)
        try {
            $listener.Start()
        } catch {
            throw ('Self-test TCP port {0} is occupied.' -f $port)
        } finally {
            $listener.Stop()
        }
    }
    $udp = New-Object System.Net.Sockets.UdpClient
    try {
        $udp.Client.Bind((New-Object System.Net.IPEndPoint([System.Net.IPAddress]::Loopback, 27291)))
    } catch {
        throw 'Self-test UDP port 27291 is occupied.'
    } finally {
        $udp.Close()
    }
}

function Get-LANIPv4 {
    foreach ($device in [System.Net.NetworkInformation.NetworkInterface]::GetAllNetworkInterfaces()) {
        if ($device.OperationalStatus -ne [System.Net.NetworkInformation.OperationalStatus]::Up) {
            continue
        }
        foreach ($unicast in $device.GetIPProperties().UnicastAddresses) {
            $address = $unicast.Address
            if ($address.AddressFamily -eq [System.Net.Sockets.AddressFamily]::InterNetwork -and
                -not [System.Net.IPAddress]::IsLoopback($address) -and
                -not $address.ToString().StartsWith('169.254.')) {
                return $address.ToString()
            }
        }
    }
    throw 'No active LAN IPv4 address found. Supply -LANAddress with a non-loopback IPv4 address.'
}

function Get-ClientPath {
    param([string]$LogPath)

    try {
        # The running app holds the log open for writing, so read with FileShare.ReadWrite.
        $stream = New-Object System.IO.FileStream($LogPath, 'Open', 'Read', 'ReadWrite')
        try { $lines = (New-Object System.IO.StreamReader($stream)).ReadToEnd() -split "`r?`n" } finally { $stream.Dispose() }
        for ($index = $lines.Length - 1; $index -ge 0; $index--) {
            $start = $lines[$index].IndexOf('{"app":"IContext Client"')
            if ($start -ge 0) {
                $state = ConvertFrom-Json -InputObject $lines[$index].Substring($start)
                return [string]$state.status.connection.path
            }
        }
    } catch {
        return ''
    }
    return ''
}

function Test-ForwardedServices {
    param([hashtable]$Secrets)

    try {
        $health = Invoke-WebRequest -UseBasicParsing -Uri 'http://127.0.0.1:8092/health' -Method Get -TimeoutSec 2
        if ([int]$health.StatusCode -ne 200) {
            return $false
        }
        $headers = @{ Authorization = 'Bearer ' + $Secrets['MILVUS_USER'] + ':' + $Secrets['MILVUS_PASSWORD'] }
        $result = Invoke-RestMethod -Uri 'http://127.0.0.1:19532/v2/vectordb/collections/list' -Method Post -Headers $headers -ContentType 'application/json' -Body '{}' -TimeoutSec 2
        return [int]$result.code -eq 0
    } catch {
        return $false
    }
}

function Wait-Forwarding {
    param([string]$Path, [System.Diagnostics.Process]$Server, [System.Diagnostics.Process]$Client, [hashtable]$Secrets)

    $deadline = [DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
    while ([DateTime]::UtcNow -lt $deadline) {
        if ($Server.HasExited -or $Client.HasExited) {
            throw 'A self-test app exited early. See the test logs.'
        }
        $currentPath = Get-ClientPath -LogPath (Join-Path $testRoot 'client.stderr.log')
        if ($currentPath -eq $Path -and (Test-ForwardedServices -Secrets $Secrets)) {
            Write-Host ('{0} path: TEI HTTP 200 and Milvus code 0 passed.' -f $Path.ToUpperInvariant())
            return
        }
        Start-Sleep -Milliseconds 500
    }
    throw ('The {0} path and forwarded health checks did not pass within {1} seconds. See the test logs.' -f $Path, $TimeoutSeconds)
}

$projectRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$testRoot = Join-Path (Join-Path $projectRoot 'build') ('selftest-' + [Guid]::NewGuid().ToString('N'))
$serverData = Join-Path $testRoot 'server-data'
$clientData = Join-Path $testRoot 'client-data'
$serverExe = Join-Path $testRoot 'icontext-server.exe'
$clientExe = Join-Path $testRoot 'icontext-client.exe'
$pairFile = Join-Path $testRoot 'selftest.icontext-pair'
$serverProcess, $clientProcess = $null, $null
$secrets = Read-TestSecrets -Path ([System.IO.Path]::GetFullPath($SecretsFile))
$environmentValues = @{
    ICONTEXT_FRP_TOKEN = $secrets['FRP_TOKEN']
    ICONTEXT_FRP_SECRET = $secrets['FRP_STCP_SECRET']
    ICONTEXT_MILVUS_PASSWORD = $secrets['MILVUS_PASSWORD']
}

if ($LANAddress.Length -eq 0) {
    $LANAddress = Get-LANIPv4
}
$parsedLAN = $null
if (-not [System.Net.IPAddress]::TryParse($LANAddress, [ref]$parsedLAN) -or
    $parsedLAN.AddressFamily -ne [System.Net.Sockets.AddressFamily]::InterNetwork -or
    [System.Net.IPAddress]::IsLoopback($parsedLAN) -or
    $parsedLAN.Equals([System.Net.IPAddress]::Any)) {
    throw '-LANAddress must be a non-loopback IPv4 address assigned to this machine.'
}

Assert-FreePorts
New-Item -ItemType Directory -Path $testRoot -Force | Out-Null
Push-Location -LiteralPath $projectRoot
try {
    Invoke-Go -Arguments @('build', '-buildvcs=false', '-o', $serverExe, './cmd/icontext-server')
    Invoke-Go -Arguments @('build', '-buildvcs=false', '-o', $clientExe, './cmd/icontext-client')
    New-Item -ItemType Directory -Path $serverData, $clientData -Force | Out-Null
    Write-JsonFile -Path (Join-Path $serverData 'server.json') -Value @{
        gateway_port = 27290
        discovery_port = 27291
        lan_enabled = $true
        targets = @{ milvus = '127.0.0.1:19530'; embed = '127.0.0.1:8081' }
        relay = @{ enabled = $false; proxy_name = 'icontext-gateway-selftest' }
    }
    Write-JsonFile -Path (Join-Path $clientData 'client.json') -Value @{
        visitor_port = 27292
        discovery_port = 27291
        manual_lan_addresses = @($LANAddress + ':27290')
        listeners = @{
            milvus = @{ port = 19532; enabled = $true }
            embed = @{ port = 8092; enabled = $true }
            grafana = @{ port = 3000; enabled = $false }
        }
    }
    $exportArguments = @('-headless', '-data', $serverData, '-set-relay', $RelayAddress, '-set-milvus-user', $secrets['MILVUS_USER'], '-add-client', 'selftest-laptop', '-out', $pairFile)
    Invoke-OneShot -Executable $serverExe -Arguments $exportArguments -LogPrefix (Join-Path $testRoot 'export') -EnvironmentValues $environmentValues
    Invoke-OneShot -Executable $clientExe -Arguments @('-headless', '-data', $clientData, '-import', $pairFile) -LogPrefix (Join-Path $testRoot 'import') -EnvironmentValues $environmentValues
    Remove-Item -LiteralPath $pairFile -Force

    $runtimeLimit = '-timeout=' + (2 * $TimeoutSeconds + 60) + 's'
    $serverArguments = @('-headless', '-data', $serverData, $runtimeLimit)
    $serverProcess = Start-Core -Executable $serverExe -Arguments $serverArguments -LogPrefix (Join-Path $testRoot 'server-lan') -EnvironmentValues $environmentValues
    $clientProcess = Start-Core -Executable $clientExe -Arguments @('-headless', '-data', $clientData, $runtimeLimit) -LogPrefix (Join-Path $testRoot 'client') -EnvironmentValues $environmentValues
    Wait-Forwarding -Path 'lan' -Server $serverProcess -Client $clientProcess -Secrets $secrets

    Stop-Core -Process $serverProcess
    $serverProcess = $null
    $serverConfigPath = Join-Path $serverData 'server.json'
    $serverConfig = ConvertFrom-Json -InputObject ([System.IO.File]::ReadAllText($serverConfigPath))
    $serverConfig.lan_enabled = $false
    Write-JsonFile -Path $serverConfigPath -Value $serverConfig
    $serverProcess = Start-Core -Executable $serverExe -Arguments $serverArguments -LogPrefix (Join-Path $testRoot 'server-relay') -EnvironmentValues $environmentValues
    Wait-Forwarding -Path 'relay' -Server $serverProcess -Client $clientProcess -Secrets $secrets
    Write-Host ('Self-test passed. Logs and temporary encrypted data: {0}' -f $testRoot)
} finally {
    Stop-Core -Process $clientProcess
    Stop-Core -Process $serverProcess
    if (Test-Path -LiteralPath $pairFile) {
        Remove-Item -LiteralPath $pairFile -Force
    }
    Pop-Location
}
