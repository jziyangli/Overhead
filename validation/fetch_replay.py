"""Fetch an evaluation cohort from ADS-B Exchange first-of-month samples.

Usage: python validation/fetch_replay.py 2025-04-01 .build-tools/april.jsonl
Only the local evaluation directory contains aircraft observations.
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
import datetime as dt
import gzip
import hashlib
import json
from pathlib import Path
import re
import subprocess


def fetch(url):
    data = subprocess.check_output(["curl", "--fail", "--silent", "--show-error",
                                    "--max-time", "45", "--max-filesize", "12000000", url])
    if data.startswith(b"\x1f\x8b"):
        data = gzip.decompress(data)
    return json.loads(data)


SEATTLE_BOUNDS = (46.2, 49.1, -124.3, -119.8)


def main(day, output, opening_only=False, local_snapshot=None, bounds=SEATTLE_BOUNDS, workers=1):
    if day.day != 1:
        raise ValueError("Public evaluation data is available on the first of the month")
    prefix = day.strftime("%Y/%m/%d")
    start = int(dt.datetime.combine(day, dt.time(18), dt.timezone.utc).timestamp())
    end = start + 6 * 3600
    base = "https://samples.adsbexchange.com"
    if local_snapshot:
        raw = local_snapshot.read_bytes()
        frame = json.loads(gzip.decompress(raw) if raw.startswith(b"\x1f\x8b") else raw)
    else:
        frame = fetch(f"{base}/readsb-hist/{prefix}/180000Z.json.gz")
    if abs(frame["now"] - start) > 5:
        raise ValueError("Unexpected cohort snapshot time")
    south, north, west, east = bounds

    def local(lat, lon):
        return south <= lat <= north and west <= lon <= east

    ids = sorted({a["hex"] for a in frame["aircraft"]
                  if re.fullmatch("[0-9a-f]{6}", a["hex"]) and a.get("seen_pos", 999) <= 30
                  and local(a.get("lat", 0), a.get("lon", 0))})
    rows = []
    if opening_only:
        if frame["now"] > start:
            raise ValueError("Opening frame had not arrived at replay start")
        selected = set(ids)
        for a in frame["aircraft"]:
            age = a.get("seen_pos", 999)
            age_at_start = age + start - frame["now"]
            if (a["hex"] not in selected or not 0 <= age_at_start <= 30
                    or not local(a.get("lat", 0), a.get("lon", 0))):
                continue
            fields = ("hex", "lat", "lon", "flight", "gs", "track", "alt_baro", "alt_geom")
            row = {key: a[key] for key in fields if key in a}
            row["ms"] = round((frame["now"] - age) * 1000)
            rows.append(row)
    def aircraft_rows(aircraft):
        trace = fetch(f"{base}/traces/{prefix}/{aircraft[-2:]}/trace_full_{aircraft}.json")
        if trace["icao"].lower() != aircraft:
            raise ValueError("Unexpected trace identity")
        candidates = []
        callsign, previous_time = "", 0
        for offset, lat, lon, alt, speed, track, flags, vertical_rate, *extra in trace["trace"]:
            timestamp = trace["timestamp"] + offset
            if timestamp - previous_time > 90 or flags & 2:
                callsign = ""
            if extra and isinstance(extra[0], dict):
                callsign = (extra[0].get("flight") or "").strip()
            previous_time = timestamp
            if not start <= timestamp < end or not local(lat, lon):
                continue
            row = dict(ms=round(timestamp * 1000), hex=aircraft, lat=lat, lon=lon,
                       gs=speed, track=track, flight=callsign)
            row["alt_geom" if flags & 8 and isinstance(alt, (int, float)) else "alt_baro"] = alt
            candidates.append(row)
        return candidates

    if not opening_only:
        with ThreadPoolExecutor(max_workers=workers) as pool:
            for candidates in pool.map(aircraft_rows, ids):
                rows.extend(candidates)
    if not rows:
        raise ValueError("Empty cohort")
    rows.sort(key=lambda row: (row["ms"], row["hex"]))
    with output.open("wb") as stream:
        for row in rows:
            stream.write((json.dumps(row, separators=(",", ":"), allow_nan=False) + "\n").encode())
    print(day, len(ids), "aircraft,", len(rows), "observations, sha256", hashlib.sha256(output.read_bytes()).hexdigest())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("day", type=dt.date.fromisoformat)
    parser.add_argument("output", type=Path)
    parser.add_argument("--opening-only", action="store_true", help="extract the already available opening cohort fixes only")
    parser.add_argument("--local-snapshot", type=Path, help="reuse the original archived 18:00 UTC cohort snapshot")
    parser.add_argument("--bounds", type=float, nargs=4, metavar=("SOUTH", "NORTH", "WEST", "EAST"),
                        default=SEATTLE_BOUNDS, help="limit the opening cohort and trace points to this box")
    parser.add_argument("--workers", type=int, choices=range(1, 5), default=1, help="concurrent aircraft trace downloads")
    args = parser.parse_args()
    south, north, west, east = args.bounds
    if not (-90 <= south < north <= 90 and -180 <= west < east <= 180):
        parser.error("--bounds requires geographic bounds in ascending order")
    main(args.day, args.output, args.opening_only, args.local_snapshot, args.bounds, args.workers)
