import unittest
from collections import Counter

from history_lookback import measure


class LookbackTests(unittest.TestCase):
    def test_same_day_includes_midnight_and_stops_at_day_boundary(self):
        result = measure([(0, True), (100, False)], 100, 0, (120, 240))
        self.assertEqual(result, Counter(requests=1, rows=2, found=1))

    def test_expanding_suffix_counts_overlapping_points(self):
        points = [(80, True), (90, False), (99, False)]
        result = measure(points, 100, 0, (10, 20, 40, 80))
        self.assertEqual(result, Counter(requests=3, rows=6, found=1))

    def test_stop_at_recent_ground_without_reaching_prior_leg(self):
        points = [(10, True), (95, True), (100, False)]
        result = measure(points, 100, 0, (10, 20, 40))
        self.assertEqual(result, Counter(requests=1, rows=2, found=1))

    def test_missing_ground_stays_unresolved(self):
        result = measure([(100, False)], 100, 0, (10, 20, 120, 240))
        self.assertEqual(result, Counter(requests=3, rows=3, found=0))
