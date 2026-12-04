$ErrorActionPreference='Stop'
$dir=Join-Path $env:LOCALAPPDATA 'Programs\Overhead';$app=Join-Path $dir 'Overhead.exe'
$running=Get-Process -Name Overhead -ErrorAction SilentlyContinue | Where-Object {$_.Path -eq $app}
if($running){Start-Process $app -ArgumentList '--quit' -Wait; $running | Wait-Process -Timeout 8 -ErrorAction SilentlyContinue; $running | Where-Object {!$_.HasExited} | Stop-Process -Force}
Remove-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' Overhead -ErrorAction SilentlyContinue
Remove-Item 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Overhead' -Recurse -Force -ErrorAction SilentlyContinue
Remove-Item (Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\Overhead') -Recurse -Force -ErrorAction SilentlyContinue
Set-Location $env:TEMP
Remove-Item $dir -Recurse -Force
# Retain user settings and history for a future reinstall.
