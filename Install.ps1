$ErrorActionPreference = 'Stop'
$dir = Join-Path $env:LOCALAPPDATA 'Programs\Overhead'
$app = Join-Path $dir 'Overhead.exe'
if (!(Test-Path "$PSScriptRoot\Overhead.exe") -or !(Test-Path "$PSScriptRoot\Overhead.Engine.exe")) { throw 'Run Build-and-install.cmd from the source folder first.' }
if ($PSScriptRoot -eq $dir) {throw 'Run the installer from the extracted distribution folder, not the installed folder.'}
$old = Get-Process -Name Overhead -ErrorAction SilentlyContinue | Where-Object {$_.Path -eq $app}
if ($old) {
  # Only terminate this app's installed executable, not unrelated processes.
  if (Test-Path (Join-Path $dir 'Overhead.Engine.exe')) { Start-Process -FilePath $app -ArgumentList '--quit' -Wait; $old | Wait-Process -Timeout 8 -ErrorAction SilentlyContinue }
  $old | Where-Object {!$_.HasExited} | Stop-Process -Force
}
New-Item -ItemType Directory -Path $dir -Force | Out-Null
Copy-Item "$PSScriptRoot\*" $dir -Recurse -Force
$shortcutDir = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\Overhead'
New-Item -ItemType Directory -Path $shortcutDir -Force | Out-Null
$w = New-Object -ComObject WScript.Shell
$s = $w.CreateShortcut((Join-Path $shortcutDir 'Overhead.lnk')); $s.TargetPath=$app; $s.WorkingDirectory=$dir; $s.IconLocation="$app,0"; $s.Description='Aircraft overhead notifications'; $s.Save()
Remove-Item (Join-Path $shortcutDir 'Uninstall Overhead.lnk') -ErrorAction SilentlyContinue
$run='HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'; New-Item $run -Force | Out-Null
$config=Join-Path $env:APPDATA 'Overhead\settings.json'; $startup=$true
if(Test-Path $config) {try {$saved=Get-Content $config -Raw | ConvertFrom-Json; if($null -ne $saved.Startup){$startup=[bool]$saved.Startup}} catch {}}
if($startup){Set-ItemProperty $run Overhead ('"'+$app+'" --background')} else {Remove-ItemProperty $run Overhead -ErrorAction SilentlyContinue}
$uninstall='HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Overhead'; New-Item $uninstall -Force | Out-Null
$uninstallCmd='powershell.exe -NoProfile -ExecutionPolicy Bypass -File "'+(Join-Path $dir 'Uninstall.ps1')+'"'
$version = ([version](Get-Item -LiteralPath "$dir\Overhead.dll").VersionInfo.FileVersion).ToString(3)
@{DisplayName='Overhead';DisplayVersion=$version;Publisher='Overhead';DisplayIcon=$app;InstallLocation=$dir;UninstallString=$uninstallCmd;NoModify=1;NoRepair=1}.GetEnumerator() | ForEach-Object {Set-ItemProperty $uninstall $_.Key $_.Value}
Remove-Item (Join-Path $dir 'OverheadSetup.exe') -ErrorAction SilentlyContinue
Start-Process $app
