# Flight data and attribution

## What Overhead can establish

The worker identifies an aircraft by its transponder address and checks fresh telemetry against the configured area and altitude. Callsign lookup can describe an operator or a usual route. A callsign can serve several legs on the same day. QXE2117, QX2471 and QX2227 are regression cases for suppressing the three reported incorrect routes. The actual itineraries for those sightings remain unknown.

The normal alert gives the observed callsign when available. A matching ADSBDB ICAO callsign can add an explicitly labeled operator/flight-number reference. An aircraft database registration that conflicts with the observation disqualifies that database model. Expanded history can show a labeled callsign reference. A live destination remains unavailable without evidence for the specific leg.

The worker can infer a departure at KSEA, KBFI, KRNT, KPAE, Auburn Municipal (S50, catalogue ID KS50), KBVS, KIAH and KHHR. A runway ground fix followed by liftoff, or an initial low, runway-aligned climb, must be corroborated by further movement and more than 100 ft of ascent within 90 seconds. Airborne starts require a climb rate of at least 300 ft/min, track within 7 degrees and a fix on or within 150 m beyond the departure end, within half the runway width plus 15 m laterally. Nearby level traffic and an observed inbound approach are insufficient. Tracks can still miss a touch-and-go or a hidden stop. Evidence expires after six hours, a gap over 90 seconds, a ground reset or contradictory observations. [OurAirports data](https://github.com/davidmegginson/ourairports-data) · [Data license](https://github.com/davidmegginson/ourairports-data/blob/main/LICENSE)

## Flight-instance sources reviewed in November 2026

| Source | Evidence and limitations | Access, cost and retention |
| --- | --- | --- |
| FlightAware AeroAPI | The opaque `fa_flight_id`, actual wheels-off/on times, registration, status and position can separate legs. A diversion can require a second record with the same departure. A codeshare or scheduled departure alone cannot identify the aircraft. | Personal usage is metered, with a published monthly allowance. Historical access depends on tier. No account was used. Check redistribution and persistent history rights before integration. [AeroAPI FAQ](https://www.flightaware.com/commercial/aeroapi/faq.rvt) · [Plans](https://www.flightaware.com/commercial/aeroapi/) |
| AirLabs | Live records support hex, registration, ICAO/IATA identifiers and update time. Schedule or flight-status records may supply actual departure information. Joining endpoints can introduce ambiguity on repeated flight numbers. Verify field availability and freshness on the selected tier. | AirLabs advertises 1,000 monthly queries after registration. Exact Seattle coverage, response completeness and rights to store itineraries were unverified. [Live flights](https://airlabs.co/docs/flights) · [Schedules](https://airlabs.co/docs/schedules) · [Free allowance](https://airlabs.co/OAG-Airline-Schedules-Database-API) |
| Flightradar24 | A flight summary and track can be linked by `fr24_id`. Match the airframe and observation timestamp, then distinguish filed destination from an actual landing. Some records become available after landing. | Explorer was listed at $9/month with 30,000 credits. Endpoint and result count affect cost. The published storage rules constrain persistent history. [Flight summary](https://fr24api.flightradar24.com/docs/endpoints/flight-summary) · [Credits](https://fr24api.flightradar24.com/docs/credit-overview) · [Storage](https://fr24api.flightradar24.com/docs/storage-rules) |
| FlyItalyADSB | Aircraft history includes observed endpoint evidence, timestamps and hex. The free history is assembled overnight. Fleet's current-day feed can distinguish airborne and landed legs. Its ETA airport can come from the usual callsign route. Seattle coverage was unmeasured. | Free tier lists 30 requests/minute, 300,000/month and seven days of history. A key is required. Dated private response caching has different implications from indefinite history storage. [Observed flights](https://flyitalyadsb.com/data/api/docs/endpoints/) · [Limits](https://flyitalyadsb.com/data/api/docs/limits-and-errors/) |
| OpenSky and public ADS-B archives | Observed tracks can corroborate takeoffs and landings when airport-area reception is adequate. The first airborne fix may already be far from its origin. The eventual landing airport is useful for retrospective validation. | Research datasets and sampling periods have source-specific terms and geographic gaps. Overhead can evaluate traces locally. [OpenSky scientific datasets](https://opensky-network.org/data/scientific) · [ADSB.lol archives](https://www.adsb.lol/docs/open-data/historical) · [ADS-B Exchange evaluation data](https://www.adsbexchange.com/data-products/sample-data/) |

## Matching and cache boundaries

From `engine`, `go run ./cmd/matchflight` reads a JSON object with `Observation` and `Candidates` on stdin. Its structs and tests describe the normalized input format. This offline evaluator exercises the decision separately from provider billing, terms and API adapters. No paid flight-instance endpoint is configured in the application.

An eligible record has a provider and instance ID, actual takeoff, explicit airborne status, a recent position consistent with the observation, identity evidence and matching operating callsign or explicitly supplied operating IATA number. A conflicting hex or registration vetoes a match. The evaluator rejects a marketing-number-only match, an inconsistent observed origin, multiple eligible instances and contradictory records for the chosen instance. A matched destination is the provider's **filed destination**. Rerun against observed landing evidence to measure diversions and eventual arrival separately.

Telemetry provider checks exercised personal keyless access at the public SEA airport coordinates. ADSB.lol and adsb.fi returned live snapshots. Airplanes.live returned HTTP 403 requesting project access. FlyItalyADSB's endpoint and key handling were tested against a local fixture. The project owner chose to continue without a flight-instance account. Consequently no live provider route accuracy, codeshare accuracy or cancellation performance percentage is established.

The existing 30-minute in-memory hex/callsign cache holds ADSBDB reference metadata. Flight-instance results must use a separate provider/instance ID and observation window, expire on stale status or contradictions, and obey source retention limits. Request additional metadata only for new encounters. The experimental history adapter defaults to off. Verify actual entitled responses and a zero-cost ceiling before enabling it by default.

## Historical track lookup experiment, December 2, 2026

FlyItalyADSB documents one aircraft's track per UTC date, with an optional exclusive `since` timestamp. A short query and a whole-day query each consume one request. Widening `since` on the same day returns previously requested points again. [Track format](https://flyitalyadsb.com/data/api/docs/history/) · [Request accounting](https://flyitalyadsb.com/data/api/docs/limits-and-errors/)

The offline comparison selected the first two-mile sighting of each aircraft per date from the [Klahanie](validation/KLAHANIE.md) and [Cerritos](validation/CERRITOS.md) cohorts. It fetched the 49 corresponding ADS-B Exchange daily sample tracks, including positions outside the regional replay areas. Every simulated lookup used only positions timestamped from UTC midnight through the sighting. The stopping signal was the most recent ground report. Airport identity, runway and continuity checks would still be necessary before reporting an inferred origin. A ground observation from a prior leg can survive a gap in the track. [Public sample archive](https://www.adsbexchange.com/data-products/sample-data/)

| Lookup policy | Klahanie sightings with a ground fix / 32 | Cerritos / 17 | Requests | Track points returned |
| --- | ---: | ---: | ---: | ---: |
| Fixed last two hours | 27 | 10 | 49 | 25,168 |
| Current UTC day | 29 | 14 | 49 | 98,526 |
| Last 30 minutes, then current UTC day if needed | 29 | 14 | 69 | 37,598 |
| Double from 30 minutes up to the current UTC day | 29 | 14 | 119 | 67,459 |
| Same doubling rule, starting at eight hours for common widebody types | 29 | 14 | 119 | 68,980 |

Counts model uncached calls per first sighting and include overlapping points. Point counts approximate payload size. The experiment measured neither live provider coverage nor compressed response sizes. The longest interval back to the last recorded ground point was 17.86 hours. This does not establish the duration of that flight. Only two aircraft in the sample matched the widebody rule. The comparison assumes the type was already available at zero additional request cost.

For a request-limited adapter, the current UTC date is a sensible first query. If the leg continues across midnight, request the preceding date under the encounter budget and check the join for continuity. A gap that could conceal a landing leaves the departure unresolved. Local scanning can stop when it finds the most recent supported takeoff on the current leg. Sampling individual historical timestamps by binary search could jump over a short stop between two airborne legs. The overnight extension requires separate multi-day validation. The original comparison used offline samples. Version 2.2.3 implements the date-based policy as an opt-in lookup.

With the normalized regional samples and opening snapshots already present, run `python validation/history_lookback.py --download` from the repository root to fetch the selected public evaluation traces. Subsequent runs of `python validation/history_lookback.py` use the local cache. Run `python -m unittest discover -s validation -p test_history_lookback.py` for the four window and request-accounting tests.

### Six sightings without an earlier ground report

For each unresolved sighting, the December 2 audit compared its standard daily trace with the corresponding public `hires-traces` file for the same aircraft and UTC date. Counting only positions between midnight and the first two-mile sighting yielded 64,521 high-resolution positions and zero explicit ground reports. All six first positions had positive vertical rates. The altitude column gives the recorded altitude, which can differ from height above terrain. [ADS-B Exchange archive formats](https://www.adsbexchange.com/data-products/sample-data/)

| Sighting area | 2025 UTC date | Type | First fix UTC | First altitude (ft) | First speed (kt) | Largest subsequent pre-sighting gap |
| --- | --- | --- | --- | ---: | ---: | ---: |
| Klahanie | May 1 | RV-12 | 17:48:46 | 50 | 75.0 | 3.0 s |
| Klahanie | May 1 | Cessna 182 | 15:12:48 | 0 | 73.6 | 36.0 min |
| Klahanie | June 1 | Piper PA-28 | 17:51:46 | 250 | 68.0 | 2.2 s |
| Cerritos | May 1 | Boeing 737-900 | 15:09:33 | 300 | 180.8 | 2.8 s |
| Cerritos | June 1 | Cessna 172 | 15:17:43 | 7,100 | 83.0 | 2 min 17 s |
| Cerritos | June 1 | Cessna 172 | 17:49:00 | 625 | 73.5 | 2.3 s |

Four tracks show a climb from their first fix and gaps of at most three seconds thereafter. The 7,100-ft track was already moving at its first report and lacks a preceding surface sequence. The Cessna 182's 36-minute gap sits between fixes at 100 and 200 ft and could conceal another landing and takeoff. Four aircraft had explicit ground reports later the same day, after the encounter. Those later reports cannot establish the departure. The two resolutions share a source and do not establish whether surface coverage, transmissions or upstream processing caused the omission.

### Which airports the six tracks support

We compared the initial climb and the Cessna 182's post-gap climb with open runway endpoints. Distances below are horizontal distances in a local tangent plane. We then matched the same aircraft and UTC date against ADS-B Exchange's archived operations, retaining only events timestamped before the sighting. The operations product also derives events from ADS-B trajectories. Agreement adds a second interpretation of the same underlying observations. The retrospective export does not establish when its classifications would have been available live. [Runway data](https://ourairports.com/data/) · [ADS-B Exchange operations and flight samples](https://www.adsbexchange.com/data-products/sample-data/)

| Sighting | Departure assessment | Evidence |
| --- | --- | --- |
| Klahanie RV-12 | Auburn Municipal (S50), strong inference | First fix 22 m from runway 35's centerline, aligned northbound. The aircraft climbed from 50 to 550 ft in 30 seconds. The provider reports an Auburn takeoff. |
| Klahanie Cessna 182 | Skagit Regional (KBVS), strong inference for the overhead leg | The provider reports an earlier departure from Pearson Field, a landing at Skagit at 18:53:49 UTC and a Skagit departure at 19:29:50 UTC. The track resumes 8 m from runway 29's centerline, aligned within 1°, and climbs. The Klahanie sighting is at 20:45 UTC. |
| Klahanie Piper PA-28 | Paine Field (KPAE), strong inference | First fix 2 m from runway 34L's centerline, aligned within 1°. The aircraft then climbed. The provider reports a Paine Field takeoff. |
| Cerritos Boeing 737-900 | Houston George Bush Intercontinental (KIAH), strong inference | First fix about 113 m beyond the departure end of runway 15R on its extended centerline. Track alignment was within 1°. The provider lists a takeoff on 15R. |
| Cerritos Cessna 172 first seen at 625 ft | Hawthorne Municipal (KHHR), provider-reported with weaker geometric support | First fix about 0.46 mi beyond the runway end, already turning. The heading differed by about 53° from the runway direction. The provider reports a Hawthorne takeoff. A later low approach near Long Beach adds uncertainty. The trace bottoms at 350 ft there and shows no surface report, and the operations file lists no intervening landing or takeoff. |
| Cerritos Cessna 172 first seen at 7,100 ft | Unresolved | Payson (KPAN) was the nearest mapped runway with endpoint coordinates, about 4.5 mi away. The aircraft was about 1,900 ft above that runway's listed elevation. No corresponding pre-sighting takeoff appears in the June operations file or identifying June arrival record for this aircraft. Proximity alone provides insufficient origin evidence. |


## Aircraft-specific lookup in 2.2.3

The Go worker uses one authenticated GET for the specific aircraft and sighting date. It may request the preceding UTC date if the latest segment reaches midnight without a ground or leg boundary. It ignores later fixes, requires agreement on aircraft address, position, time and callsign or registration, and reuses the live takeoff checks. A repeated timestamp cannot confirm a climb. After confirmation, sub-two-second updates allow two seconds of speed-dependent receiver jitter in addition to elapsed travel. A missing, contradictory, stale or oversized trace leaves the origin unavailable. The worker allows 1.5 seconds within the existing four-second batch deadline. This can delay a notification. [FlyItalyADSB track format](https://flyitalyadsb.com/data/api/docs/history/)

For prior UTC dates, the separate user-initiated check requires one observed flight bracketing the encounter, matching identity, and a ground or low-altitude departure close to the first observation. Approach-only, nearby, ambiguous and conflicting evidence is withheld. The provider-reported result can cover airports beyond the runway catalogue. The history update uses the encounter ID, preserves the delivery ledger and cannot restore a cleared flight. The nightly log can lag by a day. [Observed flights](https://flyitalyadsb.com/data/api/docs/endpoints/)

Each request reserves quota in the worker journal before transmission, including a second date. History uses at most 20 attempts per rolling minute and shares the 300,000 monthly counter and server cooldown with FlyItalyADSB polling. When selected for telemetry, the worker protects the remaining ten-second polling budget. Other applications using the key are outside these counters. Raw tracks stay in memory. Persisted data includes the encounter result, source, observed identifiers, matched leg timestamps for nightly reports, request accounting and the automatic attempt flag. A crash after reservation may forgo enrichment on retry. Source attribution for derived results is FlyItalyADSB (CC BY-SA 4.0). [Provider limits](https://flyitalyadsb.com/data/api/docs/limits-and-errors/)
