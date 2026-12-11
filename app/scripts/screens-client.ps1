[CmdletBinding()]
param(
    [string]$BaseUrl = 'http://127.0.0.1:4180/client/client.html',
    [ValidateSet('overview', 'connection', 'claude-code', 'codebases', 'logs', 'settings', 'first-run')]
    [string[]]$Pages = @('overview', 'connection', 'claude-code', 'codebases', 'logs', 'settings', 'first-run'),
    [ValidateSet('light', 'dark')]
    [string[]]$Themes = @('light', 'dark'),
    [switch]$CleanupOnly,
    [switch]$IndexDialog
)

& (Join-Path $PSScriptRoot 'screens-server.ps1') -Product client -BaseUrl $BaseUrl -Pages $Pages -Themes $Themes -CleanupOnly:$CleanupOnly -IndexDialog:$IndexDialog
