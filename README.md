# Overhead

[![Windows build](https://github.com/jziyangli/Overhead/actions/workflows/windows-build.yml/badge.svg?branch=main)](https://github.com/jziyangli/Overhead/actions/workflows/windows-build.yml?query=branch%3Amain)
[![Linux installer](https://github.com/jziyangli/Overhead/actions/workflows/linux-desktop.yml/badge.svg?branch=main)](https://github.com/jziyangli/Overhead/actions/workflows/linux-desktop.yml?query=branch%3Amain)

**Find out which aircraft just flew over you.** Overhead runs in the background on Windows 11 and Linux and sends a desktop notification when an aircraft passes within the distance and altitude range you choose.

[Releases](https://github.com/jziyangli/Overhead/releases) · [Getting started](#getting-started) · [Build from source](CONTRIBUTING.md#build-on-windows) · [Report a problem](https://github.com/jziyangli/Overhead/issues)

## Features

[Try the Seattle demo](https://jziyangli.github.io/Overhead/) or [learn how the web app works](docs/web.md). The demo runs the same detection engine on simulated observations and can open a desktop flight history file locally. Use Windows or [Overhead for Linux](docs/linux.md) for live alerts.

- **Choose your airspace.** Set a radius in miles and an altitude range in feet. Use device location, look up a U.S. address, or enter coordinates.
- **Identify a flight.** See the airline, callsign, aircraft model, registration, altitude, distance and speed when available.
- **Catch up later.** Browse the last 200 flights by date. Expand a flight to see more details and the evidence behind its route.
- **Run in the background.** Pause monitoring, start at sign-in and control notifications from Settings. Desktop notification preferences and Do not disturb still apply.

## Installation

**Linux:** [Download or build the native desktop installer](docs/linux.md#build-and-install) for Ubuntu 24.04 amd64. It uses GTK 4, your desktop keyring and the same local monitoring worker as Windows. No Overhead account or server is needed.

**Windows 11 x64:** The installer includes .NET and the Windows App SDK. Both desktop clients need an internet connection for live aircraft data.

1. Open [GitHub Releases](https://github.com/jziyangli/Overhead/releases) and expand **Assets** for the version you want.
2. Download the file ending in `-x64.msi` and its matching `.sha256` file. The installer is unsigned.
3. Verify the download, then run the MSI and open **Overhead** from the Start menu.

<details>
<summary>Verify the installer in PowerShell</summary>

Run this in the download folder with the filename for your version. Continue only if the result is `True`.

```powershell
$msi = 'Overhead-1.0.1-x64.msi'
$expected = ((Get-Content "$msi.sha256" -Raw) -split '\s+')[0]
(Get-FileHash $msi -Algorithm SHA256).Hash -eq $expected
```

The checksum helps detect a damaged download. It does not verify the publisher.

</details>

**Moving from a 2.x development build?** Quit Overhead from the tray, back up `%APPDATA%\Overhead` privately, then uninstall Overhead in **Settings → Apps → Installed apps** before installing a 1.x release. Windows treats the version reset as a downgrade. Keep your data folder and check **Start at sign-in** after reinstalling. Later 1.x updates install over the previous version.

## Getting started

1. Choose **Get current location**, **Find address**, or enter coordinates. Select **Apply location**.
2. Choose **Change area**, set the radius and altitude limits, then select **Apply detection area**.
3. In **Settings**, enable **Monitoring** and **Flight notifications**. Select **Send test** to check Windows notification delivery.

Close the window to keep monitoring in the tray. Open **Flight history** to see recent passes, including flights whose banners Windows suppressed.

## How accurate are alerts?

Overhead checks a wider area for approaching aircraft and adjusts when it asks for another position. Predictions alone never trigger alerts. An **estimated crossing** means two recent observations suggest the aircraft passed through your area between checks. You can turn estimates off.

Coverage gaps, turns and provider limits can cause late or missed alerts. A callsign may be reused across multiple flights, so a reference route alone cannot confirm the current flight's itinerary. Overhead labels inferred departures and leaves unsupported destinations unknown.

> [!IMPORTANT]
> Overhead is for personal use. Never rely on it for navigation or safety decisions.

## Data and privacy

Overhead supports ADSB.lol, adsb.fi, FlyItalyADSB and Airplanes.live. Access, coverage and usage limits vary. The selected provider receives your monitoring coordinates. Address searches go to the U.S. Census Bureau, and aircraft lookups send flight identifiers to ADSBDB. Optional FlyItalyADSB history lookups send an aircraft identifier and date.

Settings and flight history stay in your user profile as readable files. Windows uses current-user DPAPI; Linux stores keys in your desktop keyring. Remove coordinates, keys and personal details before sharing diagnostics.

[Provider settings and privacy](docs/monitoring.md) · [Flight data and attribution](FLIGHT-DATA.md) · [Historical detection tests](validation/REPLAY.md)

## Contributing

See the [contributor guide](CONTRIBUTING.md) for Visual Studio setup, tests and release instructions. The [Windows validation record](validation/WINDOWS.md) and [development history](docs/development-history.md) cover earlier builds and known limitations.
