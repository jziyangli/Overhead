# Windows handover and release evidence

## Notification backlog, December 6, 2026

The Debug x64 solution built and all 70 xUnit tests passed. Simulated cases include an eight-hour lock and sleep, resume before unlock, a short suspension, delayed delivery, future timestamps, clock rollback and 50 encounters in a burst. The offline Windows smoke script passed native test notification submission, tray activation, pause and resume, process crashes and lost acknowledgment replay. No actual workstation lock or power transition was performed.

For manual acceptance, lock the PC during traffic and repeat with sleep longer than a minute. Verify that prior encounters do not produce a burst on return, that recorded flights remain in history and that a new pass can trigger a banner. Check with Do not disturb both on and off.

## Unreleased interface review, December 4, 2026

With a disposable paused profile and synthetic history, inspected Overview, Settings and Flight history on Windows 11. Switched from light to dark and verified dark mode persisted after relaunch. A temporary 420 × 640 preview exposed a menu button overlapping the page title and a floating number spinner covering another field. Rechecked the reserved menu area, inline spinners, Change area focus, Tab to Altitude reference, history expansion and Escape to cancel clearing. Removed the preview override and inspected the normal launch size and expanded flight details again.

Visual Studio x64 Debug and Release builds each passed all 61 xUnit cases. The layout cases exercise launch sizing at 100%, 125%, 150% and 200% DPI, limited work areas and reflow with enlarged text. Go vet, ordinary and race tests, and the offline worker process smoke test passed. Build-MSI and validate-msi matched all 512 files and launched the extracted Release Overview. This local development package retains version 1.0.0.

Manual follow-up includes mixed-DPI displays, enlarged Windows text, high contrast, Narrator, clipboard feedback and tray pause with unsaved edits. This pass did not exercise sign-in, live monitoring or notification banners.

## 1.0.0 version reset, December 4, 2026

Windows PowerShell version tests, the v1.0.0 project/tag comparison, lifecycle script parsing and all four release review tests passed locally. The existing MSI downgrade guard remains active. The tag workflow tests uninstalling the 2.2.7 development build before installing 1.0.0 on a disposable runner. This is a fresh install, so sign-in startup defaults to enabled. Later version tags use the ordinary in-place upgrade checks.

## 2.2.7 first GitHub release candidate, December 4, 2026

The local Windows build passed version tests and the worker subprocess smoke test. `Build-MSI.ps1 -PublishDirectory .build-tools\publish-2.2.7` produced an unsigned x64 package. The README checksum command matched. `validation/validate-msi.ps1` with the 2.2.6 previous package passed upgrade metadata checks, all 512 payload comparisons and isolated Release Overview startup. The four release review tests and local documentation link checks passed. The tag workflow separately checks an actual upgrade on a disposable runner. Interactive Windows sign-in, visible notification banners and live monitoring still need acceptance on this candidate.

## Shared release review, December 4, 2026

`python validation/test_release_review.py -v` passed four local temporary-repository tests covering direct commits, mixed authors, Unicode, merges, squash merges, first-release history, numeric tag ordering, unpublished tags, reverts and divergent releases.

## Versioned installer workflow, December 4, 2026

[GitHub Actions run 47374174709](https://github.com/jziyangli/Overhead/actions/runs/47374174709) passed on `dd0a06f`. Linux race tests and vet, Windows Go checks, process smoke, all 46 .NET tests, WinUI publish and WiX packaging succeeded. The disposable runner verified all 512 files, loaded Overview, installed and removed 2.2.6, checked the startup entry and preserved synthetic settings and history. An actual upgrade and sign-in remain untested. The branch run skipped draft creation as intended.

The hosted MSI SHA-256 was `3A47411CA79571E0FE36F4789AC6D7744608D2763B7ED4E00D545B6FE2E08726`. Use the checksum bundled with each build. The earlier local package below was built separately.

Windows PowerShell passed `validation/version-tests.ps1`, including malformed versions, numeric limits and conflicting tags. Repackaging the 2.2.6 publish directory with `Build-MSI.ps1 -SkipAppBuild` produced a matching checksum file. The new MSI passed version comparison against the project and app, upgrade metadata checks against 2.2.5, all 512 extracted file comparisons and isolated Overview startup. Tag-triggered draft creation needs a real version tag.

## 2.2.6 .NET 10 migration, December 4, 2026

* Visual Studio 2026 MSBuild built Debug and Release x64. Release `dotnet test tests/Overhead.Tests/Overhead.Tests.csproj -c Release --no-build --no-restore` passed 46/46. Go vet, ordinary and race tests passed across four packages. The rebuilt worker passed `python validation/process_smoke.py app/Overhead.Engine.exe`.
* `validation/windows-smoke.ps1` against Debug x64 passed isolated background launch, credential migration, tray close, single-instance activation, repeated navigation, pause/resume persistence, worker and frontend crash recovery, lost acknowledgment replay and native notification submission. This used synthetic data. Visible banner delivery and live monitoring were not checked.
* `Build-MSI.ps1 -PublishDirectory .build-tools\publish-2.2.6` bundled .NET 10.0.15. The unsigned MSI is 75,357,812 bytes, SHA-256 `6E36BC5838D931A2ED19E82F22EA1A315F2C6985DC1F2973C04F1A07C52FE554`. The 512 installed files total 230,722,464 bytes.
* `validation/validate-msi.ps1` with the 2.2.5 previous package passed upgrade metadata checks, administrative extraction, all 512 SHA-256 comparisons and isolated Release Overview startup. This local run did not install the MSI. See the later hosted lifecycle results above.

## 2.2.5 installed launch fix, December 3, 2026

* Windows recorded an installed 2.2.4 crash in Microsoft.UI.Xaml.dll (0xc000027b). The Start menu shortcut targeted the correct executable with no arguments. All 505 published payload files matched the installation. The Visual Studio Release directory also contained `App.xbf` and `Overhead.pri`. The earlier hash comparison missed their omission because both the reference publish folder and MSI lacked them.
* After verifying the Release EXE and DLL matched the installed binaries, we copied only the two missing resources to the installed folder. The actual Start menu shortcut opened a responsive 2.2.4 window and the installed worker started. This repair leaves Windows Installer tracking 2.2.4.
* The project adds both generated files to the SDK publish list. The first attempted MSBuild metadata mapping failed with NETSDK1152. Explicit relative paths resolved the collision. Both publish and MSI generation check for the resources. The strengthened extraction test rejected the original 2.2.4 package for missing App.xbf.
* The x64 Release solution built, xUnit passed 46/46, Go vet and all four race-tested packages passed, and the subprocess smoke passed. The 2.2.5 upgrade metadata check against 2.2.4 passed. All 507 extracted files matched the publish directory by SHA-256. The extracted Release app loaded Overview using an isolated startup check that bypasses tray activation, notification registration and live polling. MSI SHA-256 `49E3FA35ABEB9FF77BD379A80CFFCAEB696D1B9D211B897920A9A36296235130`.
* A complete 2.2.5 install, upgrade, sign-in and uninstall cycle remains unverified on a disposable profile.

## 2.2.4 interface candidate, December 3, 2026

* The Windows x64 Release solution and isolated Debug app built successfully. Release xUnit passed 46/46, including local date conversion, presentation of incomplete flights, provider limits and preservation of errors. Go vet, all four packages under the race detector and the worker process smoke passed.
* Visual checks used disposable Debug profiles and synthetic history. Checked light and dark themes, the dark title bar, a roughly 440-pixel-wide window, long labels, first-run location setup, Overview, the direct detection-area shortcut, expandable settings, history date groups and expanded flight details. Checked paused and resumed states in saved settings and saw the worker report its fixture cooldown. Initial testing exposed a timing issue with selection of the built-in Settings item. A fresh profile opened location setup after the fix.
* Settings controls live in `MainWindow.Settings.cs`. Each page render owns its controls. Shared card and secondary text styles use theme resources in `App.xaml`. History creates details on expansion and preserves expanded encounter IDs during refresh. Successful poll summaries use local time, with the original worker status available in a tooltip.
* The unsigned MSI passed upgrade metadata checks against 2.2.3. Administrative extraction matched all 505 files by SHA-256, including a separate worker comparison. MSI SHA-256 `8D1FBF136395937AAF2E4B8F76F356251A8DD5A8C2540DFCECC3E0C0266A998B`.
* Remaining checks include the full lifecycle smoke, actual install and upgrade, sign-in, live geocoding and monitoring, notification banners, screen-reader use, high contrast and multi-monitor DPI changes. The revised Census smoke fixture starts with the location editor expanded.

## 2.2.3 validation candidate, December 2, 2026

* Rebuilt the x64 worker from source. Go tests, vet and the Windows race suite passed across four packages. The real process smoke passed UTF-8 delivery, interrupted replay, durable ACK and corrupt-journal preservation. Local HTTP fixtures exercised aircraft/date requests, UTC rollover, ambiguous legs, credential separation, malformed tracks, cancellation, shared budgets and 429 recovery.
* Release x64 solution and isolated Debug app builds passed. The existing running Debug copy locked its output directory, so the smoke build used a separate output path. Release xUnit passed 40/40, including DPAPI key round trips, time-window checks, conflicting departures and delayed replies after history clearing.
* The disposable Windows smoke passed background launch, credential migration, worker and frontend crash recovery, lost-ACK replay, repeated page navigation, single-instance activation, close-to-tray, persisted pause/resume and native test notification submission. Visible banner display, actual sign-in and authenticated FlyItalyADSB responses remain unverified.
* Built the unsigned 2.2.3 MSI with a new publish directory. The upgrade metadata check against 2.2.2 passed. Administrative extraction matched all 505 payload files to the publish directory by SHA-256. The packaged worker matched the rebuilt binary. MSI SHA-256 `8BE0BC79E80E4A278CACC0FEEA1353945E5C1F43E566ECDDACB304FEC641F3F3`. Installed upgrade, uninstall and startup acceptance still require a disposable Windows user profile.

### Offline aircraft history replay

All four Python request-window tests passed. The cached 49 sightings yielded 43 earlier ground candidates and six cases without a surface fix. The 12 Go replay checks used regional observations as input and served the corresponding standard and high-resolution daily ADS-B Exchange traces from a loopback fixture. In each resolution the worker inferred Auburn, Skagit, Paine Field and Houston Bush. It withheld both Cessna 172 origins, including Hawthorne where the archived operations report has stronger evidence than the track alone. The two resolutions share a source. The selected cases informed the rules, so these results measure regression behavior. Live accuracy remains unknown.

With the regional cohorts prepared as described in [the flight data study](../FLIGHT-DATA.md), run from the repository root. Add `--download` to the Python command only to retrieve missing public sample tracks.

```powershell
python validation/history_lookback.py --departure-cases
$env:OVERHEAD_REPLAY_DIR = (Resolve-Path .build-tools).Path
go -C engine test -count=1 -run '^TestArchivedDepartures$' -v ./internal/core
```

## Earlier Windows handover

Validation ran on Windows x64, November 30â€“December 1, 2026, Pacific time. Candidate version **2.2.2**. Git preserves the supplied 2.2.0 baseline at `847da06` and the incoming partial UI safeguard at `b3242ad`. No complete 2.2.1 source revision was present. The worker built in the MSI publish matched the rebuilt local worker by SHA-256.

## Executed checks

| Check | Result |
| --- | --- |
| Incoming build | Go 1.23.12 built the worker. The baseline Windows Go race suite and 33 .NET tests passed. The x64 solution failed with CS1061 in two history-display calls to a missing method. Earlier build artifacts were insufficient to establish source buildability. |
| Repaired builds | Visual Studio MSBuild 18.12.3 built the x64 solution in Debug and Release. NuGet restore and self-contained WinUI publish succeeded. The app and tests target .NET 8. |
| Worker | `go vet ./...` and `go test -race -count=1 -cover ./...` passed on Windows. The suite exercised detector, worker, flight matching and replay. Three short Windows fuzz campaigns passed for identity, distance and crossing. Mock HTTP servers required loopback access. |
| Domain tests | 38 passed, 0 failed, 0 skipped in the Release xUnit run. Cases include the three incorrect route references, inferred-origin persistence, damaged credential preservation, geographic and altitude validation, legacy history, Unicode, deduplication and startup defaults. |
| Geocoding | The native Settings page sent Seattle City Hall’s public address to the U.S. Census Geocoder, displayed the match for review and persisted coordinates in the expected Seattle bounds after Apply. Monitoring was paused in the disposable profile. |
| Process IPC | The published worker passed all four offline subprocess checks. They exercised UTF-8 event text, abrupt termination before ACK, identical ID on restart, persisted ACK removal, suppressed replay and a damaged journal that remained untouched. |
| WinUI | An isolated Debug app started hidden, accepted foreground activation via a second process, and returned to the tray on close. A second background activation kept it hidden. It reopened in the original process. Five Overview/History/Settings cycles completed, including history rendering, with no visual-tree COM exception. |
| App-to-worker recovery | A synthetic legacy plaintext key migrated under current-user DPAPI. The worker decrypted the settings, replayed one encounter and received a durable ACK. The frontend replaced a forcibly terminated child. After an abrupt frontend termination the worker exited. The test restored the pre-ACK journal entry, relaunched the app and verified one history entry, one delivery ID and a persisted acknowledgment. Pause and resume both persisted. |
| Notification submission | WinUI's test button registered and submitted a labeled example through Windows App SDK. UI automation observed the success status. Banner visibility, screen-reader announcement and click-through from Notification Center remain manual checks. |
| Live telemetry | One anonymous poll at SEA returned three saved encounters with ADSB.lol. A separate adsb.fi run also saved three. The UI working set was approximately 140 MiB in each short run. Notifications were disabled in those test profiles. Airplanes.live denied access with HTTP 403 and the app persisted its cooldown. FlyItalyADSB required credentials and was tested with fixtures. |
| Packaging | Initial WiX linking exposed duplicate `ARPNOMODIFY` definitions in the application and WixUI_Minimal. With the duplicate removed, WiX built the per-user x64 MSI. Windows Installer administrative extraction succeeded. All 505 payload files matched the published SHA-256 hashes. The 2.2.0 and candidate databases had the same UpgradeCode, distinct ProductCodes, increasing versions and a major-upgrade detection row. |
| Historical detection | All 48 configurations ran over three six-hour regional cohorts, then reran with simulated outages. See the matrix and interpretation in [the historical report](REPLAY.md). |

**Package SHA-256** for this build is `84F01FC742F19970522796B177A8E9385894A0F113B79213F577DC16CFB7A70D`. It is unsigned. Administrative extraction verifies the cabinet and file manifest. Installation transactions, user sign-in and uninstallation have separate acceptance criteria.

## Architecture and findings

* **UI and activation.** WinUI owns the window, navigation, named per-session activation signals, tray icon, settings and notifications. Render creates fresh page controls. The exercised paths include synchronous re-render on toggles and asynchronous startup/history migration. A full MVVM conversion has little evidence of immediate benefit. Moving the large Settings page to conventional XAML with a page-scoped view model is reasonable when that page next changes materially. Device-location callbacks, rapid navigation during a geocode, multi-monitor DPI, high contrast and assistive technology deserve broader testing.
* **Process ownership.** The UI owns one worker, redirects UTF-8 output/error and uses generation checks to ignore retired workers. Closing stdin cancels monitoring. Unexpected exits use a bounded retry timer. Startup and orderly shutdown have useful process-level coverage. Synchronous shutdown waits on the dispatcher can still total about 1.3 seconds, and synchronous history serialization, flush and ACK writes also run there. A future asynchronous change should serialize stop/start and commit/ACK transitions with a single owner and test rapid toggles. Moving those calls independently to thread-pool tasks would risk overlapping workers or out-of-order acknowledgments.
* **Persistence.** The Go journal co-locates encounters, pending delivery and quota state. Both runtimes write a temporary file, flush and replace the target. The worker now rejects a top-level JSON null and propagates an unavailable profile directory. A successful history commit precedes the ACK and an optional notification. Queue replay protects recorded history, while a crash before posting the banner can suppress the physical notification. Failed writes, duplicate snapshots, clock rollback, stale positions and Retry-After have automated coverage. Forced power loss during a filesystem transaction, disk-full recovery under sustained load and physical sleep/wake remain unverified.
* **Duplicate policy.** Missing reports carry no evidence of departure. Two distinct fresh observations outside the radius or on the ground can rearm a tracked aircraft after the cooldown. Old journals containing absence-only exit flags need fresh evidence. A 24-hour blind expiry still bounds identity retention. Sparse observations can suppress legitimate re-entry, especially at the smallest radii. Protecting against long continuous-presence repeats takes priority.
* **Storage choices.** The local JSON model preserves compatibility and makes the existing acknowledgment protocol explicit. A SQLite transaction in one process cannot atomically post a Windows notification. A database becomes worth measuring if full-document rewrites produce significant UI delay, write volume or recovery failures. A .NET engine rewrite would require parity testing the Go scheduler, quota accounting and encounter journal across upgrades. The current worker passed process, race and real-telemetry checks.
* **Privacy and providers.** DPAPI uses Windows current-user protection with an atomic settings migration. A damaged or foreign-user key stops monitoring while preserving the file. Settings and history still expose location to processes with the same profile access. Keys stay on their selected provider requests and redirects are refused. The worker removes coordinate-bearing request URLs from transport errors. Local budgets cannot observe requests from other programs on the same IP/key, and do not enforce a shared byte quota. ADSBDB enrichment has a batch timeout and uses an in-memory reference cache. Live flight-instance matching and its retention requirements are covered in [the source evaluation](../FLIGHT-DATA.md).
* **Resource measurements.** An additional 60-second Debug run measured a hidden frontend and an acknowledged worker waiting in provider cooldown. The frontend used 0.08% of one core with a 138.4 MiB working set (15 fewer handles). The worker used 0.00% to two decimal places with an 8.3 MiB working set (one additional handle). Replay request counts concern telemetry polls. They exclude enrichment, bandwidth, UI display time and real HTTP latency. Long-running CPU, memory growth, disk-write frequency and network-byte consumption remain unmeasured.

## Reproducing Windows checks

1. Build x64 in Visual Studio. From the root, `Test.ps1 -Race` runs vet, Go tests and .NET tests; the Windows race detector needs CGO and a suitable C compiler. Run `python validation/process_smoke.py app/Overhead.Engine.exe` after building the worker.
2. Pass the full Debug executable path to `validation/windows-smoke.ps1 -Executable <exe>`. The script uses a unique temporary profile and isolated activation names. It posts one labeled test notification. Pass `-Live` for one anonymous SEA poll with notifications disabled. `-Provider adsb.fi` selects the other independently validated source. Pass `-Geocode` to exercise the public-address lookup separately or `-MeasureIdle` to measure a minute in cooldown.
3. Build with `Build-MSI.cmd`. `validation/validate-msi.ps1 -Package <msi> -Published <publish-dir> -PreviousPackage <old-msi>` checks database properties and compares every administratively extracted file.
4. Use `validation/msi-lifecycle.ps1 -Package <msi> -PreviousPackage <old-msi>` in a disposable Windows profile to exercise actual installation, preservation of a disabled Run entry during upgrade, uninstallation and retained data. The script refuses existing Overhead state. CI includes fresh installation and removal on its disposable runner.

## Open release acceptance

The host has existing Overhead user data, no Windows Sandbox executable and no installed Hyper-V host. The lifecycle preflight detected existing Overhead state and skipped installation. The fresh-install and removal CI step is configured but has not been executed on a hosted runner in this handover. A disposable Windows session is still needed for a complete original-MSI install â†’ upgrade â†’ uninstall run, a real sign-out/sign-in with startup enabled and disabled, physical sleep/resume and notification activation. Device location permission, keyboard/screen-reader usability, scaling across monitors and extended background use also remain open. No subscription, paid query, external publication or account registration was used.
