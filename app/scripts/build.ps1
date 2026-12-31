[CmdletBinding()]
param()

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Invoke-Go {
    param([Parameter(Mandatory = $true)][string[]]$Arguments)

    & go @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw ('go {0} failed with exit code {1}' -f ($Arguments -join ' '), $LASTEXITCODE)
    }
}

function Invoke-Npm {
    param([Parameter(Mandatory = $true)][string[]]$Arguments)

    & npm @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw ('npm {0} failed with exit code {1}' -f ($Arguments -join ' '), $LASTEXITCODE)
    }
}

function Move-ToRecycleBin {
    param([Parameter(Mandatory = $true)][string]$Path)

    Add-Type -AssemblyName Microsoft.VisualBasic
    $target = [System.IO.Path]::GetFullPath($Path)
    if (Test-Path -LiteralPath $target -PathType Container) {
        [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteDirectory(
            $target,
            [Microsoft.VisualBasic.FileIO.UIOption]::OnlyErrorDialogs,
            [Microsoft.VisualBasic.FileIO.RecycleOption]::SendToRecycleBin
        )
    } elseif (Test-Path -LiteralPath $target -PathType Leaf) {
        [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteFile(
            $target,
            [Microsoft.VisualBasic.FileIO.UIOption]::OnlyErrorDialogs,
            [Microsoft.VisualBasic.FileIO.RecycleOption]::SendToRecycleBin
        )
    }
}

function Test-NoReparsePoint {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [string]$Root = $projectRoot
    )

    $fullRoot = [System.IO.Path]::GetFullPath($Root).TrimEnd('\')
    $fullTarget = [System.IO.Path]::GetFullPath($Path).TrimEnd('\')
    $candidates = New-Object System.Collections.Generic.List[string]
    $candidates.Add($fullRoot)

    $prefix = $fullRoot + '\'
    if ($fullTarget.StartsWith($prefix, [System.StringComparison]::OrdinalIgnoreCase)) {
        $relative = $fullTarget.Substring($prefix.Length)
        $current = $fullRoot
        foreach ($segment in $relative.Split('\', [System.StringSplitOptions]::RemoveEmptyEntries)) {
            $current = Join-Path $current $segment
            $candidates.Add($current)
        }
    } elseif (-not $fullTarget.Equals($fullRoot, [System.StringComparison]::OrdinalIgnoreCase)) {
        $candidates.Add($fullTarget)
    }

    foreach ($candidate in $candidates) {
        $item = Get-Item -LiteralPath $candidate -Force -ErrorAction SilentlyContinue
        if ($null -ne $item -and (($item.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0)) {
            throw ('Refusing to operate through a reparse point: {0}' -f $candidate)
        }
    }
}

function Assert-SafeFileTarget {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][string]$AllowedRoot
    )

    $target = [System.IO.Path]::GetFullPath($Path)
    $root = [System.IO.Path]::GetFullPath($AllowedRoot).TrimEnd('\') + '\'
    if (-not $target.StartsWith($root, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw ('Refusing to write file outside {0}: {1}' -f $AllowedRoot, $target)
    }
    Test-NoReparsePoint -Path $target
    if (Test-Path -LiteralPath $target -PathType Container) {
        throw ('Refusing to overwrite directory at file path: {0}' -f $target)
    }
}

function Remove-BuildDirectory {
    param([Parameter(Mandatory = $true)][string]$Path)

    $target = [System.IO.Path]::GetFullPath($Path)
    $allowedRoot = [System.IO.Path]::GetFullPath($buildRoot).TrimEnd('\') + '\'
    if (-not $target.StartsWith($allowedRoot, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw ('Refusing to remove directory outside build: {0}' -f $target)
    }
    Test-NoReparsePoint -Path $target
    if (Test-Path -LiteralPath $target) {
        Move-ToRecycleBin -Path $target
    }
}

function Test-AppResources {
    param(
        [Parameter(Mandatory = $true)][string]$Executable,
        [Parameter(Mandatory = $true)][string]$AppName
    )

    Invoke-Go -Arguments @('run', './scripts/check-resources.go', '-description', $AppName, $Executable)
    $description = (Get-Item -LiteralPath $Executable).VersionInfo.FileDescription
    if ($description -cne $AppName) {
        throw ('Missing or incorrect FileDescription in {0}: {1}' -f $Executable, $description)
    }
    Write-Host ('Icon groups and version information verified: {0}' -f $AppName)
}

function Test-Headless {
    param(
        [Parameter(Mandatory = $true)][string]$Executable,
        [Parameter(Mandatory = $true)][string]$AppName,
        [Parameter(Mandatory = $true)][string]$LogPrefix
    )

    $stdout = $LogPrefix + '.stdout.log'
    $stderr = $LogPrefix + '.stderr.log'
    $dataDir = $LogPrefix + '.smoke-' + [Guid]::NewGuid().ToString('N')
    Assert-SafeFileTarget -Path $stdout -AllowedRoot $buildRoot
    Assert-SafeFileTarget -Path $stderr -AllowedRoot $buildRoot
    Test-NoReparsePoint -Path $dataDir
    New-Item -ItemType Directory -Path $dataDir -Force | Out-Null
    if ($AppName -eq 'IContext Server') {
        $listener = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, 0)
        try {
            $listener.Start()
            $port = $listener.LocalEndpoint.Port
        } finally {
            $listener.Stop()
        }
        $settings = @{ gateway_port = $port; lan_enabled = $false; targets = @{} } | ConvertTo-Json -Depth 8
        [System.IO.File]::WriteAllText((Join-Path $dataDir 'server.json'), $settings, (New-Object System.Text.UTF8Encoding($false)))
    }
    $process = Start-Process -FilePath $Executable -ArgumentList @('-headless', '-timeout=1s', '-data', ('"{0}"' -f $dataDir)) `
        -WindowStyle Hidden -PassThru -RedirectStandardOutput $stdout -RedirectStandardError $stderr
    try {
        $null = $process.Handle
        if (-not $process.WaitForExit(10000)) {
            $process.Kill()
            $process.WaitForExit()
            throw ('Headless smoke test timed out: {0}' -f $AppName)
        }
        $process.WaitForExit()
        if ($process.ExitCode -ne 0) {
            throw ('Headless smoke test failed for {0}: exit {1}' -f $AppName, $process.ExitCode)
        }
        $text = [System.IO.File]::ReadAllText($stderr, [System.Text.Encoding]::UTF8)
        if (-not $text.Contains('"app":"' + $AppName + '"') -or
            -not $text.Contains('headless stopped: context deadline exceeded')) {
            throw ('Headless smoke test produced incomplete output: {0}' -f $AppName)
        }
    } finally {
        $process.Dispose()
    }
    Write-Host ('Headless smoke passed: {0}' -f $AppName)
}

$projectRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$buildRoot = Join-Path $projectRoot 'build'
$distRoot = Join-Path $projectRoot 'dist'
$buildId = [DateTime]::UtcNow.ToString('yyyyMMdd.HHmmss', [Globalization.CultureInfo]::InvariantCulture)
$buildLdflags = '-H windowsgui -X icontext/internal/appinfo.BuildID=' + $buildId

# Files sit at the archive root (unzip over the install folder) and entry names use '/',
# as the ZIP format requires; Compress-Archive on Windows PowerShell writes '\'.
function New-ZipFromDirectory {
    param([string]$Source, [string]$Archive)
    Add-Type -AssemblyName System.IO.Compression, System.IO.Compression.FileSystem
    $archiveTarget = [System.IO.Path]::GetFullPath($Archive)
    Test-NoReparsePoint -Path $Source
    Assert-SafeFileTarget -Path $archiveTarget -AllowedRoot $distRoot
    if (Test-Path -LiteralPath $archiveTarget -PathType Leaf) {
        Move-ToRecycleBin -Path $archiveTarget
    }
    $root = (Resolve-Path -LiteralPath $Source).Path.TrimEnd('\') + '\'
    $zip = [System.IO.Compression.ZipFile]::Open($archiveTarget, [System.IO.Compression.ZipArchiveMode]::Create)
    try {
        foreach ($file in Get-ChildItem -LiteralPath $Source -Recurse -File) {
            $name = $file.FullName.Substring($root.Length).Replace('\', '/')
            [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $file.FullName, $name, [System.IO.Compression.CompressionLevel]::Optimal) | Out-Null
        }
    } finally {
        $zip.Dispose()
    }
}

$apps = @(
    [pscustomobject]@{ Name = 'icontext-server'; AppName = 'IContext Server'; Archive = 'IContext-Server.zip'; Readme = 'README-Server.txt' },
    [pscustomobject]@{ Name = 'icontext-client'; AppName = 'IContext Client'; Archive = 'IContext-Client.zip'; Readme = 'README-Client.txt' }
)

Push-Location -LiteralPath $projectRoot
try {
    Push-Location -LiteralPath (Join-Path $projectRoot 'web')
    try {
        Invoke-Npm -Arguments @('ci', '--no-audit', '--no-fund')
        Invoke-Npm -Arguments @('test')
        Invoke-Npm -Arguments @('run', 'check')
        Invoke-Npm -Arguments @('run', 'build')
    } finally {
        Pop-Location
    }
    Invoke-Go -Arguments @('generate', './internal/gui')
    $gofmtTargets = @(
        Get-ChildItem -LiteralPath $projectRoot -Force | Where-Object {
            if ($_.PSIsContainer) {
                return @('.git', '.temp', '.worktree', 'build', 'dist') -notcontains $_.Name
            }
            return $_.Extension -eq '.go'
        } | ForEach-Object { $_.Name }
    )
    $unformatted = @(& gofmt -l @gofmtTargets)
    if ($LASTEXITCODE -ne 0) {
        throw 'gofmt failed'
    }
    if ($unformatted.Count -gt 0) {
        throw ('Run gofmt on: {0}' -f ($unformatted -join ', '))
    }
    Invoke-Go -Arguments @('vet', './...')
    Invoke-Go -Arguments @('test', './...')

    Test-NoReparsePoint -Path $buildRoot
    Test-NoReparsePoint -Path $distRoot
    New-Item -ItemType Directory -Path $buildRoot -Force | Out-Null
    New-Item -ItemType Directory -Path $distRoot -Force | Out-Null
    foreach ($app in $apps) {
        $executable = Join-Path $buildRoot ($app.Name + '.exe')
        Assert-SafeFileTarget -Path $executable -AllowedRoot $buildRoot
        Invoke-Go -Arguments @('build', '-buildvcs=false', '-ldflags', $buildLdflags, '-o', $executable, ('./cmd/' + $app.Name))
        Test-AppResources -Executable $executable -AppName $app.AppName
    }
    foreach ($app in $apps) {
        $executable = Join-Path $buildRoot ($app.Name + '.exe')
        Test-Headless -Executable $executable -AppName $app.AppName -LogPrefix (Join-Path $buildRoot $app.Name)
    }
    foreach ($app in $apps) {
        $stage = Join-Path $buildRoot ('package/' + $app.Name)
        Remove-BuildDirectory -Path $stage
        New-Item -ItemType Directory -Path $stage -Force | Out-Null
        $packagedExecutable = Join-Path $stage ($app.Name + '.exe')
        $packagedReadme = Join-Path $stage 'README.txt'
        Copy-Item -LiteralPath (Join-Path $buildRoot ($app.Name + '.exe')) -Destination $packagedExecutable -Force
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot ('package/' + $app.Readme)) -Destination $packagedReadme -Force
        if ($app.Name -eq 'icontext-server') {
            $bundledClientDir = Join-Path $stage 'client'
            New-Item -ItemType Directory -Path $bundledClientDir -Force | Out-Null
            $bundledClient = Join-Path $bundledClientDir 'icontext-client.exe'
            Copy-Item -LiteralPath (Join-Path $buildRoot 'icontext-client.exe') -Destination $bundledClient -Force
        }
        $archive = Join-Path $distRoot $app.Archive
        New-ZipFromDirectory -Source $stage -Archive $archive
        $distExecutable = Join-Path $distRoot ($app.Name + '.exe')
        Assert-SafeFileTarget -Path $distExecutable -AllowedRoot $distRoot
        Copy-Item -LiteralPath $packagedExecutable -Destination $distExecutable -Force
        Test-AppResources -Executable $distExecutable -AppName $app.AppName
        Write-Host ('Created {0}' -f $archive)
    }
    $serverBuild = @(& go version -m (Join-Path $buildRoot 'icontext-server.exe')) -join "`n"
    $clientBuild = @(& go version -m (Join-Path $buildRoot 'icontext-client.exe')) -join "`n"
    if ($LASTEXITCODE -ne 0 -or $serverBuild -notmatch [regex]::Escape($buildId) -or $clientBuild -notmatch [regex]::Escape($buildId)) {
        throw 'Server and client build identities do not match the build stamp.'
    }
    $serverArchive = Join-Path $distRoot 'IContext-Server.zip'
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [System.IO.Compression.ZipFile]::OpenRead($serverArchive)
    try {
        $archiveListing = @($zip.Entries | ForEach-Object { $_.FullName })
    } finally {
        $zip.Dispose()
    }
    if ($archiveListing -notcontains 'client/icontext-client.exe' -or @($archiveListing | Where-Object { $_.Contains('\') }).Count -ne 0) {
        throw ('Server archive does not contain client/icontext-client.exe. Entries: {0}' -f ($archiveListing -join ', '))
    }
    $verifyRoot = Join-Path $buildRoot ('verify-' + [Guid]::NewGuid().ToString('N'))
    Test-NoReparsePoint -Path $verifyRoot
    New-Item -ItemType Directory -Path $verifyRoot -Force | Out-Null
    try {
        Expand-Archive -LiteralPath $serverArchive -DestinationPath $verifyRoot -Force
        $bundledBuild = @(& go version -m (Join-Path $verifyRoot 'client/icontext-client.exe')) -join "`n"
        if ($LASTEXITCODE -ne 0 -or $bundledBuild -notmatch [regex]::Escape($buildId)) {
            throw 'Bundled client build identity does not match the server build stamp.'
        }
    } finally {
        Remove-BuildDirectory -Path $verifyRoot
    }
    Write-Host ('Shared build identity: {0}' -f $buildId)
} finally {
    Pop-Location
}

Write-Host 'Build, tests, headless smoke checks, and packaging passed.'
