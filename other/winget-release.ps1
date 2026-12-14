# Writes the Winget manifests for a published GitHub release.
# Run by .github/workflows/winget.yml; also works locally, and never submits.
param(
  [Parameter(Mandatory = $true)][string]$Tag,
  [Parameter(Mandatory = $true)][string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'published-release.ps1')

if (Test-Path $OutputDirectory) {
  throw "$OutputDirectory already exists."
}

$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$work = Join-Path ([System.IO.Path]::GetTempPath()) "tcno-winget-$([guid]::NewGuid().ToString('N'))"
New-Item -ItemType Directory -Path $work | Out-Null
try {
  $release = Get-PublishedInstaller -Tag $Tag -Directory $work

  New-Item -ItemType Directory -Path $OutputDirectory | Out-Null
  Copy-Item (Join-Path $root 'build\windows\winget\*.yaml') $OutputDirectory
  Expand-TemplateTokens -Directory (Resolve-Path $OutputDirectory).Path -Tokens @{
    '__APP_VERSION__'      = $Tag.Substring(1)
    '__TAG__'              = $Tag
    '__RELEASE_DATE__'     = $release.PublishedAt.ToString('yyyy-MM-dd')
    '__INSTALLER_URL__'    = $release.Url
    '__INSTALLER_SHA256__' = $release.Sha256
  }
} finally {
  Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}

Write-Host "Wrote Winget manifests for $Tag to $OutputDirectory."
