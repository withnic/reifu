<#
Release reifu by creating and pushing the next version tag.

  pwsh ./release.ps1 patch            # v0.19.1 -> v0.19.2
  pwsh ./release.ps1 minor            # v0.19.1 -> v0.20.0
  pwsh ./release.ps1 major            # v0.19.1 -> v1.0.0
  pwsh ./release.ps1 minor -DryRun    # show the version and commits, change nothing

Run it on main, in sync with origin/main, after CI has passed. The version lives
only in the tag (GoReleaser embeds it in the binary), so there is no bump commit.
Pushing the tag starts the Release workflow, which PUBLISHES the GitHub Release
right away. It is not a draft.

Messages are in English because Windows PowerShell 5.1 reads BOM-less UTF-8
scripts as ANSI.
#>
param(
    [Parameter(Mandatory = $true, Position = 0)]
    [ValidateSet('patch', 'minor', 'major')]
    [string]$Part,

    [switch]$DryRun
)

$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot

function Invoke-Checked([string]$File, [string[]]$Arguments) {
    & $File @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "$File $($Arguments -join ' ') failed (exit $LASTEXITCODE)"
    }
}

function Get-GitOutput([string[]]$Arguments) {
    $output = & git @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "git $($Arguments -join ' ') failed (exit $LASTEXITCODE)"
    }
    return $output
}

function Get-LatestTag {
    $latest = $null
    foreach ($tag in (Get-GitOutput @('tag', '--list', 'v*'))) {
        if ($tag -match '^v(\d+\.\d+\.\d+)$') {
            $version = [version]$Matches[1]
            if ($null -eq $latest -or $version -gt $latest) {
                $latest = $version
            }
        }
    }
    return $latest
}

function Assert-ReadyToRelease {
    if (Get-GitOutput @('status', '--porcelain')) {
        throw 'The working tree has uncommitted changes. Commit or stash them first.'
    }
    if ([string](Get-GitOutput @('rev-parse', '--abbrev-ref', 'HEAD')) -ne 'main') {
        throw 'Run release on main.'
    }
    Invoke-Checked git @('fetch', '--quiet', '--tags', 'origin', 'main')
    $head = [string](Get-GitOutput @('rev-parse', 'HEAD'))
    if ($head -ne [string](Get-GitOutput @('rev-parse', 'origin/main'))) {
        throw 'Local main differs from origin/main. Run git pull first, and merge local commits through a pull request.'
    }
    return $head
}

function Assert-CiPassed([string]$Commit) {
    if (-not (Get-Command gh -ErrorAction SilentlyContinue)) {
        throw 'The GitHub CLI (gh) is needed to check CI. Install it and run gh auth login.'
    }
    $json = & gh run list --workflow ci.yml --branch main --commit $Commit --limit 1 --json 'status,conclusion'
    if ($LASTEXITCODE -ne 0) {
        throw "gh run list failed (exit $LASTEXITCODE)"
    }
    # Assign first: Windows PowerShell 5.1 does not unroll a piped JSON array.
    $runs = ($json -join "`n") | ConvertFrom-Json
    $run = @($runs)[0]
    if ($null -eq $run) {
        throw "No CI run found for $Commit on main. Wait for it to start, then try again."
    }
    if ($run.status -ne 'completed') {
        throw "CI is still running for $Commit (status: $($run.status)). Wait for it to finish, then try again."
    }
    if ($run.conclusion -ne 'success') {
        throw "CI did not pass for $Commit (conclusion: $($run.conclusion))."
    }
}

$head = Assert-ReadyToRelease
$latest = Get-LatestTag
if ($null -eq $latest) {
    throw 'No v<major>.<minor>.<patch> tag found. Create the first one by hand.'
}
$next = switch ($Part) {
    'patch' { '{0}.{1}.{2}' -f $latest.Major, $latest.Minor, ($latest.Build + 1) }
    'minor' { '{0}.{1}.0' -f $latest.Major, ($latest.Minor + 1) }
    'major' { '{0}.0.0' -f ($latest.Major + 1) }
}
$tag = "v$next"
if (Get-GitOutput @('ls-remote', '--tags', 'origin', "refs/tags/$tag")) {
    throw "Tag $tag already exists on origin"
}
$commits = @(Get-GitOutput @('log', '--oneline', '--no-merges', "v$latest..HEAD"))
if ($commits.Count -eq 0) {
    throw "No commits since v$latest. Nothing to release."
}
Assert-CiPassed $head

Write-Host "v$latest -> $tag at $($head.Substring(0, 7)) (CI passed)"
Write-Host "Commits since v${latest}:"
$commits | ForEach-Object { Write-Host "  $_" }

if ($DryRun) {
    Write-Host 'Dry run: nothing was changed.'
    return
}

Invoke-Checked git @('tag', $tag, $head)
try {
    Invoke-Checked git @('push', 'origin', "refs/tags/$tag")
}
catch {
    # Drop the local tag so that the next run does not skip this version.
    & git tag -d $tag | Out-Null
    throw
}
Write-Host "Pushed $tag. The Release workflow builds and publishes the GitHub Release."
Write-Host 'Follow it with: gh run list --workflow release.yml --limit 1'
