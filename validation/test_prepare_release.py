import unittest

from prepare_release import next_version


class VersionTests(unittest.TestCase):
    def test_increments(self):
        for bump, expected in [("patch", "1.9.10"), ("minor", "1.10.0"), ("major", "2.0.0")]:
            self.assertEqual(expected, next_version("1.9.9", "1.9.9", bump))
            self.assertEqual(expected, next_version("1.9.9", expected, bump))

    def test_rejects_conflicts_and_overflow(self):
        for stable, current, bump in [("1.0.0", "1.2.0", "patch"), ("1.0.0", "0.9.0", "patch"),
                                      ("1.0.0", "1.0.0", "other"), ("255.0.0", "255.0.0", "major"),
                                      ("1.0.65534", "1.0.65534", "patch"), ("1.0", "1.0", "minor")]:
            with self.assertRaises(ValueError):
                next_version(stable, current, bump)


if __name__ == "__main__":
    unittest.main()
