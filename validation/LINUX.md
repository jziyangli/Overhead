# Linux desktop validation — December 11, 2026

Base: freshly fetched `main` at `896357f`. Tested a native amd64 package built on Ubuntu 24.04 under WSL2. All aircraft data, keys and locations used for acceptance were synthetic.

| Check | Result |
| --- | --- |
| `python3 linux/build.py` | Built the `.deb` from source; `desktop-file-validate` accepted the launcher. A Windows checkout initially supplied CRLF for the desktop entry; the packager now normalizes its installed text files to LF, including the executable shebang. |
| `/usr/bin/python3 validation/test_linux.py` | Five offline tests passed: geographic boundaries and malformed Census matches; atomic history failure, reload and clear; leg/time evidence; notification expiry, bursts, lock and resume; failed key rotation. |
| `/usr/bin/python3 validation/linux_smoke.py .build-tools/linux/*.deb` | The packaged GTK application ran on a private X server and D-Bus. Verified first-run setup, invalid-coordinate rejection, settings save, history-before-ACK, one fresh notification and no stale banner, notification test, history search, close/reopen, secondary invocation with the same worker, tray registration and Settings action, and creating/removing the autostart entry. |
| Worker, credentials and recovery in that smoke | Saved a key in a disposable Secret Service keyring and unlocked it in the real worker. Reusing the reference for a different provider failed closed. Forced worker exit recovered without duplicate history. Forced history replacement failure withheld the ACK; after repair the queued flight was committed once. The existing worker-process smoke also passed UTF-8, lost-ACK replay, durable removal and damaged-journal preservation. |
| Direct data path | Switching to adsb.fi produced exactly one persisted request reservation and one HTTPS tunnel attempt to `opendata.adsb.fi:443`. A local proxy rejected it without forwarding. No backend request, real provider credentials or live provider quota were involved. |
| Installation boundary | `apt-get -s install` resolved the local package. Two `dpkg --root=… --unpack` operations and `--remove` in a temporary package root installed/replaced the payload, removed the launcher and left the synthetic profile untouched. This was not an upgrade from a previous public Linux release. |
| Shared and existing clients | `go vet ./...` and `go test -race -count=1 ./...` passed on Linux and Windows; all 70 Windows xUnit tests passed. Rebuilt the x64 solution and exercised the disposable Windows UI smoke (tray, navigation, pause/resume, test notification, worker/frontend crash recovery). Built the Windows worker from source, published WinUI and validated the MSI payload and extracted Overview launch. |
| Web | Rebuilt WASM/Pages and ran the existing Playwright assertions at 1280, 820, 390 and 320 px. Chrome was not installed on this host; the checks passed using installed Chromium-based Edge. |

The default Visual Studio Build Tools resolver did not find `Microsoft.NET.Sdk` on this host. Windows publish succeeded with Enterprise MSBuild 18, the installed .NET 10 SDK and an explicit `MSBuildSDKsPath` in a disposable source copy. No changes were made to the Windows installer workflow or a real user's installation.

**Not established by headless tests:** physical GeoClue location permission and accuracy, live Census/provider service availability, visual presentation of banners under Wayland/GNOME/KDE Do not disturb, and starting a real session after logout. Check these on the target desktop before publishing a Linux release. Only amd64 was exercised; no ARM package or hosted CI run is claimed.

## Linux installer workflow — December 11, 2026

`actionlint` 1.7.7 passed for [Build Linux installer](../.github/workflows/linux-desktop.yml). Executed its shell steps in a disposable checkout: project and matching-tag builds selected `1.0.1`; a mismatched tag and a release increment off `main` were rejected before packaging. The shared release helper selected `1.0.2` for a patch preview against `v1.0.1`. This did not change the repository version.

The worker vet/race checks, five adapter tests and packaged GTK/worker smoke passed for the preview. APT installed the candidate and dependencies in an isolated Ubuntu 24.04 filesystem; dpkg reported `installed 1.0.2-1 amd64`. The desktop entry and installed worker were usable, and purge removed the worker and launcher. The staged artifact contained exactly the `.deb` and its basename-relative `.sha256`; verification passed and rejected a deliberately changed package. GitHub-hosted dispatch, upload and download were not run locally.
