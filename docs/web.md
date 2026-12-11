# Overhead on the web

[Open the site](https://jziyangli.github.io/Overhead/). Overview replays a synthetic Seattle scenario. Settings reruns detection against the original observations. Flight history also reads a local Windows or Linux history-v3.json export in memory. Close file or reload to discard it. Only theme and demo filters persist in browser storage. There is no live browser polling, shared data upload or background notification service.

## Shared code

Windows, [Linux](linux.md) and the browser use the same Go Config, Tracker.Detect, crossing logic, duplicate suppression, event formatting and encounter identifiers in engine/internal/core. Change these there and test the adapters. Both live desktops use the same native worker for polling and durable ACKs, with OS-specific credential access. The browser sends ordered core.Snapshot values to a Web Worker running engine/cmd/web compiled to WebAssembly. It uses a fresh tracker per filter change. Playback reveals the resulting timeline at an accelerated pace. The fixture contains no real observations. Never submit simulated encounters as live data.

Keep Windows controls native and use semantic HTML and Web Components on the web. Use Overview, Flight history and Settings across platforms. Keep distance in statute miles, altitude in feet and speed in knots. The shared app icon comes from the Windows project. Do not infer an itinerary from reference text. A future Android adapter can call the same Go core without adopting browser or WinUI dependencies.

## Local development

From the repository root, use Go 1.23 or later, Python 3 and Chrome.

```sh
python web/build.py
python -m http.server 8000 --bind 127.0.0.1 --directory .build-tools/pages
```

Open http://127.0.0.1:8000/Overhead/ and rebuild after changes. Run `go test ./...` from engine. Install Playwright in a test environment and run `python validation/web_smoke.py` from the root. The website workflow tests the built subpath on pull requests and deploys successful relevant main changes through GitHub Pages. Only public build assets belong in the output directory.

## Future shared observations

Keep shared observations separate from private histories. An opt-in service should ingest only licensed telemetry with observation time, ingestion time, source, attribution, identity and position quality. Validate and deduplicate reports, preserve source-specific expiration and deletion requirements, and distinguish historical queries from current coverage. Never treat a missing region as an empty sky. Clients can consume chronological snapshots and apply their own filters, encounter tracking and notification policy locally. Do not upload the user's monitoring center, provider credentials, alert ledger or private Windows history. Review provider redistribution rights, location privacy, authentication, abuse prevention and hosting costs before enabling any service.
