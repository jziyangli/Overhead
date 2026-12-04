# Prioritizing near-overhead passes

Seven of the original 13 Sammamish misses were in the outer quarter of the two-mile radius. Four came within 1.10–1.21 miles. Two came within half a mile, with closest recorded positions of 0.12 and 0.34 miles. Both fell into six-minute polling gaps. The first of the two changed ground track by about 130° between polls and the second by 137°. Under the original starting conditions, the revised scheduler detected the 0.34-mile pass and still missed the 0.12-mile pass. [Original miss evidence](sammamish-misses.csv)

## Scheduler change

With adaptive polling and an effective budget interval of at least 180 seconds, check again sooner when a closing aircraft could turn into the inner quarter of the radius. The extra check applies when the straight-track projection misses the existing approach corridor, the aircraft is sufficiently inbound, and it could reach the inner quarter within 150 seconds at its observed speed. The request remains subject to the persisted token bucket and the provider quota. Notifications still depend on an observed position or a qualifying estimate between two actual observations.

Earlier experiments tried choosing a predicted near-overhead pass over a predicted edge pass and imposing shorter waits on closing traffic. The two original close misses involved large turns. A policy that simply ranked straight-track projections could rarely help with those turns. The current policy uses the possibility of a turn only to time another observation.

## Results

The comparison starts with the archived opening snapshot at both locations. The original 20-of-33 result started with no opening reports. The bands use each encounter's closest recorded qualifying position. For the two-mile radius, the inner band is at or within 0.50 miles, the middle band is over 0.50 through 1.50 miles, and the edge band is over 1.50 through 2 miles.

| 180-second budget | Near-overhead hits, old → new | All hits, old → new | Requests, old → new |
| --- | ---: | ---: | ---: |
| Sammamish, ordinary start | 3/6 → 4/6 | 19/34 → 17/34 | 212 → 211 |
| Klahanie Park, ordinary start | 5/5 → 5/5 | 17/33 → 20/33 | 201 → 215 |
| Sammamish, varied starts and outages | 4.23/6 → 5.19/6 | 17.77/34 → 19.80/34 | 206 → 216 |
| Klahanie Park, varied starts and outages | 4.26/5 → 4.26/5 | 13.89/33 → 16.95/33 | 198 → 215 |

The varied-start rows average the three-day totals for seeds 17–64 under two conditions per seed. One varies the initial poll time, and the other uses the same start with a 30–600 second provider outage on each date. Seeds 1–16 were used to compare candidate policies. The validation seeds use new timings on the same aircraft observations. For Sammamish the lowest close-pass count across validation trials rose from three to four. In Klahanie it fell from three to two, with the same mean. In the ordinary-start Sammamish replay, the hit counts rose by one each in the inner and edge bands and fell by four in the middle band.

At a 15-second budget the baseline caught all six Sammamish inner encounters and all five Klahanie inner encounters. Some simulated outages still caused misses. Zero duplicate or reference-unmatched alerts occurred across the final study. A request may still be delayed by the quota, and aircraft may move through the circle between polls or during a provider outage. The results quantify detection reliability in the available sample. It consists of three six-hour windows and follows only the initial regional aircraft cohorts.

## Reproduce

Fetch the traces and opening observations using the [original replay](REPLAY.md) and [opening snapshot](KLAHANIE.md) instructions. Run the comparison from the engine directory.

```powershell
$samples = '../.build-tools/april-final.jsonl','../.build-tools/may-final.jsonl','../.build-tools/june-final.jsonl'
go run ./cmd/replay -study overhead @samples
```

Each CSV row holds reference counts, hits, requests, unmatched alerts, duplicates and median inner-band detection latency for one six-hour window. Both schedules use the same chronological feed, tracker, budget and seeded timing. [Full comparison](overhead-replay.csv)

The Go race suite and static analysis passed. The x64 Release solution and worker built on Windows, all 38 .NET tests passed, and all four worker process smoke checks passed.
