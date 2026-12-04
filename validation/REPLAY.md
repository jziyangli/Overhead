# Seattle-area historical replay

The evaluation uses real ADS-B Exchange first-of-month traces around a public Sammamish reference point at 47.616°, −122.035°. Each cohort starts with aircraft present in a regional bounding box in the 18:00 UTC snapshot and follows those aircraft until midnight UTC. Selection uses the opening snapshot. This design limits download size and excludes traffic entering the region from outside the opening cohort. Later hours therefore represent lighter traffic than a complete regional feed. [ADS-B Exchange sample data](https://www.adsbexchange.com/data-products/sample-data/) · [Trace fields and units](https://github.com/wiedehopf/readsb/blob/dev/README-json.md)

| UTC date in 2025 | Selected aircraft | Local observations | Normalized JSONL SHA-256 |
| --- | ---: | ---: | --- |
| April 1 | 82 | 47,118 | `a4964ceedd5e33d3829e404de35f4c8d212b38c2605824e2ec45902a783cb6b9` |
| May 1 | 202 | 157,575 | `a62ed36720db1fd899e652ef4a46caa492e6ca3b8210c73e6dad0026e087299f` |
| June 1 | 189 | 119,816 | `5b3cf4debfba4c2ba4d67969034105c828bb95b6f58089a45383ff752cb8f17a` |

From the repository root, with Python 3, curl and Go on PATH:

```powershell
New-Item -ItemType Directory -Force .build-tools | Out-Null
python validation/fetch_replay.py 2025-04-01 .build-tools/april-final.jsonl
python validation/fetch_replay.py 2025-05-01 .build-tools/may-final.jsonl
python validation/fetch_replay.py 2025-06-01 .build-tools/june-final.jsonl
Set-Location engine
$samples = '../.build-tools/april-final.jsonl','../.build-tools/may-final.jsonl','../.build-tools/june-final.jsonl'
go run ./cmd/replay @samples
go run ./cmd/replay -outage @samples
```

Each date covers 48 combinations of nominal request interval (15/90/180 seconds), radius (0.5/1/2/5 statute miles), fixed/adaptive polling and interpolation off/on. The control uses every qualifying observed fix, grouping fixes by hex into encounters after a five-minute gap. The simulator calls production qualification, tracking, search radius, desired interval and token-budget code. Observations enter through a forward-only time cursor. It assumes availability at recorded time and ages the last known fix. It never supplies future fixes, a smoothed path or eventual arrival to the detector. Reference matching happens after each decision.

An observed alert matches a qualifying reference fix. An estimated crossing needs an actual in-radius reference fix in its supporting segment to score a hit. Repeated matches count as duplicates. Latency is measured from first qualifying reference fix to simulated alert emission. The position-error metric compares segment interpolation with the closest sampled in-radius fix at that fix's timestamp. A separate radial error compares estimated closest range with minimum observed range. Empty metric cells indicate an empty denominator. Turn, climb, descent and gap columns give matched/total reference encounters with a ≥5° report-to-report turn, ≥500 ft/min climb/descent, or preceding gap over 30 seconds. These categories overlap.

## Results

| 2 miles, 180-second budget, 33 reference encounters | Hits | Recall | Requests | Requests/hit |
| --- | ---: | ---: | ---: | ---: |
| Fixed | 4 | 12.1% | 360 | 90.0 |
| Fixed with interpolation | 9 | 27.3% | 360 | 40.0 |
| Adaptive | 19 | 57.6% | 211 | 11.1 |
| Adaptive with interpolation | 20 | 60.6% | 211 | 10.6 |

At this setting one of the 20 hits was estimated. Its interpolated position differed by 0.138 mi at the closest sampled fix, with 0.014 mi absolute radial error. In June the adaptive/interpolated run matched 5 of 13 encounters; its median latency was 20 seconds. Across the three dates there were zero unmatched and zero duplicate alerts in this setting. A simulated ten-minute network interruption beginning 30 minutes into each run reduced the adaptive/interpolated total to 17 of 33, using 203 requests and production retry backoff.

At 5 miles and a 90-second target, fixed polling with interpolation matched 67 of 83 using 720 requests; adaptive with interpolation matched 61 using 419. This trade-off supports retaining the selectable modes. The observed sample gives no basis for increasing interpolation confidence, selecting a universally best mode or promising the synthetic replay's recall. The candidate's stricter re-entry evidence can suppress genuine returns if both outside positions are missed. Two configuration runs emitted an inferred departure in the no-outage matrix; repeated configurations can share an underlying encounter. No independent manifest was available to validate either inference.

An independent rerun from the same three input hashes reproduced both CSVs byte for byte. The full matrices contain 144 rows each, including full-resolution reference counts, precision, false positives, duplicates, latency, estimates and stratified recall. A zero count of unmatched alerts in a sampled period cannot establish a real-world false-positive rate. Trace compression, missing ground records, publication delays, enrichment/UI delivery time, provider-specific receiver coverage and the cohort selection all affect transfer to live use. This study covers 18 sampled hours. Raw evaluation data stays local. [Normal replay](historical-replay.csv) · [Outage replay](historical-outage.csv)

The archived matrices were produced with the scheduler in commit `8cff5ff`. See the [Sammamish miss audit and Klahanie Park fuzz results](KLAHANIE.md) for individual misses, the [near-overhead comparison](NEAR-OVERHEAD.md) for results with the current scheduler, the [polling-budget study](POLLING-BUDGET.md) for wider scans, provider alternation, buffered history and continuous input, and the [Cerritos Park East replay](CERRITOS.md) for a Southern California sample.
