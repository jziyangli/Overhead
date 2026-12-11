# Overhead for Linux

Overhead monitors a location in the background and notifies you when an aircraft passes through your area. It is a native GTK 4/libadwaita application, not the web demo in a desktop wrapper. It contacts the selected provider directly. No Overhead service or account is required.

## Build and install

Tested target: Ubuntu 24.04 amd64 with a graphical user session and D-Bus.

**Download from Actions:** Open [Build Linux installer](https://github.com/jziyangli/Overhead/actions/workflows/linux-desktop.yml), choose **Run workflow**, select your branch and leave the version at **project**. Download `Overhead-<version>-linux-amd64` from the successful run's summary or **Artifacts**. Extract it and run the two commands in the summary: verify the `.deb` with its matching SHA-256 file, then install it with `sudo apt install ./<filename>.deb`. The checksum detects corruption, not publisher identity.

**Build locally:** From the repository root on Linux, using Go 1.23+ and the distribution's Python:

```sh
sudo apt install python3 dpkg-dev desktop-file-utils golang-1.24-go
export PATH=/usr/lib/go-1.24/bin:$PATH  # omit if a suitable go is already on PATH
python3 linux/build.py
sudo apt install ./.build-tools/linux/overhead_*.deb
overhead
```

Install one package for the host architecture at a time. The local build writes to `.build-tools/linux` without root. Quit Overhead before upgrading; install the replacement package with `apt`. `sudo apt remove overhead` removes the application, not your personal profile or keyring.

## First use

1. Open **Overhead** from the applications menu. In **Settings**, enter coordinates, select **Get current location** (GeoClue), or explicitly send a U.S. address to Census and select a result. **Apply location** saves the coordinates and begins monitoring if enabled.
2. Set the radius in miles, altitude range in feet and optional site elevation under **Detection area**. Use **Apply detection area**. Choose a provider and apply any key, polling or departure-lookup changes under **Aircraft data**.
3. Use **Overview** to pause or resume. **Flight history** shows the last 200 encounters. Search by callsign, aircraft, registration or local ISO date, and expand a flight for evidence. Reference routes are not confirmed itineraries. Clear history keeps the duplicate-delivery ledger.
4. **Send test notification** checks desktop notification submission. The desktop controls banners, lock-screen visibility and Do not disturb. **Start at sign-in** is opt-in. Closing a configured window leaves the app running. Choose **Quit Overhead** to stop it.

On desktops with a StatusNotifier/AppIndicator host, the indicator offers Overview, history, settings, pause/resume and quit. On desktops without one, reopening the launcher activates the existing instance. Desktop actions and `overhead --history`, `--settings`, `--toggle` and `--quit` work without an indicator. `Alt+1/2/3` switches pages; `Ctrl+Q` quits. GTK handles keyboard focus, scaling and system appearance.

## Privacy and limitations

- The worker supports the same four providers, quotas, cooldowns, adaptive polling, estimated crossings and optional FlyItalyADSB lookups as Windows. See [monitoring and data](monitoring.md) and [flight data and attribution](../FLIGHT-DATA.md). This client does not upload history or share a quota with other installations.
- The private profile is `$XDG_CONFIG_HOME/Overhead` (normally `~/.config/Overhead`), the same directory the worker resolves. Settings, location, journal and history are readable by the Unix account, not encrypted. API key bytes go to Secret Service via stdin, never to the settings file or command line. Settings contain keyring references. Keyed providers need an unlocked Secret Service implementation, such as GNOME Keyring; anonymous use does not. Do not copy Windows DPAPI settings into this directory.
- GeoClue needs a working desktop location agent and consent. Manual coordinates do not need GeoClue. No address or device lookup happens on launch. Provider coverage, entitlement and rate limits still apply.
- History is committed before the worker is acknowledged. A crash between commit and notification can omit a banner without losing the flight or generating a second alert. Old replays are history-only. Notifications expire after a minute while the app runs; excess notifications request low priority. Lock/sleep suppression uses available screen-saver and logind signals. Actual delivery depends on the compositor and notification daemon.
- If saved data cannot be read, monitoring stops rather than replacing it. Quit, privately back up the profile, then restore or move aside the affected file before restarting. Losing the delivery ledger or worker journal can cause repeat alerts or discard pending encounters. Remove old Overhead entries from your keyring if you permanently delete the profile.

## Platform boundaries

| Responsibility | Source of truth |
| --- | --- |
| Detection, identity, flight evidence, units, quotas, polling and provider adapters | [Go core](../engine/internal/core/). Keep these free of UI and OS credential APIs. |
| Direct desktop monitoring and its durable journal | [One Go worker](../engine/cmd/worker/), built natively and shipped with each desktop app. On stdin: `Ack` and `Lookup`; on stdout: UTF-8 JSON lines of kind `status`, `fatal`, `event` or `departure`. `--defaults` and `--check-settings` let editors use the engine's settings rules without monitoring or accessing credentials. |
| Platform integration | [Linux](../linux/) owns GTK, notifications, keyring storage, location consent, autostart and per-user history; [Windows](../app/) keeps its WinUI equivalents. The package reuses the Windows icon and web hero artwork at build time. Do not fork either asset. |
| Browser and future mobile clients | The [web adapter](../engine/cmd/web/) already consumes the Go core as WASM; its current release is an offline demo. Reuse the core or its chronological observation boundary on mobile, but use native lifecycle, permissions, storage and delivery. Do not design around an always-running mobile subprocess. |

Keep the desktop worker and frontend from the same build. Change shared behavior in Go with an offline test; test each platform adapter against the contract it consumes. A future backend can supply licensed observations at the data-source boundary. It is not a dependency, fallback or feature flag in this port.

## Offline validation

```sh
sudo apt install python3-gi gir1.2-gtk-4.0 gir1.2-adw-1 gir1.2-geoclue-2.0 \
  gir1.2-ayatanaappindicator3-0.1 librsvg2-common libsecret-tools gnome-keyring dbus-x11 xvfb xauth
(cd engine && go vet ./... && go test -race ./...)
python3 linux/build.py
/usr/bin/python3 validation/test_linux.py
/usr/bin/python3 validation/linux_smoke.py .build-tools/linux/overhead_*.deb
```

The smoke test extracts the real package, uses disposable XDG paths, an isolated X server/session bus and synthetic history. A loopback proxy rejects the direct provider request. No real location, credentials, subscription or external aircraft API is needed. See the [dated validation record](../validation/LINUX.md).
