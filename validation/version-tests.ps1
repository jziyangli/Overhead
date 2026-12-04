$ErrorActionPreference = 'Stop'
$readVersion = "$PSScriptRoot\..\installer\Get-Version.ps1"
$fixture = [IO.Path]::GetTempFileName()
try {
    foreach ($value in '0.0.1','1.0.0','2.2.7','255.255.65534','256.0.0','1.256.0','1.1.65535','1.2','01.2.3','1.2.3.4','2.0.0-beta','') {
        [IO.File]::WriteAllText($fixture, "<Project><PropertyGroup><Version>$value</Version></PropertyGroup></Project>")
        if ($value -in '0.0.1','1.0.0','2.2.7','255.255.65534') {
            if ((& $readVersion -Project $fixture -Tag "v$value") -cne $value) { throw "Incorrect version for $value" }
            $tag = 'v2.2.6'
        } else {
            $tag = ''
        }
        try { & $readVersion -Project $fixture -Tag $tag }
        catch {
            if ($_.Exception.Message -notmatch '^(Invalid installer version|Expected tag)') { throw }
            continue
        }
        throw "Unexpectedly accepted '$value' with tag '$tag'"
    }
} finally {
    [IO.File]::Delete($fixture)
}
Write-Output 'PASS installer version boundaries, malformed versions and mismatched tags'
