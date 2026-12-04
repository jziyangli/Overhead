# Overhead for Windows 11

Overhead runs in the system tray and sends native Windows notifications for aircraft within a configurable horizontal radius and altitude range. The x64 solution contains a C#/.NET 10 WinUI 3 frontend and a Go worker. The current unsigned Windows validation candidate is **2.2.6**.

## Install and develop

1. Back up `%APPDATA%\Overhead` and fully quit Overhead from its tray menu before upgrading. The folder can contain location, flight history and credentials from earlier versions.
2. The Windows build produces `msi\Overhead-2.2.6-x64.msi`. The per-user installer targets `%LOCALAPPDATA%\Programs\Overhead`, creates a Start menu shortcut and enables sign-in startup on a fresh install. Review the recorded upgrade acceptance status before using a production profile.
3. For development, install Visual Studio 2026 (18.0 or later) with MSBuild, WinUI and .NET desktop development, a Windows SDK, a .NET SDK capable of targeting .NET 10, and Go 1.23 or later. Restore the NuGet dependencies. WiX 5.0.2 and its matching UI extension are restored by the MSI script. Python 3 runs the worker smoke and historical data importer. Windows Go race tests need a compatible 64-bit C compiler on PATH.
4. Open `Overhead.sln`, select Debug/x64 and start Overhead. Test Explorer runs the xUnit tests. Settings supports Windows device location, U.S. Census address search and manual coordinates. Sign-in controls are enabled for installed copies. Closing the main window keeps a configured app monitoring in the tray.
5. After modifying Go source, run the worker build below before F5. The release packaging script rebuilds the worker from source automatically.

```powershell
Set-Location engine
go vet ./...
go test -race -count=1 -cover ./...
go build -trimpath -ldflags '-s -w' -o ../app/Overhead.Engine.exe ./cmd/worker
Set-Location ..
python validation/process_smoke.py app/Overhead.Engine.exe
dotnet test tests/Overhead.Tests/Overhead.Tests.csproj -c Release
.\Build-MSI.cmd
.\validation\validate-msi.ps1 -Package msi\Overhead-2.2.6-x64.msi -Published dist
```

For a clean custom publish destination, pass a new directory to `Build-MSI.ps1 -PublishDirectory`. Keep the engine and frontend from the same build. The candidate was built with the local Go 1.23.12 compiler, Visual Studio 18 MSBuild, SDK 11.0.100 targeting .NET 10, Windows App SDK 1.8.260921001 and WiX 5.0.2.

## Monitoring and data

* ADSB.lol, adsb.fi, FlyItalyADSB and Airplanes.live have selectable telemetry adapters. Coverage and entitlement vary. Anonymous ADSB.lol has a 180-second minimum long-run interval. The app reserves attempts before transmission and persists quotas and server cooldowns. Personal-use adsb.fi also worked during Windows verification. Airplanes.live requested project access. FlyItalyADSB requires a key.
* Adaptive polling uses a wider search area to time a later request. At request intervals of 180 seconds or more it checks sooner for closing aircraft that could turn into the inner quarter of the radius. A direct observation or a labeled crossing between fresh observations can generate an alert. Both adaptive polling and estimated crossings can be disabled. [Near-overhead replay results](validation/NEAR-OVERHEAD.md)
* History retains 200 visible flights and up to 10,000 delivery IDs. The worker saves presence and unacknowledged events in `presence-v1.json`. The frontend saves `history-v3.json` before acknowledging. Clearing visible history retains the duplicate ledger. Legacy history import and damaged-file handling are covered in the validation notes.
* Recovery favors preserving history. A crash after the history commit and before Windows accepts a toast can omit a banner. Do not disturb and per-app preferences can suppress banners. Old replays enter history without a fresh banner.
* Windows current-user DPAPI protects saved provider credentials. A valid legacy plaintext key migrates on load. A backup from before migration can still contain the old plaintext. Encrypted keys are tied to the Windows user context. Location and history remain local profile data in readable JSON. Coordinates go to the selected telemetry provider, an explicit address lookup goes to Census, and encounter enrichment sends flight identifiers to ADSBDB.
* A callsign reference route is labeled in expanded history. Local runway evidence can identify an inferred departure at eight supported airports. Unknown origins are omitted from notifications. A destination remains unavailable without leg-specific evidence.

## Optional departure history

Without an account, Overhead evaluates runway and climb evidence from the live observations it already receives. To look farther back, open **Settings → Aircraft data**, select **Look up departures with FlyItalyADSB**, enter a free FlyItalyADSB key and choose **Apply data settings**. Selecting FlyItalyADSB for live positions reuses that key. Otherwise use the separate history key. Windows protects both keys with current-user DPAPI.

This experimental option sends the aircraft hex and UTC date when a new direct detection lacks a departure. The worker discards the returned track after processing. For a previous UTC day within seven days, expand an eligible flight in Flight history and choose **Check departure with FlyItalyADSB** while monitoring. A matching overnight record updates that encounter without another notification. [Evidence rules, attribution and limitations](FLIGHT-DATA.md)

## Versioned Windows builds

[Contributor and release guidelines](CONTRIBUTING.md) cover manual commits, pull requests, version selection and release approval.

Use `main` for everyday development. Push tested changes to `origin/main` and check [Build Windows MSI](https://github.com/jziyangli/Overhead/actions/workflows/windows-build.yml?query=branch%3Amain) for the installer.

Change `<Version>` in `app/Overhead.csproj` once per version. Use an increasing three-part number such as `2.2.7`. The app, installer and filenames use that value. Rebuild the app before packaging.

On branches containing this workflow, each push runs **Build Windows MSI**. Download the versioned artifact from the successful Actions run for the unsigned x64 MSI and its SHA-256 file. The workflow checks the extracted application and tests installation and removal on a disposable Windows runner.

For a release candidate, push a matching tag on the tested commit, for example `git tag v2.2.7` followed by `git push origin v2.2.7`. A mismatched tag fails the build. A successful version tag stages the installer and checksum in a draft GitHub Release. Review the remaining Windows acceptance checks before publishing. Branch pushes never create a release.

## Release notes and validation

2.2.6 moves the app and tests to .NET 10. The x64 installer still bundles .NET and the Windows App SDK. No separate runtime installation is required. Settings and history formats are unchanged.

2.2.5 fixes a startup crash in the 2.2.4 installer. Publish now includes the compiled application XAML and resource index. Installer validation checks for both files independently and launches the extracted Release app with `--verify-startup` to load Overview in isolation. Use the corrected installer for new installations and upgrades.

2.2.4 simplifies Overview, groups Flight history by local date and opens location setup on first launch. Select **Change area** to edit the radius and altitude range. Expand **Aircraft data** for providers, polling and departure lookups. Use each section’s Apply button to save edits. Monitoring, notifications, startup and theme changes take effect immediately.

2.2.3 adds targeted departure checks, distinguishes inferred and provider-reported departures, and omits unsupported origins from alerts. Live keyed responses and geographic coverage await validation.

The 2.2.2 candidate repairs the broken history view, distinguishes reference metadata and inferred departures, requires positive departure evidence for re-entry, protects credentials and fixes MSI linking. The historical replay and flight-instance evaluator run offline. The Windows validation record includes the outstanding release checks.

* [Windows build, architecture audit and acceptance results](validation/WINDOWS.md)
* [Historical replay, methods and measured trade-offs](validation/REPLAY.md)
* [Duplicate suppression and close-pass trade-offs at Cerritos and Klahanie](validation/encounter-study/README.md)
* [Flight data research and matching policy](FLIGHT-DATA.md)
* [Permanent development requirements](AGENTS.md)
* [Earlier architecture audit](AUDIT.md) and [original smart-detection design and synthetic replay](SMART-DETECTION.md)
