"""Test a built .deb in a private XDG profile, X server and session bus, without live APIs."""
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from threading import Thread
import time


def tray_host(bus, Gio, GLib):
    """Expose the watcher interface an actual Ayatana indicator registers with."""
    peers = []
    api = Gio.DBusNodeInfo.new_for_xml("""<node><interface name="org.kde.StatusNotifierWatcher">
    <method name="RegisterStatusNotifierItem"><arg type="s" direction="in"/></method>
    <property name="IsStatusNotifierHostRegistered" type="b" access="read"/>
    <property name="ProtocolVersion" type="i" access="read"/>
    <property name="RegisteredStatusNotifierItems" type="as" access="read"/>
    </interface></node>""")
    def register(conn, sender, path, iface, method, params, reply):
        item, = params.unpack()
        peers.append((sender, item) if item.startswith("/") else (item, "/StatusNotifierItem"))
        reply.return_value(None)
    def prop(conn, sender, path, iface, name):
        return {"ProtocolVersion": GLib.Variant("i", 0), "IsStatusNotifierHostRegistered": GLib.Variant("b", True),
                "RegisteredStatusNotifierItems": GLib.Variant("as", [])}[name]
    bus.register_object("/StatusNotifierWatcher", api.interfaces[0], register, prop)
    bus.call_sync("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "RequestName",
                  GLib.Variant("(su)", ("org.kde.StatusNotifierWatcher", 0)), None, Gio.DBusCallFlags.NONE, 2000, None)
    return peers


def smoke(root):
    sys.path.insert(0, str(root / "usr/lib/overhead"))
    from main import GLib, Overhead
    from desktop import autostart_enabled, autostart_path
    from gi.repository import Gio

    app = Overhead()
    errors = []
    def fail(exc, value, tb):
        sys.__excepthook__(exc, value, tb)
        errors.append(str(value) or exc.__name__)
        app.quit()
    sys.excepthook = fail

    # A notification server on this private bus captures actual desktop IPC.
    bus = Gio.bus_get_sync(Gio.BusType.SESSION)
    bus.call_sync("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "RequestName",
                  GLib.Variant("(su)", ("org.freedesktop.Notifications", 0)), None, Gio.DBusCallFlags.NONE, 2000, None)
    api = Gio.DBusNodeInfo.new_for_xml("""<node><interface name="org.freedesktop.Notifications">
    <method name="Notify"><arg type="s" direction="in"/><arg type="u" direction="in"/>
    <arg type="s" direction="in"/><arg type="s" direction="in"/><arg type="s" direction="in"/>
    <arg type="as" direction="in"/><arg type="a{sv}" direction="in"/><arg type="i" direction="in"/>
    <arg type="u" direction="out"/></method><method name="GetCapabilities"><arg type="as" direction="out"/></method>
    <method name="CloseNotification"><arg type="u" direction="in"/></method></interface></node>""")
    notices = []
    def notified(conn, sender, path, iface, method, params, invocation):
        if method == "Notify":
            notices.append(params.unpack())
            reply = GLib.Variant("(u)", (len(notices),))
        elif method == "GetCapabilities":
            reply = GLib.Variant("(as)", (["actions", "body"],))
        else:
            reply = None
        invocation.return_value(reply)
    bus.register_object("/org/freedesktop/Notifications", api.interfaces[0], notified)

    def until(check, description):
        deadline = time.monotonic() + 10
        while not check():
            if time.monotonic() > deadline:
                raise AssertionError(description + ": " + app.status_text.get_text())
            yield

    def steps():
        assert app.editor is not None, app.error
        assert app.win.get_visible() and app.stack.get_visible_child_name() == "settings"
        assert app.worker.process is None
        editor = app.editor
        editor.lat.set_text("91")
        editor.lon.set_text("0")
        editor.apply_location()
        yield from until(lambda: not app.busy, "invalid settings validation")
        settings = app.profile / "settings.json"
        assert not settings.exists()

        app.profile.mkdir(mode=0o700, parents=True, exist_ok=True)
        journal = app.profile / "presence-v1.json"
        at = datetime.now(timezone.utc)
        def event(when, hexid):
            return {"Time": when.isoformat(), "Sample": {"hex": hexid, "flight": "TEST123", "desc": "Test aircraft",
                    "r": "TEST", "Distance": 1.2, "Alt": 7500, "AltBasis": "pressure alt."},
                    "Detail": {"Model": {"Type": "Test aircraft"}}}
        journal.write_text(json.dumps({"Version": 2, "Lat": 0, "Lon": 0, "Tracker": {"Aircraft": {}},
                                      "RetryUntil": (at + timedelta(hours=2)).isoformat(), "RetryProvider": "adsb.lol",
                                      "Pending": [event(at-timedelta(minutes=2), "aaa001"), event(at, "aaa002")]}))
        editor.lat.set_text("0")
        editor.apply_location()
        yield from until(lambda: len(app.history.flights) == 2, "worker events committed to history")
        yield from until(lambda: not json.loads(journal.read_text()).get("Pending"), "durable worker ACK")
        yield from until(lambda: len(notices) == 1, "fresh flight notification")
        assert notices[0][3] == app.history.flights[-1]["Title"]
        disk = json.loads((app.profile / "history-v3.json").read_text())
        assert disk["Delivered"] == [f["EncounterId"] for f in disk["Flights"]]
        assert " · " in disk["Flights"][0]["Position"]
        assert json.loads(settings.read_text())["Configured"]
        first = app.worker.process.get_identifier()
        app.win.close()
        assert not app.win.get_visible()
        with subprocess.Popen([root / "usr/bin/overhead", "--history"]) as other:
            yield from until(lambda: other.poll() is not None, "single-instance forwarding")
            assert other.returncode == 0
        assert app.win.get_visible() and app.stack.get_visible_child_name() == "history"
        assert app.worker.process.get_identifier() == first
        peers = tray_host(bus, Gio, GLib)
        yield from until(lambda: peers, "tray registered with desktop host")
        dest, path = peers[0]
        menu_path, = bus.call_sync(dest, path, "org.freedesktop.DBus.Properties", "Get",
                                   GLib.Variant("(ss)", ("org.kde.StatusNotifierItem", "Menu")), None,
                                   Gio.DBusCallFlags.NONE, 2000, None).unpack()
        def menu_call(method, params):
            return bus.call_sync(dest, menu_path, "com.canonical.dbusmenu", method, params, None,
                                 Gio.DBusCallFlags.NONE, 2000, None)
        _, layout = menu_call("GetLayout", GLib.Variant("(iias)", (0, 1, ["label"]))).unpack()
        item_id = next(item[0] for item in layout[2] if item[1].get("label") == "Settings")
        menu_call("Event", GLib.Variant("(isvu)", (item_id, "clicked", GLib.Variant("i", 0), 0)))
        yield from until(lambda: app.stack.get_visible_child_name() == "settings", "tray Settings action")
        app.action("history")
        app.search.set_text("not-a-flight")
        yield from until(lambda: app.records.get_first_child().__class__.__name__ == "Label", "history search")
        editor.startup.set_active(True)
        assert autostart_enabled() and "--background" in autostart_path().read_text()
        editor.startup.set_active(False)
        assert not autostart_path().exists()
        app.test_notification()
        yield from until(lambda: len(notices) == 2, "test notification")
        app.action("toggle")
        yield from until(lambda: not app.busy and not app.worker.process, "pause and reap worker")
        editor.key.set_text("offline-test-key")
        editor.apply_data()
        yield from until(lambda: not app.busy, "credential saved")
        ref = json.loads(settings.read_text())["EncryptedAPIKey"]
        assert ref.startswith("secret-service:") and "offline-test-key" not in settings.read_text()
        foreign = root / "other-config" / "Overhead"
        foreign.mkdir(parents=True)
        wrong_scope = app.cfg | {"Provider": "flyitalyadsb.com", "Enabled": True}
        (foreign / "settings.json").write_text(json.dumps(wrong_scope))
        denied = subprocess.run([app.binary], input="", text=True, capture_output=True, check=True, timeout=5,
                                env=dict(os.environ, XDG_CONFIG_HOME=str(foreign.parent)))
        assert json.loads(denied.stdout)["Kind"] == "fatal" and not (foreign / "presence-v1.json").exists()
        app.action("toggle")
        yield from until(lambda: "cooldown" in app.status_text.get_text().lower(), "worker unlocks keyring")
        proc = app.worker.process
        proc.force_exit()
        yield from until(lambda: app.worker.process and app.worker.process != proc and
                         "cooldown" in app.status_text.get_text().lower(), "worker crash recovery")
        assert len(app.history.flights) == 2 and len(notices) == 2
        # Switch provider. The proxy refuses the tunnel without contacting anyone.
        editor.provider.set_selected(1)
        editor.apply_data()
        yield from until(lambda: not app.busy and "Data unavailable" in app.status_text.get_text(), "direct provider poll")
        assert json.loads(journal.read_text())["Budgets"]["adsb.fi"]["Used"] == 1
        assert not app.cfg["EncryptedAPIKey"]
        app.action("toggle")
        yield from until(lambda: not app.busy and not app.worker.process, "pause before storage failure")
        stored = json.loads(journal.read_text())
        stored.update(RetryUntil=(at+timedelta(hours=1)).isoformat(), RetryProvider="adsb.fi",
                      Pending=[event(at-timedelta(minutes=2), "aaa003")])
        journal.write_text(json.dumps(stored))
        hp = app.history.path
        backup = hp.with_suffix(".backup")
        hp.rename(backup)
        hp.mkdir()  # Force atomic replace to fail, including under root.
        app.action("toggle")
        yield from until(lambda: not app.busy and "No unsaved encounter" in app.status_text.get_text()
                         and not app.worker.process, "storage failure must pause delivery without ACK")
        assert json.loads(journal.read_text())["Pending"] and len(app.history.flights) == 2
        hp.rmdir()
        backup.rename(hp)
        app.action("toggle")
        yield from until(lambda: not app.busy, "pause after failure")
        app.action("toggle")
        yield from until(lambda: len(app.history.flights) == 3 and not json.loads(journal.read_text()).get("Pending"),
                         "delivery recovers after storage repair")
        assert len(notices) == 2
        app.action("quit")

    sequence = steps()
    def tick():
        try:
            next(sequence)
        except StopIteration:
            return False
        return True
    GLib.timeout_add(25, tick)
    assert app.run(["overhead", "--background"]) == 0 and not errors, errors
    print("PASS: native first run, validated settings, history-before-ACK, fresh alerts, single instance, "
          "background/restore, tray registration/action, search, autostart, keyring, worker restart and clean quit.")


def run_package(deb):
    with tempfile.TemporaryDirectory(prefix="overhead-linux-test-") as tmp:
        root = Path(tmp)
        subprocess.run(["dpkg-deb", "-x", deb, root], check=True)
        runtime = root / "runtime"
        runtime.mkdir(mode=0o700)
        targets = []
        class OfflineProxy(BaseHTTPRequestHandler):
            def do_CONNECT(self):
                targets.append(self.path)
                self.send_error(503)
            def log_message(self, *_):
                pass
        proxy = ThreadingHTTPServer(("127.0.0.1", 0), OfflineProxy)
        Thread(target=proxy.serve_forever, daemon=True).start()
        proxy_url = f"http://127.0.0.1:{proxy.server_port}"
        env = dict(os.environ, HOME=tmp, XDG_CONFIG_HOME=str(root / "config"), XDG_DATA_HOME=str(root / "data"),
                   XDG_CACHE_HOME=str(root / "cache"), XDG_STATE_HOME=str(root / "state"), XDG_RUNTIME_DIR=str(runtime),
                   XDG_DATA_DIRS=f"{root}/usr/share:/usr/share", PATH=f"{root}/usr/bin:"+os.environ["PATH"],
                   DBUS_SYSTEM_BUS_ADDRESS=f"unix:path={root}/no-system-bus", GTK_A11Y="none", NO_AT_BRIDGE="1", GDK_BACKEND="x11",
                   G_DEBUG="fatal-criticals", GSK_RENDERER="cairo", HTTPS_PROXY=proxy_url, https_proxy=proxy_url,
                   HTTP_PROXY=proxy_url, http_proxy=proxy_url, NO_PROXY="", no_proxy="")
        try:
            subprocess.run(["dbus-run-session", "--", "xvfb-run", "-a", "sh", "-ec",
                            'printf "temporary-test-password" | gnome-keyring-daemon --unlock --components=secrets >/dev/null; '
                            'exec /usr/bin/python3 "$1" --session "$2"', "sh", str(Path(__file__).resolve()), tmp],
                           env=env, check=True, timeout=90)
            assert targets == ["opendata.adsb.fi:443"], targets
            print("PASS: direct provider poll; only the selected provider was requested. No backend or live egress.")
        finally:
            proxy.shutdown()
            proxy.server_close()
        subprocess.run([sys.executable, Path(__file__).with_name("process_smoke.py"), root/"usr/lib/overhead/overhead-worker"],
                       env=env, check=True, timeout=25)


if __name__ == "__main__":
    if sys.argv[1] == "--session":
        smoke(Path(sys.argv[2]))
    else:
        run_package(Path(sys.argv[1]))
