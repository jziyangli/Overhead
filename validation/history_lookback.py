"""Compare same-day track requests using public archived flight observations."""

import argparse
from bisect import bisect_right
from collections import Counter
import datetime as dt
import json
import math
from pathlib import Path

from fetch_replay import fetch


def encounters(paths, lat, lon):
    first = {}
    for path in paths:
        with path.open(encoding="utf-8") as stream:
            for line in stream:
                row = json.loads(line)
                aircraft = row["hex"]
                altitude = row.get("alt_baro", row.get("alt_geom"))
                if aircraft in first or not isinstance(altitude, (float, int)) or not 0 <= altitude <= 40000:
                    continue
                radians = math.radians
                h = (math.sin(radians(row["lat"] - lat) / 2) ** 2 + math.cos(radians(lat))
                     * math.cos(radians(row["lat"])) * math.sin(radians(row["lon"] - lon) / 2) ** 2)
                if 2 * 3958.7613 * math.asin(math.sqrt(h)) <= 2:
                    first[aircraft] = row
    return first


def track_for(cache, day, aircraft, download, high_resolution=False):
    prefix = "ground-hires-" if high_resolution else ""
    path = cache / f"{prefix}{day}-{aircraft}.json"
    if path.exists():
        raw = json.loads(path.read_bytes())
    elif download:
        date_path = day.strftime("%Y/%m/%d")
        collection = "hires-traces" if high_resolution else "traces"
        raw = fetch(f"https://samples.adsbexchange.com/{collection}/{date_path}/{aircraft[-2:]}/trace_full_{aircraft}.json")
        if raw["icao"].lower() != aircraft:
            raise ValueError("Wrong aircraft in downloaded trace")
        pending = path.with_suffix(".tmp")
        pending.write_text(json.dumps(raw, separators=(",", ":")), encoding="utf-8")
        pending.replace(path)
    else:
        raise FileNotFoundError("Missing cached trace. Use --download for the public sample archive.")
    if raw["icao"].lower() != aircraft:
        raise ValueError("Wrong aircraft in cached trace")
    return raw


def measure(points, at, day_start, windows):
    # Every query returns the suffix up to the encounter, including overlapping fixes.
    times = [ts for ts, ground in points]
    latest_ground = next((ts for ts, ground in reversed(points) if ground), None)
    requests = rows = 0
    for seconds in windows:
        start = max(day_start, at - seconds)
        requests += 1
        # A full-day request omits since. A bounded request uses exclusive since.
        rows += len(times) if start == day_start else len(times) - bisect_right(times, start)
        if latest_ground is not None and (start == day_start or latest_ground > start):
            return Counter(requests=requests, rows=rows, found=1)
        if start == day_start:
            break
    return Counter(requests=requests, rows=rows, found=0)


def study(root, download, departure_cases=False):
    cache = root / "lookback-traces"
    cache.mkdir(exist_ok=True)
    results = {}
    cases = []
    for site, lat, lon in (("Klahanie", 47.576470, -122.006670), ("Cerritos", 33.8787, -118.0498)):
        for month, name in enumerate(("april", "may", "june"), 4):
            day = dt.date(2025, month, 1)
            directory = root if site == "Klahanie" else root / "cerritos"
            trace = f"{name}-final.jsonl" if site == "Klahanie" else f"{day}.jsonl"
            paths = (directory / f"{day}-opening.jsonl", directory / trace)
            midnight = dt.datetime.combine(day, dt.time(), dt.timezone.utc).timestamp()
            for aircraft, sighting in encounters(paths, lat, lon).items():
                at = sighting["ms"] / 1000
                raw = track_for(cache, day, aircraft, download)
                points = []
                for point in raw["trace"]:
                    timestamp = raw["timestamp"] + point[0]
                    if midnight <= timestamp <= at:
                        points.append((timestamp, point[3] == "ground"))
                points.sort()
                equipment = raw.get("t") or ""
                if departure_cases and not any(ground for _, ground in points):
                    track_for(root, day, aircraft, download, high_resolution=True)
                    cases.append(dict(date=str(day), aircraft=sighting, equipment=equipment))
                widebody = equipment == "A310" or equipment.startswith(
                    ("A30", "A33", "A34", "A35", "A38", "B74", "B76", "B77", "B78"))
                windows = (1800, 3600, 7200, 14400, 28800, 57600, 86400)
                for mode, schedule in (("two_hours", (7200,)), ("day", (86400,)),
                                       ("short_then_day", (1800, 86400)),
                                       ("doubling", windows), ("type_hint", windows[4:] if widebody else windows)):
                    tally = results.setdefault((site, mode), Counter())
                    tally.update(measure(points, at, midnight, schedule))
                    tally.update(cases=1, widebody=int(widebody))
    if departure_cases:
        (root / "departure-cases.json").write_text(json.dumps(cases), encoding="utf-8")
    print("site policy sightings widebodies ground_candidates simulated_requests returned_points")
    for (site, mode), r in results.items():
        print(site, mode, r["cases"], r["widebody"], r["found"], r["requests"], r["rows"])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--data", type=Path, default=Path(".build-tools"))
    parser.add_argument("--download", action="store_true", help="fetch missing public evaluation traces")
    parser.add_argument("--departure-cases", action="store_true", help="write the no-ground cohort for the offline Go replay")
    args = parser.parse_args()
    study(args.data, args.download, args.departure_cases)
