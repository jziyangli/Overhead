"""Freedesktop integration. Neither location source runs until explicitly requested."""
import json
import math
from pathlib import Path
import subprocess
import sys
import threading
from urllib.parse import urlencode
from urllib.request import urlopen

import gi
from gi.repository import Gio, GLib

from state import APP_ID, atomic_write, config_home


def background(job, done):
    def run():
        try:
            result = job()
        except (OSError, ValueError, subprocess.SubprocessError) as err:
            GLib.idle_add(done, None, str(err))
        else:
            GLib.idle_add(done, result, "")
    threading.Thread(target=run, daemon=True).start()


def census(address):
    if not 5 <= len(address.strip()) <= 300:
        raise ValueError("Enter a full U.S. street address, city and state or ZIP code.")
    query = urlencode({"benchmark": "Public_AR_Current", "format": "json", "address": address.strip()})
    try:
        with urlopen("https://geocoding.geo.census.gov/geocoder/locations/onelineaddress?" + query, timeout=20) as r:
            data = r.read(2 * 1024 * 1024 + 1)
        if len(data) > 2 * 1024 * 1024:
            raise ValueError("Response too large.")
        matches = json.loads(data)["result"]["addressMatches"]
        if not isinstance(matches, list):
            raise ValueError("Invalid address results.")
        rows = []
        for m in matches:
            if not isinstance(m, dict) or not isinstance(m.get("coordinates"), dict):
                continue
            coords, name = m["coordinates"], m.get("matchedAddress")
            lat, lon = coords.get("y"), coords.get("x")
            if (isinstance(name, str) and name.strip() and type(lat) in (float, int) and type(lon) in (float, int)
                    and -90 <= lat <= 90 and -180 <= lon <= 180 and (name, lat, lon) not in rows):
                rows.append((name, lat, lon))
                if len(rows) == 10:
                    break
        return rows
    except (OSError, ValueError, KeyError, TypeError) as err:
        raise ValueError("Census lookup failed. Check the connection or enter coordinates manually.") from err


def device_location(done):
    try:
        gi.require_version("Geoclue", "2.0")
        from gi.repository import Geoclue
    except (ValueError, ImportError):
        done(None, "GeoClue is not installed. Use a U.S. address or manual coordinates.")
        return
    cancel = Gio.Cancellable()
    def expired():
        cancel.cancel()
        return False
    timer = GLib.timeout_add_seconds(25, expired)

    def located(_, res):
        if not cancel.is_cancelled():
            GLib.source_remove(timer)
        try:
            simple = Geoclue.Simple.new_finish(res)
            point = simple.get_location()
            if point is None:
                raise ValueError("No location fix.")
            lat, lon = point.get_latitude(), point.get_longitude()
            if client := simple.get_client():
                client.call_stop(None, None)
            if not (math.isfinite(lat) and math.isfinite(lon) and -90 <= lat <= 90 and -180 <= lon <= 180):
                raise ValueError("Invalid coordinates.")
        except (GLib.Error, ValueError):
            done(None, "Device location unavailable. Check desktop location permissions, or use another method.")
        else:
            done(("Device location", lat, lon), "")
    Geoclue.Simple.new(APP_ID, Geoclue.AccuracyLevel.EXACT, cancel, located)


def autostart_path():
    return config_home() / "autostart" / (APP_ID + ".desktop")


def autostart_enabled():
    path = autostart_path()
    if not path.exists():
        return False
    entry = GLib.KeyFile()
    entry.load_from_file(str(path), GLib.KeyFileFlags.NONE)
    return not (entry.has_group("Desktop Entry") and
                "Hidden" in entry.get_keys("Desktop Entry")[0] and entry.get_boolean("Desktop Entry", "Hidden"))


def set_autostart(enabled):
    path = autostart_path()
    if enabled:
        atomic_write(path, b"[Desktop Entry]\nType=Application\nName=Overhead\nExec=overhead --background\n"
                           b"TryExec=overhead\nIcon=io.github.jziyangli.Overhead\nTerminal=false\n")
    else:
        path.unlink(missing_ok=True)


def watch_session(bus, alerts, now):
    def changed(_bus, sender, path, interface, name, params):
        alerts.session(interface, params.unpack()[0], now())
    for service, path in (("org.freedesktop.ScreenSaver", "/org/freedesktop/ScreenSaver"),
                          ("org.gnome.ScreenSaver", "/org/gnome/ScreenSaver")):
        bus.signal_subscribe(service, service, "ActiveChanged", path, None, Gio.DBusSignalFlags.NONE, changed)
        def initial(conn, res, service):
            try:
                active, = conn.call_finish(res).unpack()
            except GLib.Error:
                return  # This interface is optional on Linux desktops.
            if active:
                alerts.session(service, True, now())
        bus.call(service, path, service, "GetActive", None, GLib.VariantType.new("(b)"),
                 Gio.DBusCallFlags.NO_AUTO_START, 2000, None, initial, service)
    try:
        system = Gio.bus_get_sync(Gio.BusType.SYSTEM)
    except GLib.Error:
        return
    system.signal_subscribe("org.freedesktop.login1", "org.freedesktop.login1.Manager", "PrepareForSleep",
                            "/org/freedesktop/login1", None, Gio.DBusSignalFlags.NONE, changed)
    return system


class Tray:
    """Ayatana is GTK3-only; load it in a small helper only on desktops with a tray."""
    def __init__(self, status):
        self.proc = None
        self.status = status
        self.watch = Gio.bus_watch_name(Gio.BusType.SESSION, "org.kde.StatusNotifierWatcher",
                                       Gio.BusNameWatcherFlags.NONE, self.appeared, self.vanished)

    def appeared(self, *_):
        if self.proc is None:
            self.proc = Gio.Subprocess.new([sys.executable, str(Path(__file__).with_name("tray.py"))],
                                           Gio.SubprocessFlags.STDIN_PIPE)
            self.proc.wait_async(None, self.exited)

    def exited(self, proc, result):
        proc.wait_finish(result)
        if self.proc is proc:
            self.proc = None
            if not proc.get_successful():
                self.status("Tray unavailable. Open Overhead from the applications menu.")

    def vanished(self, *_):
        if self.proc:
            self.proc.get_stdin_pipe().close(None)
            self.proc = None

    def close(self):
        Gio.bus_unwatch_name(self.watch)
        self.vanished()
