[CmdletBinding()]
param(
    [switch]${Cpu},
    [switch]${ExternalEmbed},
    [switch]${WithGrafana},
    [switch]${NoStart}
)

${ErrorActionPreference} = 'Stop'
Set-StrictMode -Version Latest
[System.Net.WebRequest]::DefaultWebProxy = ${null}

${Root} = Split-Path -Parent ${MyInvocation.MyCommand.Path}
Set-Location ${Root}

function New-Secret {
    ${bytes} = New-Object byte[] 24
    ${rng} = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try { ${rng}.GetBytes(${bytes}) } finally { ${rng}.Dispose() }
    return ('A' + ([BitConverter]::ToString(${bytes}) -replace '-', '').ToLowerInvariant() + 'a7!')
}

function Get-EnvValue([string]${Text}, [string]${Name}) {
    ${match} = [regex]::Match(${Text}, ('(?m)^' + [regex]::Escape(${Name}) + '=(.*)$'))
    if (${match}.Success) { return ${match}.Groups[1].Value.Trim() }
    return ''
}

function Set-EnvValue([string]${Text}, [string]${Name}, [string]${Value}) {
    ${line} = "${Name}=${Value}"
    ${pattern} = '(?m)^' + [regex]::Escape(${Name}) + '=[^\r\n]*'
    if ([regex]::IsMatch(${Text}, ${pattern})) {
        return [regex]::Replace(${Text}, ${pattern}, [System.Text.RegularExpressions.MatchEvaluator]{ param($m) ${line} })
    }
    return (${Text}.TrimEnd() + [Environment]::NewLine + ${line} + [Environment]::NewLine)
}

if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    throw 'Docker CLI not found. Install Docker Desktop or Docker Engine, then rerun setup.'
}
& docker compose version | Out-Null
if (${LASTEXITCODE} -ne 0) { throw 'docker compose is not available. Install the Docker Compose plugin, then rerun setup.' }

${envPath} = Join-Path ${Root} '.env'
${examplePath} = Join-Path ${Root} '.env.example'
if (-not (Test-Path -LiteralPath ${envPath})) { Copy-Item -LiteralPath ${examplePath} -Destination ${envPath} }
${envText} = [IO.File]::ReadAllText(${envPath})
${milvusUser} = Get-EnvValue ${envText} 'MILVUS_USER'
if ([string]::IsNullOrWhiteSpace(${milvusUser})) { ${milvusUser} = 'root'; ${envText} = Set-EnvValue ${envText} 'MILVUS_USER' ${milvusUser} }
${milvusPassword} = Get-EnvValue ${envText} 'MILVUS_PASSWORD'
if ([string]::IsNullOrWhiteSpace(${milvusPassword})) { ${milvusPassword} = New-Secret; ${envText} = Set-EnvValue ${envText} 'MILVUS_PASSWORD' ${milvusPassword} }
${grafanaPassword} = Get-EnvValue ${envText} 'GRAFANA_ADMIN_PASSWORD'
if ([string]::IsNullOrWhiteSpace(${grafanaPassword})) { ${grafanaPassword} = New-Secret; ${envText} = Set-EnvValue ${envText} 'GRAFANA_ADMIN_PASSWORD' ${grafanaPassword} }
[IO.File]::WriteAllText(${envPath}, ${envText}, (New-Object System.Text.UTF8Encoding -ArgumentList ${false}))

${gpuAvailable} = ${false}
if (Get-Command nvidia-smi -ErrorAction SilentlyContinue) {
    & nvidia-smi -L *> ${null}
    ${gpuAvailable} = ${LASTEXITCODE} -eq 0
}
if (-not ${Cpu} -and -not ${ExternalEmbed} -and -not ${gpuAvailable}) {
    ${Cpu} = ${true}
    Write-Host 'NVIDIA GPU not detected; selecting CPU TEI override.'
} elseif (${gpuAvailable}) {
    Write-Host 'NVIDIA GPU detected.'
}

${composeArgs} = @('-f', 'docker-compose.yml')
if (${Cpu}) { ${composeArgs} += @('-f', 'docker-compose.cpu.yml') }
if (${WithGrafana}) { ${composeArgs} += @('--profile', 'grafana') }
${services} = @('milvus', 'exporter', 'prometheus')
if (-not ${ExternalEmbed}) { ${services} = @('milvus', 'embed', 'exporter', 'prometheus') }
if (${WithGrafana}) { ${services} += 'grafana' }

function Test-MilvusCredential([string]${Username}, [string]${Password}) {
    ${headers} = @{ Authorization = "Bearer ${Username}:${Password}" }
    ${requestOptions} = @{}
    if (${PSVersionTable}.PSVersion.Major -ge 7) { ${requestOptions}.NoProxy = ${true} }
    try {
        ${response} = Invoke-RestMethod -Uri 'http://127.0.0.1:19530/v2/vectordb/collections/list' -Method Post -Headers ${headers} -ContentType 'application/json' -Body '{}' -TimeoutSec 3 @requestOptions
        return (${null} -ne ${response} -and ${response}.code -eq 0)
    } catch {
        if ($_.Exception.GetType().FullName -notin @(
            'System.Net.Http.HttpRequestException',
            'System.Threading.Tasks.TaskCanceledException',
            'Microsoft.PowerShell.Commands.HttpResponseException',
            'System.Net.WebException'
        )) { throw }
        return ${false}
    }
}

function Rotate-MilvusPassword {
    if (Test-MilvusCredential ${milvusUser} ${milvusPassword}) {
        Write-Host 'Milvus password already matches .env.'
        return
    }
    if (-not (Test-MilvusCredential 'root' 'Milvus')) {
        throw 'Milvus API is reachable, but neither default nor .env credentials were accepted. Check .env and Milvus user configuration.'
    }
    if (${milvusUser} -ne 'root') { throw 'First-boot password rotation requires MILVUS_USER=root.' }
    ${body} = @{ userName = 'root'; password = 'Milvus'; newPassword = ${milvusPassword} } | ConvertTo-Json -Compress
    ${headers} = @{ Authorization = 'Bearer root:Milvus' }
    ${requestOptions} = @{}
    if (${PSVersionTable}.PSVersion.Major -ge 7) { ${requestOptions}.NoProxy = ${true} }
    try {
        ${result} = Invoke-RestMethod -Uri 'http://127.0.0.1:19530/v2/vectordb/users/update_password' -Method Post -Headers ${headers} -ContentType 'application/json' -Body ${body} -TimeoutSec 15 @requestOptions
    } catch {
        if ($_.Exception.GetType().FullName -notin @(
            'System.Net.Http.HttpRequestException',
            'System.Threading.Tasks.TaskCanceledException',
            'Microsoft.PowerShell.Commands.HttpResponseException',
            'System.Net.WebException'
        )) { throw }
        throw 'Milvus password rotation request failed.'
    }
    if (${null} -eq ${result} -or ${result}.code -ne 0) { throw 'Milvus rejected the default password rotation request.' }
    if (-not (Test-MilvusCredential 'root' ${milvusPassword})) { throw 'Milvus did not accept the configured password after rotation.' }
    Write-Host 'Milvus default password rotated; restarting exporter.'
    & docker compose @composeArgs restart exporter | Out-Null
    if (${LASTEXITCODE} -ne 0) { throw 'Exporter restart failed after Milvus password rotation.' }
}

if (${NoStart}) {
    Write-Host 'Secrets prepared in .env; containers were not started.'
} else {
    & docker info | Out-Null
    if (${LASTEXITCODE} -ne 0) { throw 'Docker daemon is not available.' }
    Write-Host "Starting services: $(${services} -join ', ')"
    & docker compose @composeArgs up -d @services
    if (${LASTEXITCODE} -ne 0) { throw 'docker compose up failed.' }
    ${ready} = ${false}
    for (${i} = 0; ${i} -lt 40; ${i}++) {
        if ((Test-MilvusCredential ${milvusUser} ${milvusPassword}) -or (Test-MilvusCredential 'root' 'Milvus')) { ${ready} = ${true}; break }
        Start-Sleep -Seconds 3
    }
    if (-not ${ready}) { throw 'Milvus did not become healthy at 127.0.0.1:19530.' }
    Rotate-MilvusPassword
}

Write-Host ''
Write-Host 'IContext stack is configured.'
Write-Host 'Milvus REST:   http://127.0.0.1:19530'
if (-not ${ExternalEmbed}) { Write-Host 'Embedding API: http://127.0.0.1:8081' } else { Write-Host 'Embedding: configure an external compatible API in IContext Server.' }
Write-Host 'Prometheus:    http://127.0.0.1:9090'
if (${WithGrafana}) { Write-Host 'Grafana:       http://127.0.0.1:3000' }
Write-Host 'Credentials are stored in .env; do not commit that file.'
Write-Host 'Next step: configure IContext Server with the Milvus and embedding endpoints, then pair the Windows client.'
