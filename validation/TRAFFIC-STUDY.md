# Shared feed: chronological traffic simulation

December 10, 2026. **Archived aircraft, simulated clients and transport.** No live provider credentials, Azure resources, or real notifications are used. This study evaluates scheduling and admission choices; it does not measure Azure capacity or deploy a scheduler.

## What was held constant

- The three six-hour [ADS-B Exchange evaluation cohorts](REPLAY.md) and their separate [opening snapshots](KLAHANIE.md). All three main input hashes match the existing replay notes. The original observation timestamps and resolution are retained for scoring. These cohorts follow aircraft present at opening, not all later arrivals, and do not establish another provider's coverage.
- Four paired session seeds per cohort and traffic pattern. An ordinary clustered workload has 24 sessions in two areas. The burst workload has 72 sessions arriving in three waves in the same two areas. The dispersed case has 24 sessions across four Seattle-area catchments and a 90-second source outage. One quarter of sessions also have a simulated 35–65 second client-side suspension. The position and time schedule for each client is identical across policies; user centers are generated around public reference points.
- A common rolling **8 upstream attempts/minute**, including failed attempts. The modeled application admits at most **120 successful observation responses/minute**, including `unchanged`; the hard ingress cap is 480. This compressed comparison budget is not an entitlement or a monthly quota model. Client retries use deterministic 4–8 second delays. No raw positions are returned by admission responses.
- Per-user radius (1, 2 or 5 miles) and altitude limits; the real Go qualification, tracking and interpolation code. Score against the full-resolution observations during each session, at each center, preserving the existing five-minute reference grouping. Report inner-quarter recall by the reference pass's closest recorded position, not the estimated distance. Use p95 across detection times within each run. A banner count is a **submission attempt** under modeled freshness and burst rules, not OS delivery.

## What changed between designs

| Policy | Model |
|---|---|
| `direct-pooled` | Independent fixed-cadence client polling with no sharing, constrained by the same fleet-wide provider quota. This is not a claim about a Windows installation with a personal budget. |
| `miss-fifo` | An expired 10-second snapshot can trigger a demand fetch; join the global FIFO under pressure. |
| `due-fifo` / `due-cache-first` | Separate 15-second region due time from the 10-second evidence window; align polls to the due time. Compare global FIFO for new clients against allowing an eligible fresh hit to proceed without waiting on unrelated upstream demand. Both still honor API and provider caps. |
| `due-adaptive` | Schedule region refreshes using the production approach predictor around a coarse seven-mile envelope. This can defer quiet checks to 30 seconds; exact user centers remain a client-side concern. |
| `due-fair` / `due-fair-buffer` | Add oldest-due preference, a minimum cadence based on recently active regions and the common quota, and 0–2 seconds of client spread. The buffer variant replays already-fetched missed frames from the last 90 seconds after a stall. It never fetches archived data that the broker did not collect. Evidence older than the live window can repair history, never send a late banner. |
| `due-cache-first-buffer` / `due-observed-only` | Isolate the recent-frame buffer and the effect of turning off interpolation on the fixed regional schedule. |
| `due-fair-observed-only` | Repeat the budget-aware policy with the same poll schedules and interpolation disabled. This pair uses the same API and provider call counts in every run. |

This is a deterministic application model: service and network time are not included. It uses fixed catchments rather than the live broker's S2 lookup, and a simplified queue and quota. It does not simulate Azure Table/Blob latency, license limits, actual radio delay, storage crashes, notification permissions, or a full-network feed. The separate lab regression uses the real HTTP and SQLite broker to test refresh coalescing, overload, and ticket persistence.

## Results

360 policy runs: three archive days × three traffic patterns × four session seeds × ten policies. Rows below sum the 12 trials per workload. Denominators are **client-encounters**, not unique aircraft; repeated seeds and nearby users can score the same pass. Inner latency is the median of run-level p95s over hits, not a pooled percentile or a substitute for recall. False hits are alerts unmatched by the available archive; the archive is not complete ground truth.

| Traffic | Policy | All history hits | Inner history hits | Inner banners | Inner p95, s | Unmatched / duplicate | Provider attempts |
|---|---|---:|---:|---:|---:|---:|---:|
| Clustered | Miss-driven FIFO | 1,034/1,050 | 215/215 | 215 | 17.77 | 3 / 0 | 32,664 |
| Clustered | Fixed due + cache-first | 1,033/1,050 | 215/215 | 215 | 13.29 | 3 / 0 | 32,679 |
| Clustered | Budget-aware due | 1,034/1,050 | 215/215 | 215 | 13.29 | 3 / 0 | 19,268 |
| Clustered | Budget-aware, observed only | 997/1,050 | 208/215 | 208 | 13.29 | 0 / 0 | 19,268 |
| Burst | Miss-driven FIFO | 3,809/4,251 | 822/907 | 813 | 31.85 | 6 / 1 | 28,809 |
| Burst | Fixed due + cache-first | 4,024/4,251 | 898/907 | 886 | 42.68 | 7 / 1 | 28,824 |
| Burst | Budget-aware due | 4,043/4,251 | 897/907 | 885 | 24.32 | 4 / 1 | 17,488 |
| Burst | Budget-aware due + buffer | 4,136/4,251 | 907/907 | 808 | 30.84 | 10 / 1 | 17,488 |
| Burst | Budget-aware, observed only | 3,908/4,251 | 863/907 | 851 | 23.61 | 0 / 0 | 17,488 |
| Dispersed + outage | Miss-driven FIFO | 814/2,752 | 282/908 | 281 | 66.98 | 0 / 0 | 31,662 |
| Dispersed + outage | Fixed due + cache-first | 574/2,752 | 163/908 | 163 | 18.56 | 0 / 0 | 30,768 |
| Dispersed + outage | Adaptive due only | 2,316/2,752 | 800/908 | 800 | 57.47 | 0 / 1 | 29,975 |
| Dispersed + outage | Budget-aware due | 2,635/2,752 | 903/908 | 903 | 29.33 | 0 / 1 | 29,802 |
| Dispersed + outage | Budget-aware, observed only | 2,344/2,752 | 833/908 | 833 | 29.33 | 0 / 0 | 29,802 |

### Decisions from the iterations

1. **Share regional observations and pace refreshes across active regions.** In dispersed runs, fixed due gave 117 of 288 sessions no usable result at all; plain adaptive reduced that to 11; adding the budget-aware policy reduced it to zero. At only eight calls/minute, four continuously active regions cannot all get a 15-second cadence. In clustered runs the budget-aware variant cut calls by 41% versus fixed due without losing an inner hit. In bursts it cut admission deferrals from 148,017 to 27,417, not to zero. A 15-second user poll for 72 active users would require up to 288 polls/minute, above the 120/minute model. Carry freshness, `nextDue` and retry hints separately; continue to reject work beyond limits instead of serving stale evidence.
2. **Do not declare a global FIFO acceptable from these runs.** With fixed due, cache-first removed 192 admission deferrals in the dispersed workload but recovered no extra encounters; provider-cap pressure dominated. The actual broker's 100-client test still proves one fetch for one shared key, not cross-region fairness. Keep the queue for scarce work, not for fresh hits, and next test a deliberately blocked cold region alongside sustained warm reads under burst and database latency.
3. **Do not enable catch-up on the notification tracker.** During bursts, the buffer restored 93 history hits at identical provider spend but submitted 77 fewer inner banners and added six unmatched detections. In this model, finding an encounter on a historical frame can mark it present before the current frame can submit an alert. The next design should prioritize the live stream, then merge history-only corrections without retroactively suppressing valid current alerts. The buffer only contains snapshots already fetched; it cannot repair an upstream observation gap.
4. **Keep the observed/estimated distinction and investigate the errors before defaulting managed alerts to interpolation.** On the same budget-aware schedule, estimates recovered 111 additional inner encounters and 463 additional total encounters across all patterns, at the cost of seven unmatched and two duplicate alerts. Observed-only had zero unmatched or duplicate alerts in this sample, but misses more true passes. Keep observed-only as the low-risk pilot option or label estimates behind an opt-in, preserve the current geometric and freshness checks, and inspect the unmatched segments and repeated encounters before broad enablement. The evidence does not justify loosening those checks.
5. **Validate the transport separately.** Record actual client p95/p99, queue expiry and DB work in synthetic Azure staging against an approved budget. Compare clustered and dispersed recall on additional unseen regions, fuller cohorts and outage timings. Add focused tests for notifying before enrichment and for replay while locked/asleep; this model neither times enrichment nor submits to an OS.

**Validation:** replay and shared-core race suites passed, plus replay vet. The loopback broker's concurrent cold fetch, durable FIFO and overload tests passed independently. The 360 CSV rows were checked for a complete paired matrix and identical per-run request counts for the budget-aware observed/estimated comparison.

## Reproduce

From the repository root, use the existing importer and local toolchain. Downloading the public evaluation archive is opt-in. The replay itself is offline.

```powershell
New-Item -ItemType Directory -Force .build-tools\traffic-study | Out-Null
foreach ($day in '2025-04-01','2025-05-01','2025-06-01') {
    python validation\fetch_replay.py $day ".build-tools\traffic-study\$day.jsonl" --workers 4
    python validation\fetch_replay.py $day ".build-tools\traffic-study\$day-opening.jsonl" --opening-only
}
Set-Location engine
go run ./cmd/replay -study traffic ..\.build-tools\traffic-study\2025-04-01.jsonl ..\.build-tools\traffic-study\2025-05-01.jsonl ..\.build-tools\traffic-study\2025-06-01.jsonl
```

The CSV includes every seed, recall numerators and denominators, false hits and duplicates, latency, notification attempts and suppressed late alerts, provider calls and deferrals, client polls, admission delays and queue peak.
