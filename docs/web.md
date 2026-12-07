# Overhead on the web

[Open the site](https://jziyangli.github.io/Overhead/). Overview replays a synthetic Seattle scenario; Settings reruns it against the original observations. Flight history can open a local Windows history-v3.json export in memory. Close file or reload to discard it. Imported and simulated flights never trigger notifications.

## Live alerts while the site is open

1. Select **Live alerts**. Use **Use my location** or enter coordinates, then choose your horizontal radius, altitude limits and whether to include estimated crossings.
2. Enter the FlyItalyADSB key authorized for this deployment and select **Start monitoring**. The tab sends the monitoring center and key directly to FlyItalyADSB. Only identifiers of encountered aircraft go to ADSBDB for best-effort reference information. There is no Overhead server or public proxy. The page never asks for your email or purchases a plan.
3. Optionally select **Enable system notifications** and grant the browser permission. Without it, live encounters still appear on the page and in **Live flight history**. The alert uses the Go flight title, evidence-backed departure if available, aircraft, registration, distance, altitude and speed. Your OS and browser decide how much fits and whether to show or silence a banner. Clicking a system alert opens the live view.
4. Leave the tab open. Stop, close, or reload it to end monitoring. Browsers can suspend tabs, especially on mobile or during sleep: there is no closed-tab monitoring or push service. To resume, enter the key and start again. On iOS system notification support depends on browser/installation mode; in-page alerts do not require notification permission.

Only one live tab per origin can poll at a time. A 15-second adaptive target is subject to the Go request budget and provider cooldown. Attempts are reserved in browser storage **before** transmission. Account limits can also be consumed by other devices or apps. If access, network, storage or permission fails, check the status; lack of reports is not proof of empty airspace.

**Storage:** Coordinates and credentials are not saved in web storage. The origin stores a fingerprint of the last monitoring center to identify matching tracker state, request accounting, up to 200 visible encounters and 10,000 delivery IDs. This is local browser data, not an anonymous dataset. **Clear visible flights** removes the displayed history, not duplicate protection or quota usage. Any record of an encounter is committed before enrichment; history and its delivery ledger are committed before asking the OS to show a banner. If the tab stops between that commit and display, history is retained but a banner can be missed.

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

**Validation, December 7, 2026:** Built the Pages bundle on Windows and ran the browser smoke in disposable Edge profiles (`OVERHEAD_BROWSER_CHANNEL=msedge`); widths 320, 390, 820 and 1280 passed. A loopback test served synthetic provider responses through the real Go WebAssembly adapter and checked the system notification payload without displaying an OS banner. It also checked history before enrichment, one active tab, restart quota protection and no raw coordinates/key in web storage. The full Go race suite, vet and rebuilt Windows worker process smoke passed. An opt-in CORS preflight allowed the Pages origin and `X-Api-Key`; a keyless GET was refused (HTTP 403). No entitled live response, local coverage, physical banner or iOS device was verified.

## Future shared observations

Keep shared observations separate from private histories. An opt-in service should ingest only licensed telemetry with observation time, ingestion time, source, attribution, identity and position quality. Validate and deduplicate reports, preserve source-specific expiration and deletion requirements, and distinguish historical queries from current coverage. Never treat a missing region as an empty sky. Clients can consume chronological snapshots and apply their own filters, encounter tracking and notification policy locally. Do not upload the user's monitoring center, provider credentials, alert ledger or private Windows history. Review provider redistribution rights, location privacy, authentication, abuse prevention and hosting costs before enabling any service.
