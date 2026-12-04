param([Parameter(Mandatory)][string]$Package, [string]$PreviousPackage, [switch]$CheckProfile)
$ErrorActionPreference='Stop'
$data=Join-Path ([Environment]::GetFolderPath('ApplicationData')) 'Overhead'
$install=Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'Programs\Overhead'
$menu=Join-Path ([Environment]::GetFolderPath('Programs')) 'Overhead'
$run='HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
function Get-Startup { (Get-Item -LiteralPath $run -ErrorAction SilentlyContinue).GetValue('Overhead') }
function Has-Startup {
    (Test-Path -LiteralPath $run) -and $null -ne (Get-Startup)
}
$installer=New-Object -ComObject WindowsInstaller.Installer
$related=@($installer.RelatedProducts('{00C3F6B3-F9DF-4B75-A9DC-B348EFEB1D7B}') | Where-Object {$_})
if ((Test-Path -LiteralPath $data) -or (Test-Path -LiteralPath $install) -or
    (Test-Path -LiteralPath $menu) -or (Test-Path 'HKCU:\Software\Overhead') -or
    (Has-Startup) -or $related.Count) {
    if ($CheckProfile) { Write-Output 'Existing Overhead state. Lifecycle test skipped.'; return }
    throw 'Use a disposable Windows profile without existing Overhead state.'
}
if ($CheckProfile) { Write-Output 'No existing Overhead state found.'; return }
$candidate=(Resolve-Path -LiteralPath $Package).Path
if ($PreviousPackage){$previous=(Resolve-Path -LiteralPath $PreviousPackage).Path}
function Invoke-Msi($operation,$path){
    $p=Start-Process msiexec.exe -ArgumentList "$operation `"$path`" /qn /norestart" -WindowStyle Hidden -PassThru -Wait
    if($p.ExitCode -ne 0){throw "Windows Installer $operation failed with $($p.ExitCode)"}
}
function Check-Install {
    if (!(Test-Path (Join-Path $install 'Overhead.exe')) -or !(Test-Path (Join-Path $install 'Overhead.Engine.exe')) -or
        !(Test-Path (Join-Path $menu 'Overhead.lnk'))){throw 'Missing installed executable or Start menu shortcut'}
}
[void](New-Item -ItemType Directory -Path $data)
$settings=Join-Path $data 'settings.json'
$history=Join-Path $data 'history-v3.json'
[IO.File]::WriteAllText($settings,'{"Configured":false,"Enabled":false,"Radius":3}')
[IO.File]::WriteAllText($history,'{"Flights":[],"Delivered":["installer-fixture"]}')
$before=@((Get-FileHash $settings).Hash,(Get-FileHash $history).Hash)
if($previous){
    Invoke-Msi '/i' $previous
    Check-Install
    if ((Get-Startup) -notlike '*Overhead.exe" --background'){throw 'Previous package startup entry missing'}
    Remove-ItemProperty -LiteralPath $run -Name Overhead
}
Invoke-Msi '/i' $candidate
Check-Install
if ($previous -and (Has-Startup)) {throw 'Upgrade re-enabled disabled sign-in startup'}
if (!$previous -and (Get-Startup) -notlike '*Overhead.exe" --background'){throw 'Missing sign-in startup entry'}
if ((Get-FileHash $settings).Hash -ne $before[0] -or (Get-FileHash $history).Hash -ne $before[1]) {throw 'Install changed user data'}
Invoke-Msi '/x' $candidate
if ((Test-Path (Join-Path $install 'Overhead.exe')) -or (Test-Path (Join-Path $menu 'Overhead.lnk')) -or (Has-Startup)) {throw 'Uninstall left an executable, shortcut or startup entry'}
if ((Get-FileHash $settings).Hash -ne $before[0] -or (Get-FileHash $history).Hash -ne $before[1]) {throw 'Uninstall changed user data'}
# Remove exactly the two fixtures this run created. Any unexpected file remains for inspection.
Remove-Item -LiteralPath $settings,$history
if (!(Get-ChildItem -LiteralPath $data -Force)){[IO.Directory]::Delete($data)}
Write-Output 'PASS per-user MSI lifecycle and preservation of synthetic settings and history'
