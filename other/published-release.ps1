# Shared by chocolatey-release.ps1 and winget-release.ps1. Dot-source it.

# Downloads the installer of a published full release and checks who signed it.
function Get-PublishedInstaller {
  param(
    [Parameter(Mandatory = $true)][string]$Tag,
    [Parameter(Mandatory = $true)][string]$Directory
  )

  $repository = 'TCNOco/TcNo-Acc-Switcher'
  $installerAsset = 'TcNo.Account.Switcher.Installer.exe'

  if ($Tag -notmatch '^v\d+(\.\d+){1,3}$') {
    throw "'$Tag' is not a release tag like v4.0.10."
  }

  $headers = @{ Accept = 'application/vnd.github+json' }
  if ($env:GITHUB_TOKEN) {
    $headers.Authorization = "Bearer $env:GITHUB_TOKEN"
  }
  $release = Invoke-RestMethod -Headers $headers -Uri "https://api.github.com/repos/$repository/releases/tags/$Tag"
  if ($release.draft -or $release.prerelease) {
    throw "$Tag is a draft or pre-release. Only full releases are published to package managers."
  }

  $asset = $release.assets | Where-Object name -EQ $installerAsset
  if (-not $asset) {
    throw "$Tag has no '$installerAsset' asset."
  }

  $installer = Join-Path $Directory $installerAsset
  Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $installer

  $signature = Get-AuthenticodeSignature $installer
  if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Subject -notmatch 'CN=SignPath Foundation') {
    throw "Installer signature is not a valid SignPath signature: $($signature.Status)."
  }

  [pscustomobject]@{
    Url         = $asset.browser_download_url
    Sha256      = (Get-FileHash $installer -Algorithm SHA256).Hash
    PublishedAt = ([datetimeoffset]$release.published_at).UtcDateTime
  }
}

# Replaces __TOKENS__ in every file under a directory.
function Expand-TemplateTokens {
  param(
    [Parameter(Mandatory = $true)][string]$Directory,
    [Parameter(Mandatory = $true)][hashtable]$Tokens
  )

  foreach ($file in Get-ChildItem $Directory -Recurse -File) {
    $text = [System.IO.File]::ReadAllText($file.FullName)
    foreach ($token in $Tokens.Keys) {
      $text = $text.Replace($token, $Tokens[$token])
    }
    [System.IO.File]::WriteAllText($file.FullName, $text, [System.Text.UTF8Encoding]::new($false))
  }
}
