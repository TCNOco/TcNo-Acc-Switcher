# Builds the Chocolatey package for a published GitHub release.
# Run by .github/workflows/chocolatey.yml; also works locally, and never pushes.
param(
  [Parameter(Mandatory = $true)][string]$Tag,
  [Parameter(Mandatory = $true)][string]$OutputDirectory,
  # Only needed for a second release on the same day, e.g. 2026.12.11.1
  [string]$PackageVersion
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'published-release.ps1')

if ($PackageVersion -and $PackageVersion -notmatch '^\d{4}\.\d{1,2}\.\d{1,2}(\.\d+)?$') {
  throw "'$PackageVersion' is not a date version like 2026.12.11 or 2026.12.11.1."
}

$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$work = Join-Path ([System.IO.Path]::GetTempPath()) "tcno-choco-$([guid]::NewGuid().ToString('N'))"
New-Item -ItemType Directory -Path $work | Out-Null
try {
  $release = Get-PublishedInstaller -Tag $Tag -Directory $work

  # Published packages are already at 2025.11.9. Chocolatey would treat 4.0.10 as older
  # than that and never offer it as an upgrade, so package versions stay date-based.
  if (-not $PackageVersion) {
    $published = $release.PublishedAt
    $PackageVersion = '{0}.{1}.{2}' -f $published.Year, $published.Month, $published.Day
  }

  $package = Join-Path $work 'package'
  Copy-Item -Recurse (Join-Path $root 'build\windows\chocolatey') $package
  Expand-TemplateTokens -Directory $package -Tokens @{
    '__PACKAGE_VERSION__'  = $PackageVersion
    '__APP_VERSION__'      = $Tag.Substring(1)
    '__TAG__'              = $Tag
    '__INSTALLER_URL__'    = $release.Url
    '__INSTALLER_SHA256__' = $release.Sha256.ToLower()
  }

  New-Item -ItemType Directory -Force -Path $OutputDirectory | Out-Null
  choco pack (Join-Path $package 'tcno-acc-switcher.nuspec') --output-directory (Resolve-Path $OutputDirectory).Path
  if ($LASTEXITCODE -ne 0) {
    throw "choco pack failed with exit code $LASTEXITCODE."
  }
} finally {
  Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}

Write-Host "Packed $Tag as tcno-acc-switcher $PackageVersion."
