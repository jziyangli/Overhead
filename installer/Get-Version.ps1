param(
    [string]$Project = "$PSScriptRoot\..\app\Overhead.csproj",
    [string]$Tag,
    [string]$Published
)
$ErrorActionPreference = 'Stop'
$version = [string]([xml](Get-Content -LiteralPath $Project -Raw)).Project.PropertyGroup.Version
if ($version -cnotmatch '^(0|[1-9][0-9]{0,2})\.(0|[1-9][0-9]{0,2})\.(0|[1-9][0-9]{0,4})\z' -or
    [int]$Matches[1] -gt 255 -or [int]$Matches[2] -gt 255 -or [int]$Matches[3] -gt 65534) {
    throw "Invalid installer version '$version'. Use three numbers up to 255.255.65534."
}
if ($Tag -and $Tag -cne "v$version") { throw "Expected tag v$version, received '$Tag'." }
if ($Published) {
    $dll = Get-Item -LiteralPath (Join-Path $Published 'Overhead.dll')
    if ($dll.VersionInfo.FileVersion -ne "$version.0") {
        throw "Published app does not match $version. Rebuild before packaging."
    }
}
$version
