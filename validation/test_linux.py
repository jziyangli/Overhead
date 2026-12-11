"""Offline tests of the Linux adapter; no session bus or provider access needed."""
from datetime import datetime, timedelta, timezone
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "linux"))
from state import Alerts, History, departure, lookup_request, save_settings
from desktop import census


AT = datetime(2026, 5, 14, 23, 58, tzinfo=timezone.utc)
FLIGHT = dict(EncounterId="abc123:fixture", AircraftId="abc123", Callsign="TEST123", Time=AT.isoformat(),
              Title="Fixture", Route="Route unavailable", Aircraft="Test plane", Position="1.0 mi", Full="")


class LinuxStateTests(unittest.TestCase):
    def test_explicit_census_lookup_filters_invalid_and_duplicate_matches(self):
        candidate = {"matchedAddress": "Fixture", "coordinates": {"x": -180, "y": 90}}
        data = {"result": {"addressMatches": [None, candidate, candidate,
                candidate | {"coordinates": {"x": 1, "y": False}}, candidate | {"coordinates": {"x": 181, "y": 0}}]}}
        with patch("desktop.urlopen", return_value=io.BytesIO(json.dumps(data).encode())) as lookup:
            with self.assertRaises(ValueError):
                census("x")
            lookup.assert_not_called()
            self.assertEqual(census("synthetic address"), [("Fixture", 90, -180)])
        with patch("desktop.urlopen", side_effect=OSError("private URL")):
            with self.assertRaisesRegex(ValueError, "Census lookup failed") as err:
                census("synthetic address")
            self.assertNotIn("private URL", str(err.exception))

    def test_delivery_survives_clear_and_crash(self):
        with tempfile.TemporaryDirectory() as t:
            path = Path(t) / "history-v3.json"
            h = History(path)
            with patch("state.os.replace", side_effect=OSError("disk full")):
                with self.assertRaises(OSError):
                    h.record(FLIGHT)
            self.assertEqual(h.ids, [])
            self.assertTrue(h.record(FLIGHT))
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            self.assertEqual(History(path).flights, [FLIGHT])
            h.clear()
            self.assertFalse(History(path).record(FLIGHT))
            path.write_text('{"Flights": null}')
            with self.assertRaises(ValueError):
                History(path)
            self.assertEqual(path.read_text(), '{"Flights": null}')

    def test_leg_boundaries_and_conflict(self):
        report = {"Airport": "SEA", "FirstSeen": (AT-timedelta(hours=1)).isoformat(),
                  "LastSeen": (AT+timedelta(hours=1)).isoformat()}
        f = FLIGHT | {"ReportedOrigin": report}
        self.assertIn("Provider-reported", departure(f))
        self.assertIsNone(departure(f | {"InferredOrigin": "PDX"}))
        self.assertIsNone(departure(f | {"Time": report["LastSeen"]}))
        self.assertIsNone(lookup_request(FLIGHT, AT))
        self.assertEqual(lookup_request(FLIGHT, AT+timedelta(minutes=3))["EncounterId"], FLIGHT["EncounterId"])
        self.assertIsNone(lookup_request(f, AT+timedelta(days=1)))
        self.assertIsNone(lookup_request(FLIGHT, AT+timedelta(days=8)))

    def test_alert_expiry_burst_lock_and_resume(self):
        a = Alerts()
        self.assertIsNone(a.lifetime(AT.isoformat(), AT + timedelta(seconds=60)))
        self.assertIsNone(a.lifetime(AT.isoformat(), AT - timedelta(seconds=31)))
        self.assertEqual([a.lifetime(AT.isoformat(), AT, i) for i in (0, 1, 2, 3, 15)],
                         [(60, False)] * 3 + [(60, True), (60, False)])
        a.session("sleep", True, AT)
        a.session("lock", True, AT)
        a.session("sleep", False, AT)
        self.assertIsNone(a.lifetime(AT.isoformat(), AT))
        a.session("lock", False, AT+timedelta(seconds=5))
        self.assertIsNone(a.lifetime(AT.isoformat(), AT+timedelta(seconds=6)))
        self.assertIsNotNone(a.lifetime(AT.isoformat(), AT-timedelta(seconds=1)))

    def test_failed_key_rotation_preserves_old_reference(self):
        with tempfile.TemporaryDirectory() as t:
            path = Path(t) / "settings.json"
            old = {"Provider": "adsb.lol", "EncryptedAPIKey": "secret-service:"+"a"*32}
            path.write_text(json.dumps(old))
            with patch("state.check_settings"), patch("state.secret") as keyring, patch(
                    "state.save", side_effect=OSError("disk full")), self.assertRaises(OSError):
                save_settings(None, path, old, {}, {"EncryptedAPIKey": "synthetic"})
            created = keyring.call_args_list[0].args[1]
            self.assertNotEqual(created, old["EncryptedAPIKey"])
            self.assertEqual(keyring.call_args_list[1].args, ("clear", created, "adsb.lol"))
            self.assertEqual(json.loads(path.read_text()), old)


if __name__ == "__main__":
    unittest.main()
