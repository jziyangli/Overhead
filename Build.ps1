param([switch]$Install, [string]$PublishDirectory)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
if (-not [Environment]::Is64BitOperatingSystem) { throw 'Windows 11 x64 is required.' }
$vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
if (!(Test-Path $vswhere)) { throw 'Install Visual Studio 2026 (18.0 or later) with the WinUI application development workload and .NET 10 SDK, then rerun.' }
$msbuild = & $vswhere -latest -version '[18.0,)' -products '*' -requires Microsoft.Component.MSBuild -find 'MSBuild\Current\Bin\amd64\MSBuild.exe' | Select-Object -First 1
if (!$msbuild) { throw 'Install Visual Studio 2026 (18.0 or later) with MSBuild and the WinUI workload.' }
$go = (Get-Command go -ErrorAction SilentlyContinue).Source
if (!$go) { $go = Join-Path $PSScriptRoot '.build-tools\go\bin\go.exe' }
if (!(Test-Path $go)) { throw 'Install Go 1.23 or later to build the Windows monitoring worker.' }
Push-Location engine
try {
    & $go build -trimpath -ldflags '-s -w' -o ../app/Overhead.Engine.exe ./cmd/worker
    if ($LASTEXITCODE) { throw 'Go worker build failed.' }
} finally { Pop-Location }
$out = Join-Path $PSScriptRoot 'dist'
if ($PublishDirectory) {
    $out = [IO.Path]::GetFullPath($PublishDirectory)
    if (Test-Path $out) { throw 'Choose a new publish directory.' }
} elseif (Test-Path $out) {
    $item = Get-Item -LiteralPath $out -Force
    if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $item.FullName -ne [IO.Path]::Combine($PSScriptRoot,'dist')) {
        throw 'Unexpected publish directory location.'
    }
    Remove-Item -LiteralPath $item.FullName -Recurse -Force
}
& $msbuild "$PSScriptRoot\app\Overhead.csproj" /restore /t:Publish /p:Configuration=Release /p:Platform=x64 /p:RuntimeIdentifier=win-x64 /p:SelfContained=true "/p:PublishDir=$out\" /verbosity:minimal
if ($LASTEXITCODE -ne 0) { throw "WinUI build failed (exit $LASTEXITCODE)." }
foreach($f in @('Overhead.exe','Overhead.Engine.exe','Overhead.ico','App.xbf','Overhead.pri')) {if (!(Test-Path (Join-Path $out $f))) {throw "Missing publish file: $f"}}
Copy-Item "$PSScriptRoot\Install.ps1","$PSScriptRoot\Uninstall.ps1","$PSScriptRoot\Install.cmd" $out
if ($Install) { & "$out\Install.ps1" }
else { Write-Host "Build complete: $out" }
