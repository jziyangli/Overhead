# Overhead 2.2.0 — Smart detection

This document records the original design and synthetic experiment. The [Seattle historical replay](validation/REPLAY.md) evaluates the production logic on three real observation cohorts. The [Windows handover](validation/WINDOWS.md) records subsequent changes to duplicate suppression, credential storage and release validation.

## Design

The Go worker remains the sole owner of detection, request budgeting and the encounter journal. WinUI exposes native controls for the provider, polling target, adaptive polling and estimated crossings. No new runtime dependencies, cloud relay, streaming protocol or background process was added. Existing acknowledgments, native notifications, history and installer structure remain intact.

- Monitoring radius automatically expands beyond the alert radius based on the planned polling window, a 650 kt design speed, and 30 seconds of position-age allowance. Padding is limited to 150 statute miles. Only the configured alert radius qualifies an observed detection.
- Adaptive polling uses the latest valid position, track and speed to prioritize a check near estimated closest approach. Quiet periods allow a check up to twice the target interval (maximum 600 seconds). Already-observed aircraft do not trigger needless high-frequency checks. Predictions never produce future alerts.
- A three-token persisted request budget refills at one token per effective target interval. All attempts are reserved and persisted before HTTP transmission. Fixed mode enforces target spacing; adaptive mode can briefly check as often as every 10 seconds if credits exist. A hard provider quota also applies. API failures are counted and server retry deadlines survive provider switching and restart. The budget controls this installation only.
- Retrospective inference is deliberately conservative: two consecutive valid observations outside the alert radius; actual position timestamps 5–180 seconds apart; both position ages <=15 seconds; consistent track (within 10 degrees of the segment), plausible speed and altitude, and closest approach inside the radius by a margin. No inference across a failed request or app restart. Ground, missing speed/track, unknown altitude, mixed altitude bases, stale data and near-tangent tracks are rejected. An estimated event enters the same persisted encounter and deduplication pipeline as an observed event. The title starts with `Estimated ·` and the position explicitly states estimated closest approach. Time is detection/lookup time, not a verified crossing timestamp.
- A direct observation takes precedence. Duplicate records use the freshest valid observation. Encounter state is saved before status/event emission, even if the UI pipe closes. The same aircraft cannot generate two alerts merely because an estimate and a later direct observation refer to one encounter.

## Providers and limits

| Provider | Endpoint | Local quota policy |
|---|---|---|
| ADSB.lol | https://api.adsb.lol/v2/point/{lat}/{lon}/{nm} | 500/day anonymous; 1000/day ordinary key; 7200/day confirmed feeder key. Target floors 180/90/15 s. UTC daily reset. |
| ADSB.fi | https://opendata.adsb.fi/api/v3/lat/{lat}/lon/{lon}/dist/{nm} | Personal non-commercial use only; published 1 request/s; app minimum 10 s. Attribution link in Settings. No published daily cap in cited docs. |
| FlyItalyADSB | https://api.flyitalyadsb.com/api/aircraft/v2/point/{lat}/{lon}/{nm} | Key required. Conservative free plan caps: 30/min, 300000/month; app min 10 s, UTC month budget. |
| Airplanes.live | https://api.airplanes.live/v2/point/{lat}/{lon}/{nm} | Existing option retained. Verify account access and allowed quota separately; no assumed daily quota. App min 10 s. |

Sources: https://www.adsb.lol/docs/open-data/api ; https://github.com/adsbfi/opendata ; https://flyitalyadsb.com/data/api/docs/adsbx-v2/ ; https://flyitalyadsb.com/data/api/docs/limits-and-errors/ ; https://airplanes.live/api-docs/ . API keys are not forwarded on redirects or transferred to a different provider when selected in the UI. Existing plaintext local credential storage remains a known limitation. The app cannot observe shared IP/key usage from other apps, provider byte caps or provider-side restrictions beyond HTTP responses.

## Actual validation

122 passing Go test entries (including parent tests and subtests), race detector, go vet. Core statement coverage 89.9%; worker coverage 69.0%. Crossing fuzz test: 71,825 inputs in the recorded final run. Four Linux executable process smoke checks passed. Windows x64 worker cross-compiled. Logs are in `validation/`. The updated .NET tests are included, but neither the .NET test suite nor WinUI compilation/runtime nor MSI generation was executed here. Run the solution and tests on Windows. No live API/Seattle-area benchmark was performed; provider endpoint tests use mocked HTTP.

### Idealized deterministic replay

24 hours, 240 synthetic straight constant-speed aircraft paths including 153 true crossings, 2-mile radius, 180-second nominal polling rate. Exact positions, no network delay or dropouts. All three variants use the same budget implementation.

| Method | Requests | Direct | Estimated | Total of 153 | False positives |
|---|---:|---:|---:|---:|---:|
| Fixed polling | 480 | 21 | 0 | 21 | 0 |
| Fixed + interpolation | 480 | 21 | 118 | 139 | 0 |
| Adaptive + interpolation | 401 | 144 | 8 | 152 | 0 |

This is a regression scenario, not a real-world capture-rate estimate. Actual turns, altitude changes, stale reports, missed positions, inconsistent provider coverage and dense traffic can reduce recall or produce incorrect inferred crossings. No guarantee of detecting every aircraft. Disable estimated crossings for observed-only alerts. Real data is needed to choose a default provider and calibrate thresholds.

## Windows acceptance checks

1. Open Overhead.sln, rebuild x64, run Test Explorer, then F5. Verify default settings migration and native controls in light/dark modes.
2. Select ADSB.fi, verify attribution link, set target to 15 s and save. Verify provider status and actual aircraft alerts; verify radius/altitude are not changed by expanded query. Switch to FlyItaly without a key; verify validation, then enter your key. Switching providers must not carry the other provider's credential.
3. Disable adaptive polling and estimates separately; ensure observed-only notifications when estimates are off. Check native toast title, UTF-8, history and duplicate suppression. Restart and inspect budget persistence.
4. Disconnect network, reconnect, pause/resume and sleep/wake. Confirm no duplicate alerts or unexpected startup windows. Build MSI using Build-MSI.cmd; verify upgrade and uninstall on Windows.

No callback implementation was added: currently documented free providers expose request/response endpoints, not a free all-aircraft event stream suitable for this app. Adding a cloud callback relay, paid streaming or receiver hardware would increase complexity without being necessary to test this approach.
