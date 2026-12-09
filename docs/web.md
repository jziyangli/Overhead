# Overhead on the web

[Open the site](https://jziyangli.github.io/Overhead/). The Windows app is the baseline: **Overview** shows monitoring status, detection area and the latest real encounter; **Flight history** groups real encounters by local date; **Settings** contains Detection, Notifications, General and About. On narrow screens use the navigation menu. The [Seattle demo](https://jziyangli.github.io/Overhead/#demo) is a separate, labeled walkthrough with its own filter settings. Simulated and imported flights never trigger notifications or appear as the latest live flight.

## Live alerts while the site is open

1. First launch opens **Settings → Detection → Monitoring location**. Choose **Get current location** or **Enter coordinates**, then **Apply location**. **Search by address** opens the official U.S. Census lookup in another tab; copy the latitude and longitude back. No permission prompt or provider request happens just by opening Settings.
2. In **Detection area**, set radius, altitude limits, altitude reference, site elevation and whether to include unknown altitude. In **Aircraft data**, enter the FlyItalyADSB key authorized for this deployment; set target interval, time away before another alert, adaptive polling and estimated crossings. Each section has its own **Apply** action. Applying an edit while monitoring restarts the detector with the committed values and retains request accounting.
3. Switch **Settings → General → Monitoring** on, or select **Resume monitoring** on **Overview**. The tab sends the fixed monitoring center and key directly to FlyItalyADSB; ADSBDB receives identifiers of encountered aircraft for best-effort reference information. No Overhead server, public proxy or sign-up is involved.
4. **Notifications → Flight notifications** controls real alerts independently of monitoring and history. **Allow browser notifications** requests OS banner permission; otherwise alerts are in-page. **Send test** sends a labeled example without recording a flight. A system alert opens **Flight history**. The browser and OS control presentation and suppression.
5. **Pause monitoring** leaves the applied location and key in memory for **Resume monitoring** in the same tab. Closing or reloading stops monitoring and discards both. The browser can suspend an open tab, especially during sleep or on mobile. Sign-in startup, Windows-only providers and on-demand historical departure lookups are not offered on the web.

**Flight history** shows the newest flight first, grouped by date. Expand an entry for its aircraft, identity, departure evidence and reference data, or choose **Copy details**. **Open Windows history file** views a local history-v3.json export in memory. This view is labeled and read-only; **Close file** returns to the browser’s saved flights. No history is uploaded or synced.

Only one live tab per origin can poll at a time. The web default is a 15-second adaptive target, subject to the Go request budget and provider cooldown. Attempts are reserved in browser storage **before** transmission. Account limits can also be consumed by other devices or apps. If access, network, storage or permission fails, check the status; lack of reports is not proof of empty airspace.

**Storage:** Coordinates and credentials are not saved in web storage. Detection preferences, theme and notification choice persist. The origin also stores a fingerprint of the last monitoring center to identify matching tracker state, request accounting, up to 200 visible encounters and 10,000 delivery IDs. This is local browser data, not an anonymous dataset. **Clear history** asks for confirmation (Cancel is the default); it does not clear duplicate protection or quota usage. Any record of an encounter is committed before enrichment; history and its delivery ledger are committed before asking the OS to show a banner. If the tab stops between that commit and display, history is retained but a banner can be missed.

**Provider access:** The keyless ADSB.lol and adsb.fi position endpoints did not grant browser reads from the Pages origin. FlyItalyADSB [documents browser access](https://flyitalyadsb.com/data/api/docs/quickstart/) and publishes [plan limits](https://flyitalyadsb.com/data/api/docs/limits-and-errors/) and [terms](https://flyitalyadsb.com/terms/). Do not embed a shared key, request individual visitor keys to divide one product's quota, or bypass browser restrictions. For a public service that works for visitors without entering an authorized key, use a separate operator-controlled backend with one product key. Flight data: [FlyItalyADSB](https://flyitalyadsb.com/), [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/).

## Shared code

Windows and the browser use the same Go Config, Tracker.Detect, crossing logic, duplicate suppression, event formatting and encounter identifiers in engine/internal/core. The live browser worker also uses the same snapshot validation, request budget, adaptive scheduler, retry logic and encounter lookups. The native adapter owns its disk journal and IPC acknowledgments; the browser adapter owns browser storage, user consent and notification delivery. Demo replay uses a separate worker and a fresh tracker per filter change. Nothing in the demo or file viewer can submit an alert.

Keep Windows controls native and use semantic HTML and Web Components on the web. Use Overview, Flight history and Settings across platforms. Keep distance in statute miles, altitude in feet and speed in knots. The shared app icon comes from the Windows project. Do not infer an itinerary from reference text. A future Android adapter can call the same Go core without adopting browser or WinUI dependencies.

## Local development

From the repository root, use Go 1.23 or later, Python 3 and Chrome.

```sh
python web/build.py
python -m http.server 8000 --bind 127.0.0.1 --directory .build-tools/pages
```

Open http://127.0.0.1:8000/Overhead/ and rebuild after changes. Run `go test ./...` from engine. Install Playwright in a test environment and run `python validation/web_smoke.py` from the root. The website workflow tests the built subpath on pull requests and deploys successful relevant main changes through GitHub Pages. Only public build assets belong in the output directory.

**Windows workflow parity, December 9, 2026:** Compared the web implementation with the WinUI navigation, first-launch setup, Overview actions, Settings sections, history details and clear confirmation. Built with `python web/build.py`; `OVERHEAD_BROWSER_CHANNEL=msedge` with `python validation/web_smoke.py` exercised the built site at 1280, 820, 390 and 320 px. Checked first-run Settings, keyboard focus after Change area, separate Apply actions, pause/resume and active reconfiguration, history grouping, Copy details, Escape/cancel, notification activation, read-only import, isolated demo and retained theme/filters. The real Go WebAssembly adapter used fixture observations; browser notification submission and clipboard writes were intercepted. All Go packages passed race tests and vet; the JS/Wasm bridge also passed vet. No real location, provider key, visible OS banner or native mobile device was used. This was a browser change, not a new Windows installer build.

**Validation, December 7, 2026:** Built the Pages bundle on Windows and ran the browser smoke in disposable Edge profiles (`OVERHEAD_BROWSER_CHANNEL=msedge`); widths 320, 390, 820 and 1280 passed. A loopback test served synthetic provider responses through the real Go WebAssembly adapter and checked the system notification payload without displaying an OS banner. It also checked history before enrichment, one active tab, restart quota protection and no raw coordinates/key in web storage. The full Go race suite, vet and rebuilt Windows worker process smoke passed. An opt-in CORS preflight allowed the Pages origin and `X-Api-Key`; a keyless GET was refused (HTTP 403). No entitled live response, local coverage, physical banner or iOS device was verified.

## Future shared observations

See the [proposed shared-key Azure backend and cache](azure-observation-cache.md) for the geographic reuse rule, API and database layout, freshness classes, provider budget and rollout gates. This is a proposal, not the current browser data path.

Keep shared observations separate from private histories. An opt-in service should ingest only licensed telemetry with observation time, ingestion time, source, attribution, identity and position quality. Validate and deduplicate reports, preserve source-specific expiration and deletion requirements, and distinguish historical queries from current coverage. Never treat a missing region as an empty sky. Clients can consume chronological snapshots and apply their own filters, encounter tracking and notification policy locally. Do not upload the user's monitoring center, provider credentials, alert ledger or private Windows history. Review provider redistribution rights, location privacy, authentication, abuse prevention and hosting costs before enabling any service.
