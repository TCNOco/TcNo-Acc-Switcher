$ErrorActionPreference = 'Stop'

# The installer cannot replace a running exe and does not report that it failed to.
Get-Process -Name 'TcNo-Acc-Switcher*' -ErrorAction SilentlyContinue | Stop-Process -Force

$packageArgs = @{
  packageName    = $env:ChocolateyPackageName
  softwareName   = 'TcNo Account Switcher*'
  fileType       = 'exe'
  url64bit       = '__INSTALLER_URL__'
  checksum64     = '__INSTALLER_SHA256__'
  checksumType64 = 'sha256'
  silentArgs     = '/S'
  validExitCodes = @(0)
}

Install-ChocolateyPackage @packageArgs
