"""Reproduce the offline comparison using temporary Go source overlays."""

import csv
import json
import os
import subprocess
import sys
import tempfile
from collections import Counter, defaultdict
from pathlib import Path

STUDY = Path(__file__).resolve().parent
ENGINE = STUDY.parents[1] / "engine"
DATA = ENGINE.parent / ".build-tools"
GO = os.environ.get("OVERHEAD_GO", "go")

HEADING_CHECK = """
	for _, end := range []struct{ east, north, track, travel float64 }{
		{x, y, *prev.Aircraft.Track, *prev.Aircraft.Speed*elapsed*milesPerNM/3600},
		{u, v, *a.Track+180, *a.Speed*elapsed*milesPerNM/3600},
	} {
		sin, cos := math.Sincos(end.track * math.Pi / 180)
		dist := min(end.travel, max(0, -(end.east*sin + end.north*cos)))
		if math.Hypot(end.east+dist*sin, end.north+dist*cos) > c.Radius {
			return empty, false
		}
	}
"""
ALT_LINE = "alt := *p.Alt + f*(*q.Alt-*p.Alt)"
CANDIDATES = {
    "baseline": None,
    "span": ("core.go", "now.Sub(p.FirstMiss)", "p.LastExitObservation.Sub(p.FirstMiss)"),
    "margin": ("core.go", "<= c.Radius && string(a.Baro)", "<= c.Radius*1.1 && string(a.Baro)"),
    "direct": None,
    "heading": ("smart.go", ALT_LINE, HEADING_CHECK + ALT_LINE),
}


def run(name, tmp):
    test = STUDY / "reentry_study_test.go"
    replacements = {str(ENGINE / "cmd/replay" / test.name): str(test)}
    edit = CANDIDATES[name]
    if edit:
        file, original, alternate = edit
        source = ENGINE / "internal/core" / file
        text = source.read_text(encoding="utf-8")
        if text.count(original) != 1:
            raise ValueError(f"{name}: expected a unique replacement in {source}")
        copy = tmp / f"{name}-{file}"
        copy.write_text(text.replace(original, alternate), encoding="utf-8")
        replacements[str(source)] = str(copy)
    overlay = tmp / f"{name}.json"
    overlay.write_text(json.dumps({"Replace": replacements}), encoding="utf-8")
    output = tmp / f"{name}.csv"
    env = dict(os.environ, REENTRY_OUT=str(output), REENTRY_DATA=str(DATA),
               REENTRY_DIRECT="1" if name == "direct" else "0")
    subprocess.run([GO, "test", "-vet=off", f"-overlay={overlay}", "-count=1",
                    "-run=^TestReentryStudy$", "./cmd/replay"], cwd=ENGINE, env=env,
                   stdout=sys.stderr, check=True)
    with output.open(newline="") as f:
        rows = {tuple(row[k] for k in ("area", "month", "radius", "seconds", "scenario")): row
                for row in csv.DictReader(f)}
    if len(rows) != 648:
        raise ValueError(f"{name}: incomplete replay")
    return rows


def compare(baseline, candidate):
    if baseline.keys() != candidate.keys():
        raise ValueError("unpaired replay cases")
    summary = defaultdict(Counter)
    for key, before in baseline.items():
        after = candidate[key]
        totals = summary[key[0], key[2]]
        totals["cases"] += 1
        for field in ("duplicates", "unmatched", "requests"):
            totals[field] += int(after[field]) - int(before[field])
        for field in ("matched", "inner", "returns"):
            a, b = set(before[field].split()), set(after[field].split())
            totals[field + "_lost"] += len(a - b)
            totals[field + "_gained"] += len(b - a)
    return summary


if __name__ == "__main__":
    fields = ["cases", "duplicates", "unmatched", "requests", "matched_lost", "matched_gained",
              "inner_lost", "inner_gained", "returns_lost", "returns_gained"]
    writer = csv.writer(sys.stdout, lineterminator="\n")
    writer.writerow(["variant", "area", "radius_mi", *fields])
    with tempfile.TemporaryDirectory(dir=DATA) as directory:
        tmp = Path(directory)
        baseline = run("baseline", tmp)
        for name in ("span", "margin", "direct", "heading"):
            for key, counts in compare(baseline, run(name, tmp)).items():
                writer.writerow([name, *key, *(counts[k] for k in fields)])
