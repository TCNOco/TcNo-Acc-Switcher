# Builds the Chocolatey package for a published GitHub release.
# Run by .github/workflows/chocolatey.yml; also works locally, and never pushes.
param(
  [Parameter(Mandatory = $true)][string]$Tag,
  [Parameter(Mandatory = $true)][string]$OutputDirectory,
  # Only needed for a second release on the same day, e.g. 2026.12.11.1
  [string]$PackageVersion
)

$ErrorActionPreference = 'Stop'

$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$repository = 'TCNOco/TcNo-Acc-Switcher'
$installerAsset = 'TcNo.Account.Switcher.Installer.exe'

if ($Tag -notmatch '^v\d+(\.\d+){1,3}$') {
  throw "'$Tag' is not a release tag like v4.0.10."
}
if ($PackageVersion -and $PackageVersion -notmatch '^\d{4}\.\d{1,2}\.\d{1,2}(\.\d+)?$') {
  throw "'$PackageVersion' is not a date version like 2026.12.11 or 2026.12.11.1."
}

$headers = @{ Accept = 'application/vnd.github+json' }
if ($env:GITHUB_TOKEN) {
  $headers.Authorization = "Bearer $env:GITHUB_TOKEN"
}
$release = Invoke-RestMethod -Headers $headers -Uri "https://api.github.com/repos/$repository/releases/tags/$Tag"
if ($release.draft -or $release.prerelease) {
  throw "$Tag is a draft or pre-release. Only full releases go to Chocolatey."
}

$asset = $release.assets | Where-Object name -EQ $installerAsset
if (-not $asset) {
  throw "$Tag has no '$installerAsset' asset."
}

# Published packages are already at 2025.11.9. Chocolatey would treat 4.0.10 as older
# than that and never offer it as an upgrade, so package versions stay date-based.
if (-not $PackageVersion) {
  $published = ([datetimeoffset]$release.published_at).UtcDateTime
  $PackageVersion = '{0}.{1}.{2}' -f $published.Year, $published.Month, $published.Day
}

$work = Join-Path ([System.IO.Path]::GetTempPath()) "tcno-choco-$([guid]::NewGuid().ToString('N'))"
New-Item -ItemType Directory -Path $work | Out-Null
try {
  $installer = Join-Path $work $installerAsset
  Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $installer

  $signature = Get-AuthenticodeSignature $installer
  if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Subject -notmatch 'CN=SignPath Foundation') {
    throw "Installer signature is not a valid SignPath signature: $($signature.Status)."
  }

  $tokens = @{
    '__PACKAGE_VERSION__'  = $PackageVersion
    '__APP_VERSION__'      = $Tag.Substring(1)
    '__TAG__'              = $Tag
    '__INSTALLER_URL__'    = $asset.browser_download_url
    '__INSTALLER_SHA256__' = (Get-FileHash $installer -Algorithm SHA256).Hash.ToLower()
  }

  $package = Join-Path $work 'package'
  Copy-Item -Recurse (Join-Path $root 'build\windows\chocolatey') $package
  foreach ($file in Get-ChildItem $package -Recurse -File) {
    $text = [System.IO.File]::ReadAllText($file.FullName)
    foreach ($token in $tokens.Keys) {
      $text = $text.Replace($token, $tokens[$token])
    }
    [System.IO.File]::WriteAllText($file.FullName, $text, [System.Text.UTF8Encoding]::new($false))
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
