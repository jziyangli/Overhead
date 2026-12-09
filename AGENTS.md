# Overhead development requirements

Overhead is a personal Windows 11 tray application for timely aircraft notifications. Prioritize accuracy, reliability, notification timeliness, simplicity, then resource efficiency.

## User experience

* Use the Windows app as the baseline for other platforms: preserve the Overview, Flight history and Settings workflows, labels, units and evidence distinctions. Explain unavoidable differences at the relevant control. Keep demonstrations separate from monitoring.

* Maintain a single instance, sign-in startup, tray controls, native notifications, and accessible Overview, Settings and Flight History pages. Respect Do not disturb, notification preferences, theme, accent, text scale, DPI and keyboard navigation. Prefer WinUI native controls and Microsoft Windows application guidance.
* Support on-demand Windows location services, explicit U.S. Census address lookup and manual coordinates. Preserve horizontal radius, altitude filters, location, provider, startup choice and history across upgrades.
* Report airline, flight number, callsign, origin, destination, model, manufacturer, registration, altitude, distance and ground speed to the extent supported by evidence. Identify unavailable fields and distinguish observed crossings, estimates, provider-reported itinerary and reference information. Future positions alone must never trigger an alert. Heading alone cannot establish a destination.

## Engine and privacy

* Preserve all four configured telemetry providers, persistent quota reservations, adaptive polling, independent search and alert radii, closest approach and conservative interpolation. Enrich on encounters. Bind flight metadata to an individual leg with time and identity evidence. Expire it on landing, diversion, contradiction or staleness. Treat provider limits, terms, attribution and retention as design constraints.
* Prioritize detecting flights that pass closest to directly overhead when request limits force a trade-off. Edge grazes have lower priority. Measure recall and latency by closest observed horizontal distance, including the inner quarter of the configured radius, alongside total recall, false positives, duplicates and request cost. Keep the same evidence requirements for all alerts.
* Persist encounter identity and pending delivery before emitting events. Persist history and its duplicate ledger before acknowledgment. Protect against retries, crashes, outages, sleep, clock changes and storage failures. Explain failures and preserve recoverable data. Use UTF-8 throughout IPC and persistence.
* Protect credentials and locations in storage, diagnostics, URLs and test artifacts. Prefer free services with demonstrated coverage. Obtain approval before incurring charges or buying subscriptions.
* For backend or database changes, follow the [broker engineering gates](CONTRIBUTING.md#backend-and-database-changes): prove bounded work, quota correctness, upgrade compatibility and performance with repeatable evidence. Offline results do not establish Azure capacity.

## Development and release

* Use `main` for routine development. Keep `codex/init-overhead` as the .NET 8 baseline. Verify the Windows installer workflow after pushing to `main`.
* Follow CONTRIBUTING.md. Fetch before starting and before pushing. Preserve other contributors' work and never force-push shared history. Use scoped Conventional Commit titles for new Codex commits. Accept clear plain-language titles from contributors.
* When asked to prepare a release, review all authors' commits, merged PRs and net changes through the candidate SHA since the highest published stable version. Check for intervening changes before tagging. Recommend a version from actual impact, update the project version and release notes, and verify the main build. Release preparation and public release publication require separate user instructions.
* Maintain the Visual Studio x64 solution, C#/.NET WinUI frontend, Go worker and WiX MSI workflow while they meet product needs. Evaluate architectural changes against demonstrated failures or maintenance costs. Prefer small tested changes and native facilities.
* Read source, tests, build scripts and existing local changes before editing. Preserve incoming work in Git. Commit meaningful tested milestones. Keep README, build instructions, architecture, limitations, release notes and dated validation evidence current.
* Add deterministic behavioral tests for meaningful changes. Cover malformed/stale/contradictory inputs, identity and geographic boundaries, concurrency, persistence, migration, cancellation, process lifecycle and failure recovery. Keep live provider checks opt-in and outside ordinary test runs.
* Use chronological historical observations to compare scheduling and detection. Keep full-resolution observations for scoring. Report false positives, misses, duplicates, latency and request cost with sample limitations.
* Rebuild the worker from source on Windows, run Go tests, race tests and vet, rebuild the solution, run xUnit, exercise launch, monitoring, notifications, tray, sign-in and settings, and build and validate the MSI. Use disposable profiles for installation and upgrade exercises. Protect existing user data. Record commands, failures and acceptance checks actually performed.
