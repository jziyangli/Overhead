# Re-entry and estimated-crossing comparison

On December 2, 2026, four candidate rules were replayed against the detector at commit `e01d156`. We retained the existing detector. The changes that reduced repeats or unsupported estimates also suppressed encounters with archived in-radius observations.

## Paired results

Counts below are differences summed over repeated scenarios. A lost match means the candidate missed a specific archive encounter the baseline detected under exactly the same request schedule. An inner encounter came within one-quarter of the alert radius. A return is a later reference encounter for the same aircraft. The archive separates visits at a gap of at least five minutes between qualifying positions. That gap alone cannot prove where an aircraft was throughout the interval.

| Candidate | Cerritos Park East | Klahanie Park |
| --- | --- | --- |
| Require two outside fixes spanning the entire re-entry interval | At 5 miles, prevented 30 of 43 repeats and lost 126 matched return visits, including 10 inner matches. At 2 miles, lost 20 return matches. | Lost one return match at 5 miles. |
| Count outside fixes only beyond a 10% margin | At 5 miles, prevented 27 of 43 repeats and lost 35 return matches, including two inner matches. At 2 miles, lost two return matches. | Lost two return matches at 5 miles. |
| Require a direct observation for half-mile alerts | Removed all 12 archive-unmatched estimates and lost two inner matches, both for the same underlying encounter. | Lost six matches across two underlying encounters. |
| Require both endpoint ground tracks to support an interpolated crossing | No change in tested match counts, repeats or unmatched estimates. | No change in those counts. |

The five-mile Cerritos return losses under the full-interval and margin rules represented 11 and seven distinct encounters, respectively. Every candidate used the same request count as the baseline in every scenario. The comparison found no two-mile duplicate to prevent at either site. The heading experiment projected from the first fix along its ground track and backwards from the second along its reciprocal track. Each segment was bounded by the elapsed time and that endpoint's reported speed. These checks were additional conditions on an already eligible retrospective estimate.

## Sample and reproduction

The study used April 1, May 1 and June 1, 2025, for six hours per date at each park. Each of the 648 scenarios per variant used the production scheduler, budget and chronological detector. Radii were 0.5, 1, 2 and 5 miles. Target intervals were 15, 90 and 180 seconds. Each had one ordinary start and four shifted starts, each shift repeated with a five-minute outage. The archive contains the regional opening cohort. The 3,240 runs reuse that traffic and measure simulated engine behavior. They do not measure live feed coverage or Windows banner timing.

Use the existing [Seattle-area traces](../REPLAY.md), [Seattle opening snapshots](../KLAHANIE.md) and [Cerritos traces and opening snapshots](../CERRITOS.md). With those files under the documented `.build-tools` paths and Go on PATH, run from the repository root.

```powershell
python validation/encounter-study/compare.py
```

The script builds temporary Go overlays and compares encounter identities before aggregating. The `duplicates`, `unmatched` and `requests` columns give candidate minus baseline. Lost and gained columns count the corresponding identities per scenario. An alternate Go executable can be selected with `OVERHEAD_GO`. [Paired results by radius and site](results.csv)

The separate [regional history experiment](../POLLING-BUDGET.md) found substantial gains when the simulator supplied recent positions between polls. A production input adapter still needs a usable source with measured local coverage, latency and permitted access.
