"""Linux profile and the desktop worker's UTF-8 settings/history contracts."""
from collections import deque
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time
import uuid


APP_ID = "io.github.jziyangli.Overhead"
PROVIDERS = ("adsb.lol", "adsb.fi", "flyitalyadsb.com", "airplanes.live")
SECRET_FIELDS = ("EncryptedAPIKey", "EncryptedHistoryKey")


def config_home():
    path = Path(os.environ.get("XDG_CONFIG_HOME", ""))
    return path if path.is_absolute() else Path.home() / ".config"


def atomic_write(path, data):
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    fd, name = tempfile.mkstemp(dir=path.parent)
    tmp = Path(name)
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(data)
            f.flush()
            os.fsync(f.fileno())
        os.replace(tmp, path)
        directory = os.open(path.parent, os.O_DIRECTORY)
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        tmp.unlink(missing_ok=True)


def save(path, value):
    atomic_write(path, json.dumps(value, ensure_ascii=False, allow_nan=False).encode("utf-8"))


def load(path, missing):
    try:
        with path.open(encoding="utf-8") as f:
            return json.load(f)
    except FileNotFoundError:
        return missing


def settings(worker, path):
    raw = subprocess.check_output([worker, "--defaults"], timeout=5)
    defaults = dict(json.loads(raw), Notifications=True, Theme="System", Startup=False)
    stored = load(path, {})
    if not isinstance(stored, dict):
        raise ValueError("Invalid saved settings.")
    for field in defaults:
        if field in stored and stored[field] is None:
            if field not in SECRET_FIELDS:
                raise ValueError("Missing saved setting: " + field)
            stored[field] = ""
    value = defaults | stored
    check_settings(worker, value)
    return value


def check_settings(worker, cfg):
    if cfg.get("APIKey") or cfg.get("HistoryKey"):
        raise ValueError("Plaintext credentials are not supported. Move the file aside and use the keyring.")
    for field in SECRET_FIELDS:
        ref = cfg.get(field)
        if ref and not (isinstance(ref, str) and re.fullmatch("secret-service:[0-9a-f]{32}", ref)):
            raise ValueError("Invalid Linux credential reference.")
    if cfg.get("Theme") not in ("System", "Light", "Dark") or type(cfg.get("Notifications")) is not bool:
        raise ValueError("Invalid desktop preferences.")
    result = subprocess.run([worker, "--check-settings"], input=json.dumps(cfg, allow_nan=False),
                            text=True, encoding="utf-8", stderr=subprocess.PIPE, timeout=5)
    if result.returncode:
        raise ValueError(result.stderr.strip() or "Invalid monitoring settings.")


def secret(action, ref, provider, key=None):
    args = ["secret-tool", action]
    if action == "store":
        args += ["--label=Overhead provider credential"]
    result = subprocess.run(args + ["application", "Overhead", "provider", provider, "credential", ref], input=key or "",
                            encoding="utf-8", stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL, timeout=30)
    if result.returncode:
        raise OSError("Could not " + action + " credential. Check that the desktop keyring is unlocked.")


def save_settings(worker, path, old, changes, keys):
    """Blank drafts retain references; None explicitly forgets a credential."""
    updated = old | changes
    new_keys = {}
    for field, key in keys.items():
        if key is None:
            updated[field] = ""
        elif key:
            if len(key.encode("utf-8")) > 8192:
                raise ValueError("Provider key is too long.")
            updated[field] = "secret-service:" + uuid.uuid4().hex
            provider = updated["Provider"] if field == "EncryptedAPIKey" else "flyitalyadsb.com"
            new_keys[updated[field]] = (provider, key)
    check_settings(worker, updated)
    created = []
    try:
        for ref, (provider, key) in new_keys.items():
            secret("store", ref, provider, key)
            created.append((ref, provider))
        save(path, updated)
    except (OSError, ValueError, subprocess.SubprocessError):
        # If rename succeeded but the directory flush failed, its references are live.
        if load(path, {}) != updated:
            for ref, provider in created:
                secret("clear", ref, provider)
        raise
    warning = ""
    for field in SECRET_FIELDS:
        if old.get(field) and old[field] != updated.get(field):
            try:
                provider = old["Provider"] if field == "EncryptedAPIKey" else "flyitalyadsb.com"
                secret("clear", old[field], provider)
            except (OSError, subprocess.SubprocessError):
                warning = "Settings saved, but an unused Overhead credential remains in your desktop keyring."
    return updated, warning


def timestamp(text):
    if not isinstance(text, str):
        raise ValueError("Missing encounter time.")
    t = datetime.fromisoformat(text.replace("Z", "+00:00"))
    if t.tzinfo is None:
        raise ValueError("Encounter time has no time zone.")
    return t


def check_flight(f):
    if not isinstance(f, dict) or not all(isinstance(f.get(k), str) for k in
            ("EncounterId", "Title", "Route", "Aircraft", "Position", "Full")) or not f["EncounterId"] or not f["Title"]:
        raise ValueError("Invalid flight record.")
    timestamp(f.get("Time"))
    if any(f.get(k) is not None and not isinstance(f[k], str)
           for k in ("Callsign", "Registration", "AircraftId", "InferredOrigin")):
        raise ValueError("Invalid flight identity.")


class History:
    def __init__(self, path):
        self.path = path
        data = load(path, {"Flights": [], "Delivered": []})
        if not isinstance(data, dict) or not isinstance(data.get("Flights"), list) or not isinstance(
                data.get("Delivered"), list) or not all(isinstance(i, str) and i for i in data["Delivered"]):
            raise ValueError("Invalid flight history or delivery ledger.")
        for f in data["Flights"]:
            check_flight(f)
        ids = set(data["Delivered"])
        visible = {f["EncounterId"] for f in data["Flights"]}
        if (len(data["Flights"]) > 200 or len(ids) > 10000 or len(ids) != len(data["Delivered"])
                or len(visible) != len(data["Flights"]) or not visible <= ids):
            raise ValueError("Flight history and delivery ledger do not match.")
        self.flights, self.ids = data["Flights"], data["Delivered"]

    def commit(self, flights, ids):
        save(self.path, {"Flights": flights, "Delivered": ids})
        self.flights, self.ids = flights, ids

    def record(self, f):
        check_flight(f)
        if f["EncounterId"] in self.ids:
            return False
        self.commit((self.flights + [f])[-200:], (self.ids + [f["EncounterId"]])[-10000:])
        return True

    def clear(self):
        self.commit([], self.ids)

    def update_departure(self, reply):
        for i, f in enumerate(self.flights):
            if f["EncounterId"] == reply["EncounterId"] and not f.get("ReportedOrigin") and reply.get("ReportedOrigin"):
                updated = f | {"ReportedOrigin": reply["ReportedOrigin"]}
                if not departure(updated):
                    raise ValueError("Departure evidence does not match the saved encounter.")
                self.commit(self.flights[:i] + [updated] + self.flights[i+1:], self.ids)
                return


def airport(value):
    if isinstance(value, str) and re.fullmatch(r"[a-zA-Z0-9]{3,5}", value) and re.search("[a-zA-Z]", value):
        if value.upper() not in ("ZZZZ", "UNK", "XXX"):
            return value.upper()
    return None


def departure(f):
    inferred = airport(f.get("InferredOrigin"))
    report = f.get("ReportedOrigin")
    if report is not None:
        if not isinstance(report, dict):
            return None
        code = airport(report.get("Airport"))
        try:
            matched = timestamp(report.get("FirstSeen")) < timestamp(f["Time"]) < timestamp(report.get("LastSeen"))
        except ValueError:
            return None
        if matched and code and (not inferred or code == inferred):
            return "Provider-reported departure: " + code
        return None
    return "Inferred departure: " + inferred if inferred else None


def lookup_request(f, now):
    age = (now.astimezone(timezone.utc).date() - timestamp(f["Time"]).astimezone(timezone.utc).date()).days
    if (1 <= age <= 7 and not f.get("ReportedOrigin") and (f.get("Callsign") or f.get("Registration"))
            and re.fullmatch("[0-9a-fA-F]{6}", f.get("AircraftId") or "")):
        return {k: f.get(k, "") for k in ("EncounterId", "AircraftId", "Callsign", "Registration", "Time")}
    return None


class Alerts:
    def __init__(self):
        self.banners = deque()
        self.inactive = set()
        self.resumed = None

    def session(self, reason, inactive, now):
        if inactive:
            self.inactive.add(reason)
        else:
            self.inactive.discard(reason)
            self.resumed = now

    def lifetime(self, detected, now, ticks=None):
        ticks = time.monotonic() if ticks is None else ticks
        if self.resumed and now < self.resumed:
            self.resumed = None
        age = (now - timestamp(detected)).total_seconds()
        if self.inactive or (self.resumed and timestamp(detected) < self.resumed) or not -30 <= age < 60:
            return None
        while self.banners and ticks - self.banners[0] >= 15:
            self.banners.popleft()
        quiet = len(self.banners) >= 3
        if not quiet:
            self.banners.append(ticks)
        return max(1, int(60 - max(0, age))), quiet