param([Parameter(Mandatory)][string]$Package,[Parameter(Mandatory)][string]$Published,[string]$PreviousPackage)
$ErrorActionPreference='Stop'
$msi=(Resolve-Path -LiteralPath $Package).Path
$pub=(Resolve-Path -LiteralPath $Published).Path
$installer=New-Object -ComObject WindowsInstaller.Installer
function Get-MsiProperty($db,$name){
    $view=$db.OpenView("SELECT Value FROM Property WHERE Property='$name'")
    [void]$view.Execute()
    $record=$view.Fetch()
    if ($null -ne $record){$value=$record.StringData(1)}
    [void]$view.Close()
    return $value
}
$db=$installer.OpenDatabase($msi,0)
$version=Get-MsiProperty $db 'ProductVersion'
$expected = & "$PSScriptRoot\..\installer\Get-Version.ps1" -Published $pub
if ($version -ne $expected) { throw "Expected MSI version $expected, found $version" }
if((Get-MsiProperty $db 'ProductName') -ne 'Overhead'){throw 'Unexpected MSI product'}
if($PreviousPackage){
    $old=$installer.OpenDatabase((Resolve-Path -LiteralPath $PreviousPackage).Path,0)
    if((Get-MsiProperty $old 'UpgradeCode') -ne (Get-MsiProperty $db 'UpgradeCode')){throw 'Upgrade family changed'}
    if((Get-MsiProperty $old 'ProductCode') -eq (Get-MsiProperty $db 'ProductCode')){throw 'Major upgrade needs a new product code'}
    if(([version]$version) -le ([version](Get-MsiProperty $old 'ProductVersion'))){throw 'Product version did not increase'}
    $view=$db.OpenView('SELECT ActionProperty FROM Upgrade')
    [void]$view.Execute()
    $actions=while ($record=$view.Fetch()) {$record.StringData(1)}
    [void]$view.Close()
    if ($actions -notcontains 'WIX_UPGRADE_DETECTED'){throw 'Missing major upgrade detection row'}
}
$image=Join-Path ([IO.Path]::GetTempPath()) ('Overhead-MSI-image-'+[guid]::NewGuid().ToString('N'))
[void](New-Item -ItemType Directory -Path $image)
$log=Join-Path $image 'admin-install.log'
$process=Start-Process -FilePath msiexec.exe -ArgumentList "/a `"$msi`" /qn TARGETDIR=`"$image`" /L*v `"$log`"" -WindowStyle Hidden -Wait -PassThru
if ($process.ExitCode -ne 0){throw "Administrative extraction failed ($($process.ExitCode)). See $log"}
$app=@(Get-ChildItem $image -Recurse -File -Filter Overhead.exe)
if ($app.Count -ne 1){throw 'Expected one extracted app'}
$payload=$app[0].DirectoryName
foreach ($name in 'App.xbf','Overhead.pri') {
    $resource=Get-Item -LiteralPath (Join-Path $payload $name)
    if ($resource.Length -eq 0) {throw "Empty WinUI resource: $name"}
}
$files=@(Get-ChildItem $pub -Recurse -File | Where-Object {$_.Extension -ne '.pdb' -and $_.Name -notin 'Install.cmd','Install.ps1','Uninstall.ps1'})
if (@(Get-ChildItem $payload -Recurse -File).Count -ne $files.Count){throw 'Extracted file count differs from publish manifest'}
foreach($file in $files){
    $rel=$file.FullName.Substring($pub.Length+1)
    $actual=Join-Path $payload $rel
    if((Get-FileHash -LiteralPath $actual).Hash -ne (Get-FileHash -LiteralPath $file.FullName).Hash){throw "Payload differs: $rel"}
}
Write-Output "PASS MSI $version, $($files.Count) payload files extracted and SHA-256 matched. Image at $image"
$check=Start-Process -FilePath $app[0].FullName -WorkingDirectory $payload -ArgumentList '--verify-startup' -WindowStyle Hidden -PassThru
if (!$check.WaitForExit(20000)) {
    $check.Kill()
    throw 'Extracted WinUI startup timed out'
}
if ($check.ExitCode -ne 0) {throw "Extracted WinUI startup failed ($($check.ExitCode))"}
Write-Output "PASS extracted Release application loaded the Overview page"
