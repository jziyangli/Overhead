param([switch]$SkipAppBuild, [string]$PublishDirectory)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
if (!$SkipAppBuild) { & "$PSScriptRoot\Build.ps1" -PublishDirectory $PublishDirectory }
$dist = Join-Path $PSScriptRoot 'dist'
if ($PublishDirectory) { $dist = (Resolve-Path -LiteralPath $PublishDirectory).Path }
$version = & "$PSScriptRoot\installer\Get-Version.ps1" -Published $dist
foreach($file in 'Overhead.exe','Overhead.Engine.exe','Overhead.ico','Microsoft.UI.Xaml.dll','App.xbf','Overhead.pri') {
    if (!(Test-Path (Join-Path $dist $file))) { throw "Missing published app file: $file. Compile the WinUI application first." }
}
$tool = Join-Path $PSScriptRoot '.build-tools'
$wix = Join-Path $tool 'wix.exe'
if (!(Test-Path $wix)) {
    & dotnet tool install wix --version 5.0.2 --tool-path $tool
    if ($LASTEXITCODE -ne 0) { throw 'WiX installation failed.' }
}
$extension = Join-Path $PSScriptRoot '.wix\extensions\WixToolset.UI.wixext\5.0.2\wixext5\WixToolset.UI.wixext.dll'
if (!(Test-Path $extension)) {
    & $wix extension add WixToolset.UI.wixext/5.0.2
    if ($LASTEXITCODE -ne 0) { throw 'WiX UI extension installation failed.' }
}
# Generate a deterministic component per published file with a per-user registry key path.
# Install scripts are not shipped inside the MSI.
$ns = 'http://wixtoolset.org/schemas/v4/wxs'
$xml = New-Object System.Xml.XmlDocument
function Add-Node($parent, [string]$name, [hashtable]$attrs) {
    $n = $xml.CreateElement($name,$ns)
    foreach($key in $attrs.Keys) { $n.SetAttribute($key,[string]$attrs[$key]) }
    [void]$parent.AppendChild($n)
    return ,$n
}
function Hash([string]$s) {
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try { return ([BitConverter]::ToString($sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($s.ToLowerInvariant())))).Replace('-','').Substring(0,32) }
    finally { $sha.Dispose() }
}
function Stable-Guid([string]$s) { return [guid]::ParseExact((Hash ('Overhead.MSI/'+$s)),'N').ToString('B') }
$root = Add-Node $xml Wix @{}
$fragment = Add-Node $root Fragment @{}
$dirRef = Add-Node $fragment DirectoryRef @{Id='INSTALLFOLDER'}
$groupFragment = Add-Node $root Fragment @{}
$group = Add-Node $groupFragment ComponentGroup @{Id='PayloadFiles'}
$directories = @{' '=$dirRef}
function Ensure-Dir([string]$rel) {
    if ([string]::IsNullOrEmpty($rel)) { return ,$dirRef }
    if ($directories.ContainsKey($rel)) { return ,$directories[$rel] }
    $parent = Ensure-Dir ([IO.Path]::GetDirectoryName($rel))
    $node = Add-Node $parent Directory @{Id=('D'+(Hash $rel)); Name=([IO.Path]::GetFileName($rel))}
    $directories[$rel] = $node
    return ,$node
}
Get-ChildItem $dist -File -Recurse | Sort-Object FullName | ForEach-Object {
    $rel = $_.FullName.Substring($dist.Length+1)
    if ($rel -notin @('Install.ps1','Uninstall.ps1','Install.cmd') -and $_.Extension -ne '.pdb') {
        $hash = Hash $rel
        $dir = Ensure-Dir ([IO.Path]::GetDirectoryName($rel))
        $component = Add-Node $dir Component @{Id=('C'+$hash); Guid=(Stable-Guid $rel)}
        [void](Add-Node $component File @{Id=('F'+$hash); Source=$_.FullName})
        [void](Add-Node $component RegistryValue @{Root='HKCU'; Key='Software\Overhead\Installer\Files'; Name=$hash; Type='integer'; Value='1'; KeyPath='yes'})
        [void](Add-Node $component RemoveFolder @{Id=('R'+$hash); On='uninstall'})
        [void](Add-Node $group ComponentRef @{Id=('C'+$hash)})
    }
}
$output = Join-Path $PSScriptRoot 'msi'
New-Item -ItemType Directory -Force $output | Out-Null
$generated = Join-Path $output 'Payload.wxs'
$xml.Save($generated)
$msi = Join-Path $output "Overhead-$version-x64.msi"
& $wix build -arch x64 -ext WixToolset.UI.wixext -d "ProductVersion=$version" -bindpath "Payload=$dist" installer\Overhead.wxs $generated -o $msi
if ($LASTEXITCODE -ne 0 -or !(Test-Path $msi)) { throw 'MSI build failed.' }
Write-Host "MSI created: $msi"
$hash = (Get-FileHash $msi -Algorithm SHA256).Hash
"$hash  $([IO.Path]::GetFileName($msi))" | Set-Content -LiteralPath "$msi.sha256" -Encoding ascii
Write-Host "SHA-256: $hash"
