# Historical HTTP scheduler gate · December 10, 2026

**Verdict:** the implemented scheduler is worth taking forward for storage-adapter work. It served all 360 simulated sessions and cut upstream attempts by 39% relative to the modeled regional scheduler. It is **not ready for client cutover**: latency regressed in some locally concentrated workloads, and the dispersed runs lost one inner pass relative to the model. No client, notification setting, provider subscription or Azure resource changed.

## What ran

The real loopback handler and SQLite ledger served 106,449 requests across nine scenarios. For each of the April, May and June 2025 six-hour [archive cohorts](REPLAY.md), we ran seed 1 of the [traffic study](TRAFFIC-STUDY.md): 24 clustered sessions, 72 burst arrivals, and 24 dispersed sessions with a 90-second origin outage. Sessions include pauses, different locations and distinct radius/altitude settings. Two independent HTTP servers and DB handles shared one disposable database. Requests alternated replicas; one server and its DB handle were closed and reopened at the first request after simulated midpoint. A separate HTTP regression restarts the entire serving instance with outstanding tickets, checks the head ticket's identity, position and expiry, serves an unrelated warm read, and confirms that neither retries nor restarts mint another provider permit.

All three paths used the same user schedules, chronological archive, full-resolution reference passes, observed-only detector, eight-attempt rolling provider-minute ceiling and 120/minute API admission ceiling. **Direct** means independent polls sharing one product quota, not Windows installations with independent keys. **Model** is `due-fair-observed-only`; **HTTP** follows actual `Retry-After`, `nextPollAfterMs`, ticket, stream and version fields. One shared scorer counts passes during each session only. The origin can see only fixes at or before virtual now, charges failed attempts, and independently rejects a ninth call in any rolling minute. The durable ledger must balance against actual origin invocations after the restart. No history catch-up or inferred crossing is scored here.

## Results

Counts are client encounters summed across three days per workload, not unique aircraft. Inner means the closest qualifying archived fix was within one quarter of that user's radius. Latencies below are the **median of the three run-level percentiles**, in seconds, from first qualifying archived fix to detection at client receipt. They are conditional on hits; a fast percentile with many misses is not good performance. Inner banners are eligible modeled submissions (fresh, no more than three pop-ups per 15 s), not physical OS deliveries.

| Workload | Path | All hits / reference | Inner history / reference | Inner banners | p50 / p95 | Inner p95 | Provider attempts | Sessions never live |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| Clustered | Direct | 77/258 | 18/53 | 18 | 9.58 / 22.18 | 14.77 | 7,938 | 42 |
| | Model | 249/258 | 50/53 | 50 | 6.69 / 13.95 | 12.64 | 4,601 | 0 |
| | HTTP | 246/258 | 50/53 | 50 | 8.62 / 20.94 | 16.00 | 2,491 | 0 |
| Burst | Direct | 159/1,036 | 45/225 | 45 | 20.01 / 57.73 | 57.73 | 7,206 | 150 |
| | Model | 958/1,036 | 213/225 | 210 | 9.67 / 21.84 | 21.84 | 4,368 | 0 |
| | HTTP | 967/1,036 | 215/225 | 215 | 8.49 / 24.62 | 28.65 | 2,128 | 0 |
| Dispersed + outage | Direct | 121/625 | 50/268 | 50 | 8.35 / 14.88 | 14.52 | 8,274 | 48 |
| | Model | 548/625 | 249/268 | 249 | 13.60 / 29.18 | 29.40 | 7,624 | 0 |
| | HTTP | 552/625 | 248/268 | 248 | 11.69 / 28.70 | 29.14 | 5,485 | 0 |

HTTP: 1,765/1,919 total (154 misses), 513/546 inner (33 misses), 513 inner banner attempts, zero unmatched or duplicate alerts; 10,104 origin attempts including 33 outage failures. Model: 1,755 total, 512 inner, 509 inner banners; 16,593 attempts. Direct: 357 total, 113 inner, 113 inner banners; 23,418 attempts. All three paths had zero unmatched/duplicates in these observed-only runs.

**Why results can differ:** the model assigns two fixed clustered catchments and four dispersed catchments. In the actual requests the locations mapped to **one** level-8 S2 parent for clustered/burst and **three** for dispersed. Demand merging saves polls but changes when fresh fixes arrive. Simultaneous clients can follow the same due hint and compete for API admission: the burst runs returned 168, 1,128 and 648 `api_limited` responses respectively. Lower latency was not uniform even within a workload: June burst inner p95 rose from 14.64 s modeled to 29.27 s HTTP, while May fell from 42.95 s to 25.08 s. Geometry, timing, retries and admission differ together; this comparison does not isolate a single cause. **Next experiment:** hold S2 grouping fixed across both paths and A/B bounded client retry spread and quiet discovery cadence, inspecting the missed dispersed inner encounter. Do not relax evidence thresholds or replay old alerts to improve these numbers.

## Reproduce

Use the three normalized JSONL files and their `-opening.jsonl` files from the [prior traffic study](TRAFFIC-STUDY.md#reproduce); the main files matched the published SHA-256 digests. Nothing downloads during the test. From the scheduler worktree run:

```powershell
# Point to the private local evaluation directory, not to an aircraft provider.
$env:OVERHEAD_BROKER_REPLAY_DIR = (Resolve-Path .build-tools\traffic-study).Path
$env:CGO_ENABLED = '1'
$env:GOPROXY = 'off' # after restoring the lab's pinned modules
Set-Location engine\labs\broker
go test -mod=readonly -run '^TestHistoricalHTTPBroker$' -parallel 3 -count=1 -timeout 15m -v .
```

In a separate worktree, use the absolute path to the existing evaluation directory instead. Ordinary CI skips external archives but runs a generated-fixture HTTP replay, ticket/restart, freshness and race tests. Run with a local Go toolchain and compatible C compiler as described in the [broker runbook](../engine/labs/broker/README.md).

**Limits:** one paired seed, three regional opening cohorts, idealized archive availability, virtual one-second steps, and a synthetic notification policy. Real HTTP/SQLite code ran; wall-clock request latency, overlapping concurrent requests, lock-screen/OS notification delivery, real provider coverage and Azure contention/cost were not measured by this replay. The existing separate concurrency test checks 100 simultaneous cold clients. Do not extrapolate aggregate recall or provider cost to a production population.
