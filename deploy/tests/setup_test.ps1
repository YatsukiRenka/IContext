[CmdletBinding()]
param(
    [string]$SetupPath
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
Add-Type -AssemblyName System.Net.Http
if ($SetupPath -eq '') { $SetupPath = Join-Path $PSScriptRoot '../../setup.ps1' }

function Assert-Equal($Actual, $Expected, [string]$Message) {
    if ($Actual -cne $Expected) { throw $Message }
}

function Assert-Failure([scriptblock]$Action, [string]$Message) {
    $failure = $null
    try { & $Action | Out-Null } catch { $failure = $_ }
    if ($null -eq $failure -or $failure.Exception.Message -cne $Message) {
        throw "Expected failure: $Message"
    }
}

$tokens = $null
$parseErrors = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile(
    [IO.Path]::GetFullPath($SetupPath), [ref]$tokens, [ref]$parseErrors)
if ($parseErrors.Count -ne 0) { throw ($parseErrors.Message -join [Environment]::NewLine) }

$functions = $ast.FindAll({ param($node)
    $node -is [System.Management.Automation.Language.FunctionDefinitionAst] -and
    $node.Name -in @('Get-EnvValue', 'Set-EnvValue', 'Test-MilvusCredential', 'Rotate-MilvusPassword')
}, $false)
Assert-Equal $functions.Count 4 'Setup functions are missing.'
foreach ($definition in $functions) { . ([scriptblock]::Create($definition.Extent.Text)) }

$proxyAssignment = @($ast.EndBlock.Statements | Where-Object {
    $_.Extent.Text.StartsWith('[System.Net.WebRequest]::DefaultWebProxy =')
})
Assert-Equal $proxyAssignment.Count 1 'Setup must explicitly bypass the default web proxy.'
. ([scriptblock]::Create($proxyAssignment[0].Extent.Text))
Assert-Equal ([System.Net.WebRequest]::DefaultWebProxy) $null 'Default web proxy was not disabled.'

function New-Secret { throw 'Existing credentials must not be regenerated.' }
function docker { throw 'Docker invocation is not allowed in this test.' }

$statements = $ast.EndBlock.Statements
$start = @($statements | Where-Object { $_.Extent.Text.StartsWith('$' + '{milvusUser} =') })[0].Extent.StartOffset
$end = @($statements | Where-Object { $_.Extent.Text.StartsWith('[IO.File]::WriteAllText') })[0].Extent.StartOffset
$initialization = ($statements | Where-Object {
    $_.Extent.StartOffset -ge $start -and $_.Extent.StartOffset -lt $end
} | ForEach-Object { $_.Extent.Text }) -join [Environment]::NewLine
$credentials = @{
    MILVUS_USER = 'existing-user'
    MILVUS_PASSWORD = 'existing=password$with!symbols'
    GRAFANA_ADMIN_PASSWORD = 'existing-grafana-password'
}
foreach ($newline in @([string][char]10, ([string][char]13 + [char]10))) {
    $envText = ($credentials.GetEnumerator() | ForEach-Object { $_.Key + '=' + $_.Value }) -join $newline
    $original = $envText
    foreach ($rerun in 1..2) {
        . ([scriptblock]::Create($initialization))
        Assert-Equal $envText $original 'Rerun changed existing environment credentials.'
        foreach ($name in $credentials.Keys) {
            Assert-Equal (Get-EnvValue $envText $name) $credentials[$name] "Rerun changed $name."
        }
        Assert-Equal $milvusUser $credentials.MILVUS_USER 'Existing Milvus user was lost.'
        Assert-Equal $milvusPassword $credentials.MILVUS_PASSWORD 'Existing Milvus password was lost.'
        Assert-Equal $grafanaPassword $credentials.GRAFANA_ADMIN_PASSWORD 'Existing Grafana password was lost.'
    }
}
Assert-Equal (Get-EnvValue $envText 'MISSING') '' 'Missing variables must be empty.'

$script:requestFailure = $null
$script:response = @{ code = 0 }
$script:lastRequest = @{}
function Invoke-RestMethod {
    param($Uri, $Method, $Headers, $ContentType, $Body, $TimeoutSec, [switch]$NoProxy)
    $script:lastRequest = $PSBoundParameters
    Assert-Equal ([bool]$NoProxy) ($PSVersionTable.PSVersion.Major -ge 7) 'Unexpected NoProxy option.'
    if ($null -ne $script:requestFailure) { throw $script:requestFailure }
    return $script:response
}
Assert-Equal (Test-MilvusCredential 'test-user' 'test-password') $true 'Valid credentials were rejected.'
Assert-Equal $script:lastRequest.Headers.Authorization 'Bearer test-user:test-password' 'Incorrect authorization header.'
Assert-Equal $script:lastRequest.TimeoutSec 3 'Credential polling must have a bounded timeout.'
Assert-Equal $script:lastRequest.Uri 'http://127.0.0.1:19530/v2/vectordb/collections/list' 'Incorrect polling endpoint.'
$script:response = @{ code = 1 }
Assert-Equal (Test-MilvusCredential 'test-user' 'test-password') $false 'Rejected credentials were accepted.'
$script:response = $null
Assert-Equal (Test-MilvusCredential 'test-user' 'test-password') $false 'Empty response was accepted.'

$networkErrors = @(
    [System.Net.Http.HttpRequestException]::new('test connection failure'),
    [System.Threading.Tasks.TaskCanceledException]::new('test request timeout'),
    [System.Net.WebException]::new('test web failure')
)
$httpResponse = $null
try {
    if ($PSVersionTable.PSVersion.Major -ge 7) {
        $httpResponse = [System.Net.Http.HttpResponseMessage]::new([System.Net.HttpStatusCode]::Unauthorized)
        $networkErrors += [Microsoft.PowerShell.Commands.HttpResponseException]::new('test HTTP failure', $httpResponse)
    }
    foreach ($failure in $networkErrors) {
        $script:requestFailure = $failure
        Assert-Equal (Test-MilvusCredential 'test-user' 'test-password') $false 'Network failure escaped polling.'
    }
    $script:requestFailure = [System.InvalidOperationException]::new('test unexpected failure')
    Assert-Failure { Test-MilvusCredential 'test-user' 'test-password' } 'test unexpected failure'

    function Test-MilvusCredential([string]$Username, [string]$Password) {
        return ($Username -eq 'root' -and $Password -eq 'Milvus')
    }
    $milvusUser, $milvusPassword = 'root', 'test-configured-password'
    foreach ($failure in $networkErrors) {
        $script:requestFailure = $failure
        Assert-Failure { Rotate-MilvusPassword } 'Milvus password rotation request failed.'
        Assert-Equal $script:lastRequest.TimeoutSec 15 'Rotation must have a bounded timeout.'
        Assert-Equal $script:lastRequest.Uri 'http://127.0.0.1:19530/v2/vectordb/users/update_password' 'Incorrect rotation endpoint.'
    }
    $script:requestFailure = [System.InvalidOperationException]::new('test unexpected failure')
    Assert-Failure { Rotate-MilvusPassword } 'test unexpected failure'
} finally {
    if ($null -ne $httpResponse) { $httpResponse.Dispose() }
}
Write-Output "Setup parser and isolated tests passed on PowerShell $($PSVersionTable.PSVersion)."
