# Offline broker and new-client waiting room

This is a **loopback-only simulation**, not the live website backend. Two independent Go processes on the same host can share one disposable SQLite database. It holds API usage, synthetic provider reservations, scoped refresh leases, validated snapshots, active clients and FIFO tickets. No Azure resource, provider account, real coordinates, or API key is required. Every HTTP response is labeled `simulation: true`; neither production client consumes it.

## Run it

From the repository root, use Go 1.23+ and a native C compiler (on Windows, a compatible x64 MinGW compiler on `PATH`; for LLVM-MinGW set `CC=clang`). SQLite and S2 are dependencies of this separate Go module, not of the Windows worker or WebAssembly bundle. The initial Go dependency restore needs a module cache or network access; execution and tests do not.

```powershell
New-Item -ItemType Directory -Force .build-tools | Out-Null
Set-Location engine\labs\broker
$env:CGO_ENABLED = '1'
go mod download
$env:GOPROXY = 'off'
go test -race -count=1 -v ./...
go vet ./...
go run . -db ..\..\..\.build-tools\broker-demo.db -port 8185 -api-per-minute 1
```

In another PowerShell window:

```powershell
$url = 'http://127.0.0.1:8185/v1/observations'
$q = @{cellToken='54906c'; searchBandMi=16; purpose='monitor'}
$a = @{ 'X-Lab-Client'='fixture-a' }; $b = @{ 'X-Lab-Client'='fixture-b' }
Invoke-RestMethod $url -Method Post -Headers $a -ContentType application/json -Body ($q | ConvertTo-Json)
$queued = Invoke-RestMethod $url -Method Post -Headers $b -ContentType application/json -Body ($q | ConvertTo-Json) -ResponseHeadersVariable headers
$queued
$q.ticket = $queued.ticket
Start-Sleep -Seconds ([int]($headers['Retry-After'] | Select-Object -First 1))
Invoke-RestMethod $url -Method Post -Headers $b -ContentType application/json -Body ($q | ConvertTo-Json)
```

The low rate in the example deliberately queues B. Without that override, nearby B can immediately reuse A's fresh snapshot. To cancel **while still queued**, send `DELETE /v1/wait?ticket=<number>` with B's header. To use a second replica, run the same command with the **same database and limits** but a different port. Stop with Ctrl+C. A restart retains usage, cooldowns and unexpired tickets. Use a new disposable database if changing the policy. Don't use a shared network filesystem or place this database in a public static-site directory.

## Admission policy

| What is bounded | Lab default | When exhausted |
|---|---:|---|
| Admitted observation requests, including hits and in-flight joins | 120 per rolling minute overall; 8 per client | New client: `202 queued`, stable ticket, 1-based position, absolute expiry and `Retry-After` seconds. Active client: `429 api_limited`; no extra ticket. |
| Synthetic provider attempts, including failed attempts | 24 per rolling minute; 240,000 per UTC calendar month | A fresh cache hit uses no provider slot. For a cold miss, queue a new client if the wait fits the ticket lifetime; otherwise return `429`. Active clients receive `429 provider_limited`. A provider's own throttle persists across replicas/restarts. |
| FIFO waiting room | 128 clients; fixed two-minute ticket lifetime | At capacity return `429 queue_full`. One ticket per client, bound to its original cell, band and purpose. Polling does not renew or duplicate it. Cancellation releases the place. An expired, cancelled or mismatched ticket returns `410`, not another client's data. |
| Hard ingress guard | Four times the API limits, global and per client | Validly identified requests, **including queue retries and cancellations**, pass this guard first. At this ceiling return `429 ingress_limited` without allocating more queue or cache work. |

An active client is one admitted within the last two minutes. During contention, existing clients can continue using spare capacity, but cannot take the last minute's available API permit (or last upstream permit on a miss) ahead of the waiting room. New arrivals cannot jump the line. The head client **retries** to claim its turn; no long-held HTTP socket, background polling or automatic notification. An absent head can delay others until it cancels or expires. `Retry-After` is a hint, not a reservation or latency guarantee. A queued response never contains observations. On admission, read or fetch **current** evidence, not the snapshot at enqueue time.

A `202 refreshing` is different: another replica already owns the same region's refresh. Retry rather than buying another upstream call. `200 live` has a `snapshot`; `200 advisory` has only an `advisory` field (never feed it to detection). Send `lastVersion` to receive `200 unchanged` for the same result. Preserve the source snapshot time and original fix ages. Clear interpolation history on failed polls, changed `stream` or skipped `sequence`; do not clear the encounter ledger.

The broker accepts canonical S2 level-9 tokens and search bands of 16, 32, 64, 128 or 200 statute miles. It checks full spherical containment, including candidate neighbors. A parent cell's cap does not always contain every **child bounding cap**. Its fetch radius therefore covers the most distant child cap plus the band, rounded out to whole nautical miles. Live source reuse is at most 10 seconds; fix age over 30 seconds is excluded at serving. Advisory reuse is at most 90 seconds. SQLite serializes only short rate/lease/publication transactions; no transaction spans provider I/O. Spent attempts are not refunded on ambiguous failure. Generations fence delayed writers. A clock rollback or database error fails closed.

## Measured on Windows, December 9, 2026

**Concurrency:** 100 simultaneous cold clients, two loopback HTTP servers with independent SQLite connections, one shared region: **1 upstream call**, 99 `refreshing` responses, then the same source version for all clients. A separate executable smoke check used two OS processes, stopped both, reopened the database, verified the original ticket/expiry, and cancelled it; the upstream count remained one.

**Detection:** two nearby simulated clients, four seconds apart, different altitude filters, fixed 15-second polling. Seven straight synthetic trajectories were scored against every one-second fix over 225 seconds, using the production Go tracker. There were 11 qualifying client/aircraft passes; six entered the inner quarter of the two-mile radius. Latency is measured at receipt from the first qualifying reference fix. Direct and shared runs have the same maximum available upstream rate (8/min); actual spend differs.

| Path | All hits | Inner hits | Misses | Unmatched / duplicates | All p50 / p95 | Inner p50 / p95 | Provider calls |
|---|---:|---:|---:|---:|---:|---:|---:|
| Direct polling | 9/11 | 6/6 | 2 | 0 / 0 | 4 / 13 s | 4 / 13 s | 31 |
| Shared cache | 8/11 | 6/6 | 3 | 0 / 0 | 6 / 17 s | 6 / 17 s | 16 |
| Shared, initially queued | 10/11 | 6/6 | 1 | 0 / 0 | 5 / 20 s | 11 / 20 s | 14 |

In the queued run, prior demand had consumed eight API permits 40 seconds before the study; the clients waited 20 and 16 seconds. Prior load is excluded from the reported provider-call counts. The extra hits after waiting are a **sampling-phase effect**, not a benefit of queuing. Uncontended sharing nearly halved provider calls but lost one pass outside the inner quarter. This small, deterministic sample is not a real-world recall or throughput estimate. Full-resolution historical cohorts were not present in the checkout and were not downloaded for the offline run.

Tests also cover a full queue, ticket ownership and expiry, cross-replica rate enforcement, monthly rollover, cooldown after a superseded fetch, stale positions, advisory/live separation, overlapping but insufficient circles, polar/antimeridian bounds, and a database failure before transmission.

**Not production:** `X-Lab-Client` is a synthetic identity, not authentication. SQLite on one host is not Azure Table Storage or distributed load testing. The lab persists synthetic payloads and opportunistically clears old ones; do not use it to store private or licensed telemetry. Aircraft-day trace caching, pacing the monthly allowance, authentication, browser waiting-room UX, Azure storage transactions and evaluation on [historical observations](../../../validation/REPLAY.md) remain follow-up work. See the [Azure design](../../../docs/azure-observation-cache.md).
