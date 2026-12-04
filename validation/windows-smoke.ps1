param([Parameter(Mandatory)][string]$Executable, [switch]$Live, [switch]$Geocode, [switch]$MeasureIdle,
    [ValidateSet('adsb.lol','adsb.fi','airplanes.live')][string]$Provider='adsb.lol')
$ErrorActionPreference='Stop'
$exe=(Resolve-Path -LiteralPath $Executable).Path
if ($exe -notmatch '\\bin\\x64\\Debug\\' -or [IO.Path]::GetFileName($exe) -ne 'Overhead.exe') { throw 'Supply the Debug x64 Overhead.exe with test-profile support.' }
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
$session=[guid]::NewGuid().ToString('N')
$env:OVERHEAD_TEST_SESSION=$session
$root=Join-Path ([IO.Path]::GetTempPath()) "Overhead-validation-$session"
$data=Join-Path $root 'Overhead'
[void](New-Item -Type Directory -Path $data)
$utf8=New-Object Text.UTF8Encoding($false)
function Save-Fixture($name,$value) {
    [IO.File]::WriteAllText((Join-Path $data $name),($value | ConvertTo-Json -Depth 10),$utf8)
}
Save-Fixture 'settings.json' @{Configured=$true; Enabled=$true; Lat=0; Lon=0; Notifications=$true; APIKey='synthetic-ipc-key'}
$time=[DateTimeOffset]::UtcNow.AddMinutes(-5).ToString('o')
Save-Fixture 'presence-v1.json' @{Version=2; RetryProvider='adsb.lol'; RetryUntil=[DateTimeOffset]::UtcNow.AddHours(1).ToString('o'); Pending=@(@{Time=$time;Sample=@{hex='abc123';flight='TEST123';desc='Test aircraft';Distance=1;Alt=5000;AltBasis='pressure alt.'}})}
if ($Live) {
    # Public airport coordinates and the anonymous tier; one fixed-interval request.
    Save-Fixture 'settings.json' @{Configured=$true; Enabled=$true; Provider=$Provider; Lat=47.45; Lon=-122.31; Radius=8; Adaptive=$false; EstimatedCrossings=$false; Notifications=$false; Interval=600}
    Save-Fixture 'presence-v1.json' @{Version=2}
}
if ($Geocode) {
    if ($Live){throw 'Run the live aircraft and geocoding checks separately.'}
    Save-Fixture 'settings.json' @{Configured=$false; Enabled=$false; Lat=0; Lon=0; LocationSource='address'; Notifications=$false}
}
function Wait-Until($description,[scriptblock]$condition) {
    $limit=[DateTime]::UtcNow.AddSeconds(25)
    do { $result=& $condition; if ($result) { return $result }; Start-Sleep -Milliseconds 200 } while ([DateTime]::UtcNow -lt $limit)
    throw "Timed out waiting for $description"
}
function Find-Control($name) {
    $condition=[Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty,$name)
    $window.FindFirst([Windows.Automation.TreeScope]::Descendants,$condition)
}
function Choose($name) {
    $control=Wait-Until $name { Find-Control $name }
    foreach($pattern in @([Windows.Automation.SelectionItemPattern]::Pattern,[Windows.Automation.InvokePattern]::Pattern)) {
        $action=$null
        if($control.TryGetCurrentPattern($pattern,[ref]$action)){
            if($pattern -eq [Windows.Automation.SelectionItemPattern]::Pattern){$action.Select()}else{$action.Invoke()}
            return
        }
    }
    throw "No selection or invocation pattern for $name"
}
$app=Start-Process -FilePath $exe -ArgumentList '--background' -WindowStyle Hidden -PassThru
try {
    $history=Join-Path $data 'history-v3.json'
    if ($Geocode) {
        Wait-Until 'history initialization' {Test-Path $history} | Out-Null
        $activate=Start-Process -FilePath $exe -WindowStyle Hidden -PassThru
        if (!$activate.WaitForExit(10000)){throw 'Test app activation failed'}
        $window=Wait-Until 'foreground window' {
            $app.Refresh()
            if ($app.MainWindowHandle -ne 0){[Windows.Automation.AutomationElement]::FromHandle($app.MainWindowHandle)}
        }
        Choose 'Settings'
        $address=Wait-Until 'Census address input' { Find-Control 'U.S. street address' }
        $address.GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern).SetValue('600 4th Ave, Seattle, WA 98104')
        Choose 'Find address'
        Wait-Until 'matched address preview' { (Find-Control 'Apply location').Current.IsEnabled } | Out-Null
        Choose 'Apply location'
        Wait-Until 'saved public Seattle address' {
            $saved=Get-Content (Join-Path $data 'settings.json') -Raw | ConvertFrom-Json
            $saved.LocationSource -eq 'address' -and $saved.Lat -gt 47.59 -and $saved.Lat -lt 47.62 -and $saved.Lon -gt -122.35 -and $saved.Lon -lt -122.31
        } | Out-Null
        Write-Output 'PASS live Census geocoding through WinUI and saved public Seattle coordinates'
        return
    }
    if ($Live) {
        $journal=Join-Path $data 'presence-v1.json'
        Wait-Until 'live telemetry snapshot' {
            $state=Get-Content $journal -Raw | ConvertFrom-Json
            if ($state.RetryProvider) {throw "Provider returned a failure. Cooldown persisted for $($state.RetryProvider)."}
            $state.Tracker.LastSnapshot -and ([datetimeoffset]$state.Tracker.LastSnapshot).Year -gt 2000
        } | Out-Null
        Start-Sleep -Seconds 5
        $state=Get-Content $journal -Raw | ConvertFrom-Json
        $saved=Get-Content $history -Raw | ConvertFrom-Json
        $app.Refresh()
        Write-Output "PASS live $Provider snapshot. Polls $($state.Budgets.$Provider.Used), saved encounters $($saved.Flights.Count), UI working set $([math]::Round($app.WorkingSet64/1MB)) MiB."
        return
    }
    Wait-Until 'persisted engine encounter' { (Test-Path $history) -and ((Get-Content -LiteralPath $history -Raw | ConvertFrom-Json).Delivered.Count -eq 1) } | Out-Null
    $settings=Get-Content (Join-Path $data 'settings.json') -Raw | ConvertFrom-Json
    if ($settings.APIKey -or !$settings.EncryptedAPIKey) {throw 'Legacy credential was not protected'}
    $journal=Join-Path $data 'presence-v1.json'
    Wait-Until 'persisted acknowledgment' { !((Get-Content $journal -Raw | ConvertFrom-Json).Pending) } | Out-Null
    function Worker {
        Get-CimInstance Win32_Process -Filter "ParentProcessId=$($app.Id) AND Name='Overhead.Engine.exe'" |
            Where-Object {$_.ExecutablePath -eq (Join-Path ([IO.Path]::GetDirectoryName($exe)) 'Overhead.Engine.exe')}
    }
    $child=Wait-Until 'test worker' {Worker}
    if ($MeasureIdle) {
        $worker=Get-Process -Id $child.ProcessId
        $app.Refresh()
        $cpu=@($app.TotalProcessorTime.TotalMilliseconds,$worker.TotalProcessorTime.TotalMilliseconds)
        $handles=@($app.HandleCount,$worker.HandleCount)
        $clock=[Diagnostics.Stopwatch]::StartNew()
        Start-Sleep -Seconds 60
        $clock.Stop()
        $app.Refresh()
        $worker.Refresh()
        $i=0
        foreach ($sample in @($app,$worker)) {
            $used=$sample.TotalProcessorTime.TotalMilliseconds-$cpu[$i]
            $cpuPercent=100*$used/$clock.Elapsed.TotalMilliseconds
            Write-Output ('{0}: {1:N2}% of one core, {2:N1} MiB working set, {3:+0;-0;0} handle change in {4:N1}s' -f $sample.ProcessName,$cpuPercent,($sample.WorkingSet64/1MB),($sample.HandleCount-$handles[$i]),$clock.Elapsed.TotalSeconds)
            $i++
        }
        return
    }
    Stop-Process -Id $child.ProcessId -Force
    Wait-Until 'replacement worker after crash' {Worker | Where-Object {$_.ProcessId -ne $child.ProcessId}} | Out-Null
    $app.Refresh()
    if ($app.MainWindowHandle -ne 0) {throw 'Configured background launch displayed a main window'}
    $secondary=Start-Process -FilePath $exe -WindowStyle Hidden -PassThru
    if (!$secondary.WaitForExit(10000)) {throw 'Second instance did not exit'}
    $window=Wait-Until 'activation of original window' {
        $app.Refresh()
        if ($app.MainWindowHandle -ne 0) {[Windows.Automation.AutomationElement]::FromHandle($app.MainWindowHandle)}
    }
    for($i=0;$i -lt 5;$i++){
        Choose 'Flight history'
        Wait-Until 'rendered flight history' {Find-Control 'Clear history'} | Out-Null
        Choose 'Settings'
        Wait-Until 'rendered settings' {Find-Control 'Send test'} | Out-Null
        Choose 'Overview'
        Wait-Until 'rendered overview' {Find-Control 'Change detection settings'} | Out-Null
    }
    $window.GetCurrentPattern([Windows.Automation.WindowPattern]::Pattern).Close()
    Wait-Until 'close-to-tray' {
        $app.Refresh()
        !$app.HasExited -and $app.MainWindowHandle -eq 0
    } | Out-Null
    $background=Start-Process -FilePath $exe -ArgumentList '--background' -WindowStyle Hidden -PassThru
    if (!$background.WaitForExit(10000)){throw 'Duplicate background process did not exit'}
    $app.Refresh()
    if ($app.MainWindowHandle -ne 0){throw 'Background activation reopened the window'}
    $foreground=Start-Process -FilePath $exe -WindowStyle Hidden -PassThru
    if (!$foreground.WaitForExit(10000)){throw 'Duplicate foreground process did not exit'}
    $window=Wait-Until 'reopening from tray' {
        $app.Refresh()
        if ($app.MainWindowHandle -ne 0){[Windows.Automation.AutomationElement]::FromHandle($app.MainWindowHandle)}
    }
    Choose 'Pause monitoring'
    Wait-Until 'persisted pause' { !(Get-Content (Join-Path $data 'settings.json') -Raw | ConvertFrom-Json).Enabled } | Out-Null
    Choose 'Resume monitoring'
    Wait-Until 'persisted resume' { (Get-Content (Join-Path $data 'settings.json') -Raw | ConvertFrom-Json).Enabled } | Out-Null
    Choose 'Settings'
    Choose 'Send test'
    Wait-Until 'native notification submission status' {Find-Control 'Test sent. Windows controls whether a banner appears.'} | Out-Null
    if ((Get-Content $history -Raw | ConvertFrom-Json).Flights.Count -ne 1){throw 'Duplicate history record after recovery'}
    $ownedWorker=Get-Process -Id (Wait-Until 'running test worker' {Worker}).ProcessId
    $app.Kill()
    if (!$app.WaitForExit(10000) -or !$ownedWorker.WaitForExit(10000)){throw 'Worker survived frontend crash'}
    # Recreate the durable state when history committed but the ACK was lost.
    $state=Get-Content $journal -Raw | ConvertFrom-Json
    $pending=@(@{Time=$time;Sample=@{hex='abc123';flight='TEST123';desc='Test aircraft';Distance=1;Alt=5000;AltBasis='pressure alt.'}})
    $state | Add-Member -NotePropertyName Pending -NotePropertyValue $pending -Force
    Save-Fixture 'presence-v1.json' $state
    $app=Start-Process -FilePath $exe -ArgumentList '--background' -WindowStyle Hidden -PassThru
    Wait-Until 'replayed encounter acknowledged after full app restart' {
        !((Get-Content $journal -Raw | ConvertFrom-Json).Pending)
    } | Out-Null
    $reopened=Get-Content $history -Raw | ConvertFrom-Json
    if ($reopened.Flights.Count -ne 1 -or $reopened.Delivered.Count -ne 1){throw 'Repeated encounter after frontend restart'}
    Write-Output 'PASS background launch, credential migration, close to tray, single-instance activation, worker and frontend crash recovery, lost ACK replay, repeated UI navigation, persisted pause/resume and native notification submission'
} finally {
    if (!$app.HasExited) {
        $quit=Start-Process -FilePath $exe -ArgumentList '--quit' -WindowStyle Hidden -PassThru
        if (!$quit.WaitForExit(10000) -or !$app.WaitForExit(10000)){throw 'Test instance failed to shut down'}
    }
    Remove-Item Env:OVERHEAD_TEST_SESSION
}
