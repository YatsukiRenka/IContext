[CmdletBinding()]
param(
    [string]$BaseUrl = '',
    [ValidateSet('server', 'client')]
    [string]$Product = 'server',
    [ValidateSet('overview', 'clients', 'connection', 'claude-code', 'codebases', 'logs', 'settings', 'first-run')]
    [string[]]$Pages = @(),
    [ValidateSet('light', 'dark')]
    [string[]]$Themes = @('light', 'dark'),
    [switch]$CleanupOnly,
    [switch]$IndexDialog
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
if ($IndexDialog -and $Product -ne 'client') { throw 'IndexDialog requires the client product.' }
if ($IndexDialog) { $Pages = @('codebases') }
$projectRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$screens = Join-Path $projectRoot 'docs/screens'
$tempRoot = [System.IO.Path]::GetFullPath([System.IO.Path]::GetTempPath())
$profilePrefix = if ($Product -eq 'client') { 'icontext-edge-U2-' } else { 'icontext-edge-U1-' }
$broker = if ($env:ICONTEXT_EDGE_BROKER) { $env:ICONTEXT_EDGE_BROKER.TrimEnd('/') } else { 'http://127.0.0.1:47219' }
if (-not $BaseUrl) { $BaseUrl = 'http://127.0.0.1:4180/{0}/{0}.html' -f $Product }
if ($Pages.Count -eq 0) {
    $Pages = if ($Product -eq 'client') { @('overview', 'connection', 'claude-code', 'codebases', 'logs', 'settings', 'first-run') } else { @('overview', 'clients', 'codebases', 'logs', 'settings') }
}
New-Item -ItemType Directory -Path $screens -Force | Out-Null

if (-not ('IContextScreens.ProcessInfo' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
namespace IContextScreens {
    public static class ProcessInfo {
        [DllImport("kernel32.dll")] static extern IntPtr OpenProcess(uint access, bool inherit, int id);
        [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr handle);
        [DllImport("ntdll.dll")] static extern int NtQueryInformationProcess(IntPtr handle, int kind, IntPtr data, uint length, out uint returned);
        [StructLayout(LayoutKind.Sequential)] struct UnicodeString { public ushort Length; public ushort Capacity; public IntPtr Buffer; }
        public static string CommandLine(int id) {
            IntPtr process = OpenProcess(0x1000, false, id);
            if (process == IntPtr.Zero) return null;
            IntPtr buffer = IntPtr.Zero;
            try {
                uint length;
                NtQueryInformationProcess(process, 60, IntPtr.Zero, 0, out length);
                if (length == 0 || length > 1048576) return null;
                buffer = Marshal.AllocHGlobal((int)length);
                if (NtQueryInformationProcess(process, 60, buffer, length, out length) != 0) return null;
                UnicodeString text = (UnicodeString)Marshal.PtrToStructure(buffer, typeof(UnicodeString));
                return Marshal.PtrToStringUni(text.Buffer, text.Length / 2);
            } finally {
                if (buffer != IntPtr.Zero) Marshal.FreeHGlobal(buffer);
                CloseHandle(process);
            }
        }
    }
}
'@
}

function Remove-BrowserProfile {
    param([Parameter(Mandatory = $true)][string]$Profile)

    $resolvedProfile = [System.IO.Path]::GetFullPath($Profile)
    if (-not $resolvedProfile.StartsWith($tempRoot, [System.StringComparison]::OrdinalIgnoreCase) -or
        -not ([System.IO.Path]::GetFileName($resolvedProfile)).StartsWith($profilePrefix)) {
        throw ('Refusing to remove unexpected browser profile: {0}' -f $resolvedProfile)
    }
    Get-Process -Name msedge -ErrorAction SilentlyContinue | ForEach-Object {
        $commandLine = [IContextScreens.ProcessInfo]::CommandLine($_.Id)
        if ($commandLine -and $commandLine.IndexOf([System.IO.Path]::GetFileName($resolvedProfile), [System.StringComparison]::OrdinalIgnoreCase) -ge 0) {
            Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue
        }
    }
    for ($attempt = 0; $attempt -lt 20; $attempt++) {
        try {
            if (Test-Path -LiteralPath $resolvedProfile) { Remove-Item -LiteralPath $resolvedProfile -Recurse -Force }
            return
        } catch {
            if ($attempt -eq 19) { throw }
            Start-Sleep -Milliseconds 200
        }
    }
}

if ($CleanupOnly) {
    Get-ChildItem -LiteralPath $tempRoot -Directory -Filter ($profilePrefix + '*') | ForEach-Object {
        Remove-BrowserProfile -Profile $_.FullName
    }
    return
}

[System.Net.WebRequest]::DefaultWebProxy = $null
foreach ($page in $Pages) {
    foreach ($theme in $Themes) {
        $name = '{0}-{1}-{2}' -f $Product, $page, $theme
        if ($IndexDialog) { $name = 'client-codebases-add-{0}' -f $theme }
        $screenshot = Join-Path $screens ($name + '.png')
        $instance = $null
        try {
            try {
                $instance = Invoke-RestMethod -Uri ($broker + '/launch') -Method Post -TimeoutSec 5
            } catch {
                Write-Warning ('Edge broker unavailable at {0}; screenshots skipped.' -f $broker)
                return
            }
            if (-not $instance.id -or -not $instance.profile) { throw 'Edge broker returned an invalid launch response.' }
            $url = '{0}?mock=1&page={1}&theme={2}' -f $BaseUrl, $page, $theme
            $captureFlags = @('--attach')
            if ($IndexDialog) { $url += '&index=idle'; $captureFlags += '--index-dialog' }
            & node (Join-Path $projectRoot 'web/scripts/edge-capture.mjs') $instance.profile $url $screenshot @captureFlags
            if ($LASTEXITCODE -ne 0) { throw ('Edge screenshot failed: {0}' -f $name) }
            Write-Host ('Captured {0}.png' -f $name)
        } finally {
            if ($instance) {
                $id = [System.Uri]::EscapeDataString([string]$instance.id)
                $null = Invoke-RestMethod -Uri ($broker + '/close?id=' + $id) -Method Post -TimeoutSec 5
            }
        }
    }
}
