# Sammamish misses and Klahanie Park detection tests

## Why the original Sammamish run detected 20 of 33

The archived positions show 33 encounters within two statute miles during three six-hour windows. At the 180-second request budget the production scheduler made 211 requests, resulting in 19 observed alerts and one estimated alert. For every missed encounter the scheduler sampled zero qualifying in-radius positions. The interval between the first and last recorded in-radius positions for a miss ranged from a single fix to 44.21 seconds. The actual entry and exit times could fall between recorded positions. [Per-encounter evidence](sammamish-misses.csv)

| Misses | What the replay showed |
| ---: | --- |
| 8 | The scheduler chose the full 360-second quiet wait. Each aircraft was visible at both polls. Reports were 353–362 seconds apart, exceeding the 180-second interpolation limit. Ground tracks changed by 30–137°. A straight line could not agree with both endpoint tracks within the required 10°. Evaluating each aircraft on its own also returned a 360-second wait. |
| 4 | Two May and two June encounters fell in the opening six minutes. The original trace replay began with an empty poll at 18:00 UTC. By the next poll, the aircraft were already 9.91–33.83 miles away. Restoring the actual opening snapshot recovered zero of those four at the 180-second budget. |
| 1 | On June 1 the scheduler requested a poll 38 seconds after 19:07:29 UTC. The token budget delayed the poll until 19:10:09, a 160-second gap. At the requested time the archive had a position roughly 1.11 miles away at 12,350 ft. The pair actually sampled had a 51.6-knot speed change, exceeding its 50.1-knot tolerance. |

The opening-snapshot experiment matched 18 of the original 33 Sammamish encounters and one additional encounter visible at opening. Restoring the initial traffic changes later poll times too. The per-encounter audit found zero eligible estimates lost to duplicate suppression. [Opening-snapshot comparison](opening-replay.csv)

### Would more frequent quiet-period polls help?

Only the maximum quiet wait changed in this experiment. Each run started under the original Sammamish conditions and used the same production token budget. Moving one request can change which later passes are captured.

| Quiet wait | Encounters out of 33 | Requests in 18 hours | Gained / lost against 360 seconds |
| ---: | ---: | ---: | ---: |
| 360 s | 20 | 211 | 0 / 0 |
| 270 s | 21 | 264 | 4 / 3 |
| 180 s | 15 | 358 | 1 / 6 |

The 270-second cap spent 53 additional requests for one net detection. The evidence favors keeping the production thresholds pending a larger sample that includes aircraft arriving throughout the observation window. [Quiet-wait trials for both locations](quiet-cap.csv)

## Klahanie Park replay and fuzz results

The center was the published Klahanie Park project location at 47.576470°, −122.006670°. The replay covered 18:00–24:00 UTC on April 1, May 1 and June 1, 2025. Each run started with the archived opening reports already available when polling began. The production tracker used a two-mile radius, a 0–40,000 ft altitude range, adaptive polling and conservative interpolation. There were 33 reference encounters across the three windows. [Washington Department of Ecology location record](https://apps.ecology.wa.gov/separ/Main/SEPA/Record.aspx?SEPANumber=202202668) · [Archive selection and scoring](REPLAY.md)

| Request budget | Baseline hits / 33 | Baseline requests | Random start, hits / 33 | Same starts + outage, hits / 33 |
| ---: | ---: | ---: | ---: | ---: |
| 15 s | 32 | 2,228 | 32–32 | 29–32 |
| 90 s | 23 | 388 | 20–23 | 18–24 |
| 180 s | 17 | 201 | 10–19 | 9–20 |

Each of 64 seeds varies the first poll by 0 through budget minus one seconds and places one simulated provider outage lasting 30–600 seconds in each six-hour window. Each seed runs both with and without that outage. Ranges are the minimum and maximum across same-seed three-date totals. A changed schedule can occasionally catch an encounter missed by the baseline. All 1,161 day/scenario combinations produced zero duplicate alerts and zero alerts unmatched by the reference. The repeated trials sample timing sensitivity on the same traffic. They do not establish a live detection rate. [Per-trial results](klahanie-trials.csv)

Separately, the Go mutation fuzzer completed 1,693,140 executions in a 45-second campaign across 0.5-, 1-, 2- and 5-mile radii. It varied position, altitude, speed, track, position age and report timing, including missing aircraft, failed polls, ground reports, incomplete motion data and repeated snapshots. No tested property failed. Properties cover evidence for emitted observed and estimated alerts, geographic and altitude filters, and duplicate suppression. Recall is measured by the archived replay.

## Reproduce

Fetch the three normalized traces using the commands in [the original replay instructions](REPLAY.md). From the repository root, extract the fresh opening observations into the same directory as the trace files.

```powershell
foreach ($day in '2025-04-01','2025-05-01','2025-06-01') {
    python validation/fetch_replay.py $day ".build-tools/$day-opening.jsonl" --opening-only
}
Set-Location engine
$samples = '../.build-tools/april-final.jsonl','../.build-tools/may-final.jsonl','../.build-tools/june-final.jsonl'
go run ./cmd/replay -study sammamish-misses @samples
go run ./cmd/replay -study quiet-cap @samples
go run ./cmd/replay -study opening @samples
go run ./cmd/replay -study klahanie @samples
go test ./internal/core -run '^$' -fuzz '^FuzzKlahanieEncounters$' -fuzztime 45s -parallel 4
```

| Opening snapshot | Fresh reports | Normalized JSONL SHA-256 |
| --- | ---: | --- |
| April | 82 | `01c40c8d3de1ac74b392fea4883689ca5d6f132b23b7d969257d4d87ac61a5a7` |
| May | 201 | `d8b4fc2138f81035b309e50a162924d912929e55d6f3e0ce38a3b6cc32565e05` |
| June | 189 | `cb8820d29b3e42fddcd48fc76aa194f21710196c79c06001925c9a8237548b67` |
