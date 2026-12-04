param([switch]$Race)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$go = (Get-Command go -ErrorAction SilentlyContinue).Source
if (!$go) { $go = Join-Path $PSScriptRoot '.build-tools\go\bin\go.exe' }
if (!(Test-Path -LiteralPath $go)) { throw 'Install Go to test the worker. Test Explorer can run the .NET tests separately.' }
Push-Location engine
try {
    & $go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go static analysis failed.' }
    $options = @('-count=1','-cover')
    if ($Race) { $options += '-race' }
    & $go test @options ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go tests failed.' }
} finally { Pop-Location }
dotnet test tests/Overhead.Tests/Overhead.Tests.csproj --configuration Release --logger 'trx;LogFileName=domain-tests.trx'
if ($LASTEXITCODE -ne 0) { throw '.NET tests failed.' }
