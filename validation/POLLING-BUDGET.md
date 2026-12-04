# Catching close passes within the polling budget

The April 1, 2025 Sammamish aircraft came within 0.12 miles of the center. It spent about 36 seconds inside the two-mile alert circle. The first of two polls six minutes apart saw the aircraft about 24 miles away and moving away from the alert area. It turned and flew through the circle between requests. The high-resolution archive contained 72 in-radius positions.

## Historical comparison

The replay uses the production budget, scheduler and encounter tracker over the three archived six-hour cohorts at the Sammamish and Klahanie Park reference points. Both locations use a two-mile radius and the archived opening snapshot. Counting each location separately gives 67 reference encounters. Eleven reach the inner quarter of the radius, within 0.50 miles. A simulated request can access observations only up to its request time. The history and stream models use actual positions and never manufacture interpolated crossings.

The table averages the six-window totals over 32 deterministic seeds that shift the first request. The second set of runs uses the same shifts and a 3–10 minute request outage in each window. Counts are illustrative for these cohorts, which share regional traffic and include aircraft present at opening. The replay assumes provider data is available at its recorded observation time. It excludes real HTTP and desktop delivery latency.

| Approach | Requests, shifted starts | All hits / 67 | Close hits / 11 | Close hits / 11 with outages |
| --- | ---: | ---: | ---: | ---: |
| Current adaptive polling | 432 | 37.47 | 9.59 | 9.22 |
| Evenly space the same number of calls | 432 | 12.22 | 4.81 | 4.03 |
| Double the snapshot search radius | 432 | 37.47 | 9.59 | 9.22 |
| Project a turn from two recent headings | 432 | 37.06 | 9.25 | 8.91 |
| Recheck when reachable traffic could turn in | 542 | 40.84 | 9.09 | 8.94 |
| Recheck during quiet periods while leaving a token in reserve | 712 | 41.06 | 9.12 | 8.91 |
| Poll every 180 seconds | 720 | 21.78 | 7.06 | 6.81 |
| Alternate two providers every 180 seconds | 720 | 21.78 | 7.06 | 6.94 |
| Current schedule with 180 seconds of regional position history | 432 | 65.53 | 11.00 | 10.78 |
| Current schedule with 360 seconds of regional position history | 432 | 67.00 | 11.00 | 10.88 |

The evenly spaced comparison uses the current scheduler's realized request count for each replay as its predetermined allocation. The scheduler has no reference positions to decide when to request. The experimental refresh policies use the same token-bucket ceiling but make more requests. At both centers, doubling the radius produced exactly the same results while returning about 19% more aircraft rows. An extra wider snapshot would also consume a request. The existing search area already included the 0.12-mile aircraft before it turned.

Both provider schedules have one combined request every three minutes. They use identical observations when available, and one simulated provider keeps working during the other's outage. Alternation improved overall detections from 21.16 to 21.44 during outages and made no difference in the runs without outages. Live provider coverage, common outages, mismatched fixes and source attribution still need separate validation.

For regional history, each successful request returns the usual latest positions plus previously unseen archived observations from the last three or six minutes within the alert radius and a one-mile margin. The margin supplies exit evidence and the window bounds delayed alerts. During simulated API outages the underlying observations continue to reach the archive. The six-minute history model returned about 9% more aircraft and position rows than the baseline with shifted starts. This measures response entries rather than bytes. In the unshifted replay it caught 67 of 67 versus 37 of 67 with exactly 426 requests. The 0.12-mile pass registered at the next poll, about 40 seconds after its first qualifying position in the regular archive. It was recovered in all 32 shifted-start runs versus 24 of 32 with snapshots, and in 30 of 32 outage runs versus 19 of 32. A six-minute window can still expire during a longer outage.

The ideal continuous replay delivered every archived position chronologically and caught 67 of 67, including all 11 close passes, without HTTP polls. This is a reference for a feed with complete archive coverage and zero transport delay. It is an upper bound for this sample, with hardware, feed latency and receiver coverage left unmeasured. No configuration generated an alert unmatched by the archive or a duplicate alert.

## Transport options

* **Outbound stream.** An existing local ADS-B receiver with readsb can provide SBS or Beast over TCP. This is the direct option for live detection without drawing from an HTTP budget. An optional input adapter could share the encounter tracker, history and notifications, with the snapshot provider available during feed interruption. ADS-B Exchange also documents a region-filtered outbound gRPC stream with a client ID and subscription ID. The study used archived positions and did not connect to either stream. [readsb](https://github.com/wiedehopf/readsb/blob/dev/README.md) · [ADS-B Exchange streaming](https://streaming-docs.adsbexchange.com/)
* **Async polling and callbacks.** An asynchronous HTTP call still returns a snapshot when requested. The current public point interfaces for adsb.fi, adsb.lol and Airplanes.live document HTTP queries. FlyItalyADSB lists outbound webhooks for specified events such as emergencies, notable aircraft, and takeoffs or landings for watched aircraft. Those events are different from an arbitrary aircraft crossing a personal radius. An inbound webhook would also require a reachable endpoint. [adsb.fi](https://github.com/adsbfi/opendata) · [adsb.lol](https://www.adsb.lol/docs/open-data/api) · [Airplanes.live](https://airplanes.live/api-docs/) · [FlyItalyADSB alerts](https://flyitalyadsb.com/data/api/docs/alerts/)
* **Recent history.** FlyItalyADSB documents a per-aircraft track with a `since` parameter and live updates, including on its free plan. A follow-up after a plausible just-missed pass costs another request and requires that the aircraft was identified. The site's regional overflight search needs a paid plan and documents roughly ten minutes of delay, which suits history reconciliation. The regional batch used in the replay represents a capability to look for in a feed. The study used no credentials, paid requests or subscriptions. [FlyItalyADSB history and overflights](https://flyitalyadsb.com/data/api/docs/history/)

The sampled improvements favor an optional live feed for timely close passes. A timestamped recent-history buffer is the best tested way to recover passes without changing the number of polling requests. Additional latest-position heuristics trade more requests for mixed close-pass recall. Alternation is most relevant as a provider outage fallback.

## Reproduce

Fetch the normalized traces and accompanying opening files using [the archive instructions](REPLAY.md) and [the opening snapshot instructions](KLAHANIE.md). Then run from the engine directory.

```powershell
$samples = '../.build-tools/april-final.jsonl','../.build-tools/may-final.jsonl','../.build-tools/june-final.jsonl'
go run ./cmd/replay -study budget @samples
```

The [per-window CSV](polling-budget.csv) includes request attempts, response entries, hits, duplicates, unmatched alerts and per-window median latency from the first qualifying position to simulated delivery. The Go race suite, replay tests and static analysis passed. For the April trace, the pre-existing normal and outage replay commands produced byte-identical output before and after the study changes.
