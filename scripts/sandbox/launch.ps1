<#
Launch reifu build artifacts inside Windows Sandbox.

  pwsh ./scripts/sandbox/launch.ps1 -Build
  pwsh ./scripts/sandbox/launch.ps1 -ArtifactDir dist
  pwsh ./scripts/sandbox/launch.ps1 -Build -EnableNetwork
  pwsh ./scripts/sandbox/launch.ps1 -DryRun -OutputPath .\sandbox.wsb

Messages are in English because Windows PowerShell 5.1 reads BOM-less UTF-8
scripts as ANSI.
#>
param(
    [string]$ArtifactDir = 'dist',

    [switch]$Build,

    [switch]$EnableNetwork,

    [ValidateRange(1024, 65536)]
    [int]$MemoryInMB = 4096,

    [switch]$DryRun,

    [string]$OutputPath = ''
)

$ErrorActionPreference = 'Stop'

$repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\..')).Path
$templatePath = Join-Path $PSScriptRoot 'reifu.wsb.tmpl'

if (-not (Test-Path -LiteralPath $templatePath -PathType Leaf)) {
    Write-Error "Sandbox template not found: $templatePath"
    exit 1
}

if ([System.IO.Path]::IsPathRooted($ArtifactDir)) {
    $resolvedArtifactDir = $ArtifactDir
}
else {
    $resolvedArtifactDir = Join-Path $repoRoot $ArtifactDir
}

if ($Build) {
    if (-not (Test-Path -LiteralPath $resolvedArtifactDir -PathType Container)) {
        New-Item -ItemType Directory -Path $resolvedArtifactDir -Force | Out-Null
    }
    $targetExe = Join-Path $resolvedArtifactDir 'reifu.exe'
    $prevCgo = $env:CGO_ENABLED
    Push-Location -LiteralPath $repoRoot
    try {
        $env:CGO_ENABLED = '0'
        & go build -o $targetExe ./cmd/reifu
        if ($LASTEXITCODE -ne 0) {
            Write-Error "go build failed (exit $LASTEXITCODE)."
            exit $LASTEXITCODE
        }
    }
    finally {
        if ($null -eq $prevCgo) {
            Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
        }
        else {
            $env:CGO_ENABLED = $prevCgo
        }
        Pop-Location
    }
}

if (-not (Test-Path -LiteralPath $resolvedArtifactDir -PathType Container)) {
    Write-Host "Artifact directory not found: $resolvedArtifactDir"
    Write-Host "Run this script with -Build, or pass an existing directory with -ArtifactDir <path>."
    exit 1
}

$hostFolder = (Resolve-Path -LiteralPath $resolvedArtifactDir).Path
$escapedHostFolder = [System.Security.SecurityElement]::Escape($hostFolder)
$networking = if ($EnableNetwork) { 'Enable' } else { 'Disable' }

$templateContent = [System.IO.File]::ReadAllText($templatePath, [System.Text.UTF8Encoding]::new($false))
$xmlContent = $templateContent.Replace('{{HOST_FOLDER}}', $escapedHostFolder).Replace('{{NETWORKING}}', $networking).Replace('{{MEMORY_IN_MB}}', [string]$MemoryInMB)

try {
    [void][xml]$xmlContent
}
catch {
    Write-Error "Generated .wsb XML is invalid: $($_.Exception.Message)"
    exit 1
}

$utf8NoBom = [System.Text.UTF8Encoding]::new($false)

if ($DryRun) {
    if ($OutputPath -ne '') {
        $outDir = Split-Path -Parent $OutputPath
        if ($outDir -and -not (Test-Path -LiteralPath $outDir -PathType Container)) {
            New-Item -ItemType Directory -Path $outDir -Force | Out-Null
        }
        [System.IO.File]::WriteAllText($OutputPath, $xmlContent, $utf8NoBom)
    }
    else {
        Write-Output $xmlContent
    }
    exit 0
}

$sandboxExe = Get-Command WindowsSandbox.exe -ErrorAction SilentlyContinue
if ($null -eq $sandboxExe) {
    Write-Host 'Windows Sandbox (WindowsSandbox.exe) is not available on this host.'
    Write-Host 'Prerequisites: Windows 11 Pro/Enterprise (or higher) with hardware virtualization enabled.'
    Write-Host 'To enable it, run the following command in an elevated PowerShell window and reboot:'
    Write-Host '  Enable-WindowsOptionalFeature -FeatureName "Containers-DisposableClientVM" -All -Online'
    exit 0
}

$isTempFile = $false
if ($OutputPath -ne '') {
    $outDir = Split-Path -Parent $OutputPath
    if ($outDir -and -not (Test-Path -LiteralPath $outDir -PathType Container)) {
        New-Item -ItemType Directory -Path $outDir -Force | Out-Null
    }
    $wsbPath = [System.IO.Path]::GetFullPath($OutputPath)
}
else {
    $wsbPath = Join-Path ([System.IO.Path]::GetTempPath()) ("reifu-sandbox-" + [System.Guid]::NewGuid().ToString('N') + ".wsb")
    $isTempFile = $true
}

$sessionProcessNames = @('WindowsSandboxRemoteSession', 'WindowsSandboxClient')
$existingSessionIds = @(Get-Process -Name $sessionProcessNames -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Id)

try {
    [System.IO.File]::WriteAllText($wsbPath, $xmlContent, $utf8NoBom)
    Write-Host "Launching Windows Sandbox (Networking=$networking, ReadOnly=true, HostFolder=$hostFolder)..."
    $launchStart = [System.DateTime]::UtcNow
    Start-Process -FilePath $sandboxExe.Source -ArgumentList ('"' + $wsbPath + '"') -Wait

    # On Windows 11 24H2+, WindowsSandbox.exe is a thin launcher that spawns
    # WindowsSandboxRemoteSession and exits immediately, which would delete
    # the temporary .wsb file before the session reads it.
    if (([System.DateTime]::UtcNow - $launchStart).TotalSeconds -lt 5) {
        $newSessionIds = @()
        for ($i = 0; $i -lt 30; $i++) {
            Start-Sleep -Milliseconds 500
            $currentIds = @(Get-Process -Name $sessionProcessNames -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Id)
            $newSessionIds = @($currentIds | Where-Object { $existingSessionIds -notcontains $_ })
            if ($newSessionIds.Count -gt 0) {
                break
            }
        }
        if ($newSessionIds.Count -gt 0) {
            Wait-Process -Id $newSessionIds -ErrorAction SilentlyContinue
        }
    }
}
finally {
    if ($isTempFile -and (Test-Path -LiteralPath $wsbPath -PathType Leaf)) {
        Remove-Item -LiteralPath $wsbPath -Force -ErrorAction SilentlyContinue
    }
}
