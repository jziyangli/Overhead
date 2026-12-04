# Cerritos Park East fuzz and replay

The test uses the published Cerritos Park East reference point at **33.8787°, −118.0498°**. The City of Cerritos identifies the park at 13234 East 166th Street. [City park page](https://www.cerritos.gov/recreation-culture/parks/cerritos-park-east) · [Published coordinates, table 3-6](https://www.waterboards.ca.gov/rwqcb4/water_issues/programs/stormwater/municipal/watershed_management/san_gabriel/lower_sangabriel/LSGRWMP2017update.pdf#page=138)

## Detector mutation fuzzing

The Go fuzzer ran for 60 seconds with four workers and completed **1,557,259 executions** without a failed property. It mutated sequences of position, altitude, speed, heading, age and observation time across 0.5-, 1-, 2- and 5-mile radii. It also exercised missing aircraft, failed polls, ground reports, missing fields and repeated snapshots. The checks require qualifying position evidence for observed alerts, fresh endpoints for estimates, and suppression of repeated alerts during continuous presence.

## Historical timing replay

The archived sample covers 18:00–24:00 UTC on April 1, May 1 and June 1, 2025. Each opening cohort is selected from the real opening snapshot within 32.6–35.2° N and 119.6–116.5° W. Observations from those aircraft in the same box supply the chronological replay and its reference. Aircraft absent from the opening cohort are excluded. Reference positions also depend on what the archive captured and retained. [ADS-B Exchange evaluation archive](https://www.adsbexchange.com/data-products/sample-data/)

| UTC date | Trace observations | Trace SHA-256 | Opening SHA-256 |
| --- | ---: | --- | --- |
| 2025-04-01 | 234,001 | `dbf6bac3bc3d02930ca3dcd4362210836bb8108bb49bc246b3b07793c32a2103` | `90ec63c792854af8c7c97bc112166cb369c3de21307a15f3639690d17b5f1f38` |
| 2025-05-01 | 353,315 | `4e9859b13d51b6201f40f48a2ebaccd6d660d1ba5f77fad9be1959531ed7e8eb` | `ca608a1a2a5ae5129e2cda01c939e8c4d37535ee351d13acfb77a2d7ac5dc6bb` |
| 2025-06-01 | 321,346 | `32105cb6404cd9010f2608d9f48740e8c71f101b44e4b203a617767a548d3088` | `d04b199130f7c522cc630e8ef53fc980d9842fb856d49545a108d5ca123573dd` |

The production detector, scheduler and token budget run with adaptive polling and conservative interpolation enabled, a 0–40,000 ft altitude range, four statute-mile alert radii (0.5, 1, 2 and 5) and three target intervals (15, 90 and 180 seconds). The first trial starts at 18:00 UTC. Each of 64 deterministic seeds is tested with a shifted first poll and again with the same shift plus a simulated outage of 30 seconds to 10 minutes. The inner band uses the closest qualifying archived position at or within one-quarter of the radius. The CSV records both inner-band and overall detections, requests, duplicates, unmatched alerts, and latency percentiles from the first qualifying archived fix to simulated alert emission. The simulation has no live provider or Windows delivery latency. [Per-trial data](cerritos-trials.csv)

### Two-mile results

| Polling target | Baseline detections | Baseline requests | Shifted starts | Shifted starts with outage | Inner half-mile detections with outage |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 15 s | 25/26 | 2,268 | 25/26 | 22–26/26 | 6–8/8 |
| 90 s | 25/26 | 395 | 23–25/26 | 21–25/26 | 6–8/8 |
| 180 s | 20/26 | 233 | 15–21/26 | 16–21/26 | 5–8/8 |

The ranges use the same-seed totals across the three six-hour windows. All three baseline targets detected all eight inner-half-mile encounters. At 15 seconds, the single ordinary-start miss came within 1.868 miles and had qualifying fixes spanning 13.55 seconds. Its in-radius observations fell between requests 28 seconds apart, and the two sampled positions did not qualify for interpolation. Every two-mile trial produced zero duplicate or reference-unmatched alerts. The 90-second setting matched the 15-second baseline with fewer requests. The 15-second setting was more consistent when start times varied.

### Findings at other radii

The half-mile runs counted 136 estimated alerts unsupported by a qualifying archived fix. In an audited June example, the segment estimated a 0.423-mile crossing, and the closest of the three archived fixes in that segment was 0.648 miles. The archive cannot establish the path between those fixes. All one-mile runs produced zero unmatched or duplicate alerts.

The five-mile runs counted 618 repeats against the replay's encounter definition. Four unshifted April repeats were audited. The tracker observed two outside fixes and let its re-entry timer expire. It had missed 13–85 intervening inside fixes per repeat. The aircraft crossed the boundary several times within each archive encounter. The 136 unmatched counts and 618 repeat counts include the same traffic under multiple timings, budgets and outage conditions. These are counts across 4,644 trials, comprising 1,548 cases at each polling target across all four radii.

The subsequent [paired rule comparison at Cerritos and Klahanie](encounter-study/README.md) measures how many archive-supported return visits would be lost by stricter duplicate suppression.

## Reproduce

Run from the repository root with Python, curl and Go available.

```powershell
$dir = '.build-tools/cerritos'
New-Item -ItemType Directory -Force $dir | Out-Null
$dates = '2025-04-01','2025-05-01','2025-06-01'
$bounds = '--bounds','32.6','35.2','-119.6','-116.5'
foreach ($day in $dates) {
    python validation/fetch_replay.py $day "$dir/$day-opening.jsonl" --opening-only @bounds
    python validation/fetch_replay.py $day "$dir/$day.jsonl" --workers 4 @bounds
}
Set-Location engine
$samples = $dates | ForEach-Object { "../$dir/$_.jsonl" }
go run ./cmd/replay -study cerritos @samples
go test ./internal/core -run '^$' -fuzz '^FuzzCerritosParkEastEncounters$' -fuzztime 60s -parallel 4
```

On Windows, `go vet ./...` and `go test -race -count=1 ./...` passed. The April Cerritos replay, the existing Klahanie replay and the Seattle opening sample reproduced byte for byte.
