$ErrorActionPreference = 'Stop'

$keys = @(Get-UninstallRegistryKey -SoftwareName 'TcNo Account Switcher*')

if ($keys.Count -eq 0) {
  Write-Warning "$env:ChocolateyPackageName has already been uninstalled by other means."
  return
}
if ($keys.Count -gt 1) {
  Write-Warning "$($keys.Count) matching programs found, so nothing was uninstalled:"
  $keys | ForEach-Object { Write-Warning "- $($_.DisplayName)" }
  return
}

Get-Process -Name 'TcNo-Acc-Switcher*' -ErrorAction SilentlyContinue | Stop-Process -Force

$packageArgs = @{
  packageName    = $env:ChocolateyPackageName
  fileType       = 'exe'
  file           = $keys[0].UninstallString.Trim('"')
  silentArgs     = '/S'
  validExitCodes = @(0)
}

Uninstall-ChocolateyPackage @packageArgs
