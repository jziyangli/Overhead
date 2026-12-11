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
| Concurrent HTTP work | 64 handlers per replica, before database admission | `503 replica_busy`, `Retry-After: 1`; no ticket, database traffic or quota charge. This protects the process when the database or provider is slow. It does not replace the durable, shared FIFO queue. |

An active client is one admitted within the last two minutes. The waiting room has separate FIFO lanes for API admission and upstream refresh capacity, sharing one size cap. Tickets retain their identity and expiry even if they move between lanes. Fresh cache hits and in-flight joins can pass the upstream lane when API capacity is available. Existing clients cannot take the last API or upstream permit ahead of the corresponding waiting lane. The head client **retries** to claim its turn; an absent head can delay others in its lane until it cancels or expires. `Retry-After` is a hint, not a reservation or latency guarantee. On admission, return current evidence, not the snapshot at enqueue time.

**Scheduling and freshness are separate.** A rolling share of the provider budget sets a minimum interval of `max(15 s, 60 s × active refresh keys / provider attempts per minute)`, rounded up to milliseconds. The 16 mi search band can stretch quiet checks to 30 seconds using the shared Go approach scheduler on a coarse envelope; predictions only affect timing. Demand is bounded to 128 region/band keys; a key normally lapses after its expected refresh window plus 45 seconds. The due time, quota reserve and fetch lease are committed before polling and survive restart. There is no background polling: an active request must arrive to refresh.

**Protect the last upstream permit.** When the rolling window denies a due request from an already admitted client, the corresponding region can hold a short-lived claim on the last available permit. The oldest eligible claim wins; spare permits, cache hits, and in-flight joins are unaffected. A client already in the upstream admission queue retains priority over these claims. The claim expires eight seconds after the indicated retry time and does not renew before expiry. The broker reads at most its 128 bounded demand rows and checks the claim in the same transaction that reserves the permit. This prevents a faster retry from taking the last permit without indefinitely blocking another region when the first client goes away. It is not strict fairness or monthly spend pacing.

- `202 poll_scheduled`: no eligible fresh snapshot and the key is not due, or the last provider permit is held briefly for another region. Retry after the indicated time. No observations, ticket, or provider charge.
- `202 refreshing`: another replica owns the fetch or a newer version replaced the selected payload. Retry without marking a new observation.
- `200 live` carries `snapshot`; `200 advisory` carries only `advisory` and cannot spend provider quota on a miss. Send `lastVersion` to receive `200 unchanged` for the same result. These states include schema version, stream, sequence, and the next-poll hint. Preserve source observation timestamps; on failed polls, stream changes or skipped sequences, break interpolation without clearing the encounter ledger.

The client contract is independent of the upstream transport. The injected poller returns a complete timestamped footprint; the fenced publisher validates and persists it separately from request admission and delivery. A future push adapter must own its stream, normalize distinct position updates without treating deltas as whole snapshots, and start a new continuity epoch on reconnect or source change. It must not mint provider reservations or send alerts directly. No streaming endpoint is enabled.

The broker accepts canonical S2 level-9 tokens and search bands of 16, 32, 64, 128 or 200 statute miles. It checks full spherical containment, including candidate neighbors. A parent cell's cap does not always contain every **child bounding cap**. Its fetch radius therefore covers the most distant child cap plus the band, rounded out to whole nautical miles. Live source reuse is at most 10 seconds; fix age over 30 seconds is excluded at serving. Advisory reuse is at most 90 seconds. SQLite serializes only short rate/lease/publication transactions; no transaction spans provider I/O. Spent attempts are not refunded on ambiguous failure. Generations fence delayed writers. A clock rollback or database error fails closed.

## Measured on Windows, December 9, 2026

**Concurrency:** 100 simultaneous cold clients, two loopback HTTP servers with independent SQLite connections, one shared region: **1 upstream call**, 99 `refreshing` responses, then the same source version for all clients. A separate executable smoke check used two OS processes, stopped both, reopened the database, verified the original ticket/expiry, and cancelled it; the upstream count remained one.

**Detection rerun, December 10, 2026:** Two nearby simulated clients, four seconds apart, different altitude filters. Direct calls are fixed at 15 seconds; shared clients honor the broker's due hint. Seven straight synthetic trajectories were scored against every one-second fix over 225 seconds, using the production Go tracker. There were 11 qualifying client/aircraft passes; six entered the inner quarter of the two-mile radius. Latency is measured at receipt from the first qualifying reference fix. Direct and shared runs have the same maximum available upstream rate (8/min); actual spend differs.

| Path | All hits | Inner hits | Misses | Unmatched / duplicates | All p50 / p95 | Inner p50 / p95 | Provider calls |
|---|---:|---:|---:|---:|---:|---:|---:|
| Direct polling | 9/11 | 6/6 | 2 | 0 / 0 | 4 / 13 s | 4 / 13 s | 31 |
| Scheduled shared cache | 8/11 | 6/6 | 3 | 0 / 0 | 13 / 22 s | 13 / 21 s | 13 |
| Scheduled share, initially queued | 10/11 | 6/6 | 1 | 0 / 0 | 5 / 20 s | 11 / 20 s | 11 |

In the queued run, prior demand had consumed eight API permits 40 seconds before the study; the clients waited 20 and 16 seconds. Prior load is excluded from the reported provider-call counts. The extra hits after waiting are a **sampling-phase effect**, not a benefit of queuing. Compared with the prior unscheduled shared lab run, scheduling saved three calls and preserved close-pass recall, but increased overall p95 from 17 to 22 seconds. This is one small synthetic comparison. The separate [historical study](../../../validation/TRAFFIC-STUDY.md) used a simulation model, not this HTTP implementation.

Tests also cover a full queue, ticket ownership and expiry, cross-replica rate enforcement, monthly rollover, cooldown after a superseded fetch, stale positions, advisory/live separation, overlapping but insufficient circles, polar/antimeridian bounds, and a database failure before transmission.

**Scheduler follow-up, December 10, 2026:** Two replicas preserved an older region's last-permit claim across reopen, while an unrelated warm read still succeeded. An abandoned claim expired and another region could spend the permit. A loopback executable upgrade from schema v2 to v3 preserved the cached version and single recorded attempt; SQLite integrity passed. The broker and shared Go race suites and vet passed. The dense unchanged-poll gate measured 16,615 B/op against its 64 KiB limit. These are local results with a synthetic origin, not distributed Azure measurements.

## Engineering gates

- **Bounded reads:** select only head metadata for the candidate regions and bands. On a new-format `unchanged` response, never read or decode the payload. For a full hit, read just the winning payload by key and published generation **after** admission commits; if it was replaced, return `202 refreshing` rather than mixing versions. Decode and filter outside the writer lock and recheck freshness at delivery. On publish, encode before taking the writer lock. The lab still writes the selected payload atomically in SQLite; the Azure design uses an immutable blob.
- **Database evolution:** schema v3 adds expiring region claims to v2's due times and queue lanes. Migration from any earlier lab schema is transactional and preserves cache versions, quota counters and ticket expiry. Existing heads without a due time become eligible when their evidence expires; tickets upgraded from v1 or earlier start in the API lane. Tests check rollback after policy mismatch and reject future schemas. Stop all old replicas before upgrading. For rollback, stop new replicas and restore an intact pre-upgrade SQLite backup (use SQLite's backup facility or a clean shutdown; copying only the main file with live WAL writers is not a backup). Never restore stale quota accounting into a real provider path.
- **Regression checks:** the broker workflow runs race tests, vet and a **64 KiB of Go allocations per dense conditional poll** gate (2,048 aircraft; 64 iterations, one CPU, no race instrumentation). A plan test seeds 4,096 unrelated fresh heads and checks that SQLite seeks by region rather than scanning all recent heads. A bounded-handler test verifies saturation is retryable without consuming quota or tickets. Timing measurements are evidence, not pass/fail thresholds on shared CI runners.

Run these commands from this directory after the dependency restore:

```powershell
go test -mod=readonly -run '^$' -bench '^BenchmarkWarmPoll$' -benchmem -benchtime=64x -cpu=1 -count=5 .
go test -mod=readonly -run '^$' -bench '^BenchmarkConcurrentWarmHTTP$' -benchtime=128x -cpu=4 -count=3 .
```

**Windows measurements, December 9, 2026:** sequential core polls include durable ingress and API accounting, not HTTP encoding or network time. Against the preceding `5a99055` implementation on the same host, the median of five dense `unchanged` runs fell from **6.79 ms / 2,203,159 B** per poll to **1.31 ms / 15,416 B**. A full dense read still costs about **2.55 MB** of Go allocations and went from **7.46 to 7.70 ms**: this change removes unnecessary work and lock duration, not the cost of returning aircraft. These measurements include the driver update from SQLite 3.50.4 to 3.54.1, which also incorporates the upstream [multi-connection WAL fix](https://sqlite.org/wal.html#the_wal_reset_bug).

The separate loopback HTTP benchmark used two server instances, one database, 16 concurrent clients and 128 warm conditional requests per run; p95 ranged from **128 to 148 ms**, p99 from **144 to 160 ms** over three runs. Limits were raised and the synthetic clock fixed for this contention measurement. This is neither a sustained-load test nor an Azure SLA. See the [production performance gate](../../../docs/azure-observation-cache.md#production-performance-gate) before enabling a managed feed.

**Historical HTTP gate:** [Three six-hour archive windows through two SQLite/HTTP replicas](../../../validation/BROKER-HTTP-REPLAY.md), paired with direct and modeled regional polling. The gate uses disposable local databases, with no production clients, live provider calls, or Azure services.

**Not production:** `X-Lab-Client` is a synthetic identity, not authentication. SQLite on one host is not Azure Table Storage or distributed load testing. Do not use the lab for private or operational telemetry. Aircraft-day trace caching, pacing the monthly allowance, authentication, browser waiting-room UX, Azure storage transactions, and wider coverage/latency acceptance remain follow-up work. See the [Azure design](../../../docs/azure-observation-cache.md).
