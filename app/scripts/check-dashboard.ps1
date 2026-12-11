[CmdletBinding()]
param()

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$projectRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$buildRoot = Join-Path $projectRoot 'build'
$executable = Join-Path $buildRoot 'icontext-server.exe'
if (-not (Test-Path -LiteralPath $executable)) { throw 'Build icontext-server.exe first.' }
$scratch = Join-Path $buildRoot ('u2-dashboard-' + [Guid]::NewGuid().ToString('N'))
$dataDir = Join-Path $scratch 'data'
New-Item -ItemType Directory -Path $dataDir -Force | Out-Null
$settings = @{
    gateway_port = 27290; lan_enabled = $true; discovery_port = 27291
    relay = @{ enabled = $false }; autostart = $false
    targets = @{ milvus = '127.0.0.1:19530'; embed = '127.0.0.1:8081'; grafana = '127.0.0.1:3000'; prometheus = '127.0.0.1:9090' }
} | ConvertTo-Json -Depth 8
[System.IO.File]::WriteAllText((Join-Path $dataDir 'server.json'), $settings, (New-Object System.Text.UTF8Encoding($false)))
$process = $null
try {
    $start = New-Object System.Diagnostics.ProcessStartInfo
    $start.FileName = $executable
    $start.Arguments = '-headless -timeout=20s -dashboard=1h -data "{0}"' -f $dataDir
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.WindowStyle = [System.Diagnostics.ProcessWindowStyle]::Hidden
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    foreach ($name in @('ICONTEXT_FRP_TOKEN', 'ICONTEXT_FRP_SECRET', 'ICONTEXT_MILVUS_PASSWORD')) { $start.EnvironmentVariables.Remove($name) }
    $watch = [System.Diagnostics.Stopwatch]::StartNew()
    $process = [System.Diagnostics.Process]::Start($start)
    $stdout = $process.StandardOutput.ReadToEndAsync()
    $stderr = $process.StandardError.ReadToEndAsync()
    if (-not $process.WaitForExit(45000)) { throw 'Live dashboard server did not exit within 45 seconds.' }
    $process.WaitForExit()
    $watch.Stop()
    $text = $stdout.Result + [Environment]::NewLine + $stderr.Result
    if ($process.ExitCode -ne 0) { throw ('Live dashboard server failed: exit {0}; {1}' -f $process.ExitCode, $text) }
    $lines = $text -split '\r?\n'
    $snapshot = $lines | Where-Object { $_.StartsWith('{"dashboard":') } | Select-Object -First 1
    if (-not $snapshot) { throw 'Core Dashboard snapshot was not emitted.' }
    $dashboard = ($snapshot | ConvertFrom-Json).dashboard
    if ($dashboard.range -ne '1h' -or -not $dashboard.sources.prometheus -or $dashboard.kpi.chunks -le 0) { throw 'Live core Dashboard returned no real chunks.' }
    $statusLine = $lines | Where-Object { $_.Contains('{"app":"IContext Server"') } | Select-Object -First 1
    if (-not $statusLine) { throw 'Headless server status was not emitted.' }
    $status = ($statusLine.Substring($statusLine.IndexOf('{"app":')) | ConvertFrom-Json).status
    if ($status.gateway_address -ne '0.0.0.0:27290' -or -not $status.lan_listening -or -not $status.discovering -or $status.relay.running) { throw 'Live server did not use the isolated LAN/no-relay configuration.' }
    if ($watch.Elapsed.TotalSeconds -lt 19.5 -or -not $text.Contains('headless stopped: context deadline exceeded')) { throw 'Live server did not complete its 20-second run.' }
    $summary = [ordered]@{
        checked_at = [DateTime]::UtcNow.ToString('o'); duration_seconds = [Math]::Round($watch.Elapsed.TotalSeconds, 2)
        range = $dashboard.range; gateway_port = 27290; discovery_port = 27291; relay_running = $status.relay.running
        chunks = $dashboard.kpi.chunks; codebases = $dashboard.kpi.codebases; tokens_total = $dashboard.kpi.tokens_total
        sources = $dashboard.sources; query_errors = @($dashboard.errors.PSObject.Properties).Count; exit_code = $process.ExitCode
    } | ConvertTo-Json -Depth 8
    [System.IO.File]::WriteAllText((Join-Path $buildRoot 'U2-live-dashboard.json'), $summary, (New-Object System.Text.UTF8Encoding($false)))
    Write-Host ('Live core Dashboard passed: chunks={0}, codebases={1}, duration={2:N2}s, relay=off.' -f $dashboard.kpi.chunks, $dashboard.kpi.codebases, $watch.Elapsed.TotalSeconds)
} finally {
    if ($process) {
        if (-not $process.HasExited) { $process.Kill(); $process.WaitForExit() }
        $process.Dispose()
    }
    $resolvedScratch = [System.IO.Path]::GetFullPath($scratch)
    $expectedRoot = [System.IO.Path]::GetFullPath($buildRoot) + [System.IO.Path]::DirectorySeparatorChar
    if (-not $resolvedScratch.StartsWith($expectedRoot, [StringComparison]::OrdinalIgnoreCase) -or -not ([System.IO.Path]::GetFileName($resolvedScratch)).StartsWith('u2-dashboard-')) { throw 'Refusing to remove an unexpected live-check directory.' }
    Remove-Item -LiteralPath $resolvedScratch -Recurse -Force
}
