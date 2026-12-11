#!/usr/bin/python3
"""Overhead's native Linux shell. Detection and all aircraft API calls live in the Go worker."""
from datetime import datetime, timezone
from pathlib import Path
import subprocess
import sys

import gi
gi.require_version("Gtk", "4.0")
gi.require_version("Adw", "1")
from gi.repository import Adw, Gio, GLib, GObject, Gtk

from desktop import Tray, background, watch_session
from settings_ui import Settings, button, group
from state import APP_ID, Alerts, History, config_home, departure, lookup_request, save_settings, settings, timestamp
from worker import Worker

HERE = Path(__file__).resolve().parent


def now():
    return datetime.now(timezone.utc)


def label(text, style=None):
    w = Gtk.Label(label=text, xalign=0, wrap=True, selectable=True)
    if style:
        w.add_css_class(style)
    return w


def empty(box):
    while child := box.get_first_child():
        box.remove(child)


class Overhead(Adw.Application):
    def __init__(self):
        super().__init__(application_id=APP_ID, flags=Gio.ApplicationFlags.HANDLES_COMMAND_LINE)
        self.win = self.cfg = self.history = self.editor = None
        self.error = ""
        self.busy = False
        self.binary = HERE / "overhead-worker"
        self.profile = config_home() / "Overhead"
        self.worker = Worker(self.binary, self.receive, self.status)
        self.alerts = Alerts()
        self.dirty = True
        self.tray = None
        self.watch = None

    def do_startup(self):
        Adw.Application.do_startup(self)
        GLib.set_application_name("Overhead")
        Gtk.Window.set_default_icon_name(APP_ID)
        for name in ("overview", "history", "settings", "toggle", "quit"):
            action = Gio.SimpleAction.new(name, None)
            action.connect("activate", lambda _, param, n: self.action(n), name)
            self.add_action(action)
        self.set_accels_for_action("app.quit", ["<Primary>q"])
        for index, name in enumerate(("overview", "history", "settings"), 1):
            self.set_accels_for_action("app." + name, [f"<Alt>{index}"])

    def do_command_line(self, command):
        args = command.get_arguments()[1:]
        if args not in ([], ["--background"], ["--overview"], ["--history"], ["--settings"], ["--toggle"], ["--quit"]):
            command.printerr_literal("Usage: overhead [--background|--overview|--history|--settings|--toggle|--quit]\n")
            return 2
        if args == ["--quit"]:
            self.action("quit")
            return 0
        first = self.win is None
        if first:
            self.initialize()
        if args == ["--background"]:
            if self.error or not self.cfg["Configured"]:
                self.open_page("settings")
        elif not args:
            self.open_page("settings" if first and (self.error or not self.cfg["Configured"]) else "overview")
        else:
            self.action(args[0][2:])
        return 0

    def do_activate(self):
        if not self.win:
            self.initialize()
        self.open_page("overview")

    def action(self, name):
        if name == "quit":
            if self.busy:
                self.feedback("Finishing a settings change. Try quitting again in a moment.")
            else:
                self.quit()
        elif name == "toggle":
            if self.cfg and self.cfg["Configured"] and not self.error:
                self.commit({"Enabled": not self.cfg["Enabled"]})
            else:
                self.open_page("settings")
        else:
            self.open_page(name)

    def initialize(self):
        self.win = Adw.ApplicationWindow(application=self, title="Overhead", default_width=740, default_height=680)
        self.win.connect("close-request", self.close_window)
        root = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
        self.overlay = Adw.ToastOverlay(child=root)
        self.win.set_content(self.overlay)
        self.stack = Adw.ViewStack(vexpand=True)
        title = Adw.ViewSwitcherTitle(stack=self.stack, title="Overhead")
        bar = Adw.HeaderBar(title_widget=title)
        menu = Gio.Menu()
        menu.append("Pause or resume monitoring", "app.toggle")
        menu.append("Quit Overhead", "app.quit")
        bar.pack_end(Gtk.MenuButton(icon_name="open-menu-symbolic", menu_model=menu, tooltip_text="Overhead menu"))
        root.append(bar)
        root.append(self.stack)
        bottom = Adw.ViewSwitcherBar(stack=self.stack)
        title.bind_property("title-visible", bottom, "reveal", GObject.BindingFlags.SYNC_CREATE)
        root.append(bottom)
        self.pages = {}
        for name, text, icon in (("overview", "Overview", "go-home-symbolic"),
                                 ("history", "Flight history", "document-open-recent-symbolic"),
                                 ("settings", "Settings", "preferences-system-symbolic")):
            p = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=12, margin_start=16, margin_end=16,
                        margin_top=16, margin_bottom=24)
            scroll = Gtk.ScrolledWindow(hscrollbar_policy=Gtk.PolicyType.NEVER)
            scroll.set_child(Adw.Clamp(child=p, maximum_size=760))
            self.stack.add_titled_with_icon(scroll, name, text, icon)
            self.pages[name] = p
        self.overview()
        self.history_page()
        try:
            if self.get_dbus_connection() is None:
                raise ValueError("A desktop session bus is required for single-instance monitoring.")
            self.cfg = settings(self.binary, self.profile / "settings.json")
            self.history = History(self.profile / "history-v3.json")
            self.editor = Settings(self, self.pages["settings"])
        except (OSError, ValueError, GLib.Error, subprocess.SubprocessError) as err:
            self.error = "Monitoring paused to protect your data. Check the installed worker and saved profile, then restart: " + str(err)
            self.pages["settings"].append(label(self.error))
            self.clear.set_sensitive(False)
            self.pages["history"].prepend(label(self.error))
            self.status(self.error)
        self.stack.connect("notify::visible-child-name", lambda *_: self.refresh_history())
        if self.get_dbus_connection() is not None:
            self.tray = Tray(self.feedback)
            self.watch = watch_session(self.get_dbus_connection(), self.alerts, now)
        if not self.error:
            self.apply_theme()
            self.refresh_overview()
            self.monitor()

    def close_window(self, *_):
        if self.busy or (not self.error and self.cfg and self.cfg["Configured"]):
            self.win.set_visible(False)
        else:
            self.quit()
        return True

    def do_shutdown(self):
        if self.tray:
            self.tray.close()
        self.worker.configure(False)
        if self.worker.process:
            self.worker.process.force_exit()
            self.worker.process.wait(None)
        Adw.Application.do_shutdown(self)

    def open_page(self, name):
        if not self.win:
            self.initialize()
        self.stack.set_visible_child_name(name)
        self.win.present()

    def overview(self):
        page = self.pages["overview"]
        picture = Gtk.Picture.new_for_filename(str(HERE / "flight.svg"))
        picture.set_content_fit(Gtk.ContentFit.COVER)
        picture.set_size_request(-1, 120)
        picture.set_alternative_text("Overhead aircraft above mountain ridges")
        page.append(picture)
        page.append(label("What's flying overhead?", "title-1"))
        self.area_text = label("Choose your monitoring location in Settings.")
        page.append(self.area_text)
        self.status_text = label("Starting…", "dim-label")
        page.append(self.status_text)
        actions = Gtk.Box(spacing=8)
        self.toggle = button("Set up monitoring", lambda: self.action("toggle"), True)
        actions.append(self.toggle)
        actions.append(button("Change area", self.change_area))
        page.append(actions)
        page.append(label("Latest flights", "title-2"))
        self.recent = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=6)
        page.append(self.recent)
        page.append(button("View flight history", lambda: self.open_page("history")))

    def status(self, text):
        self.status_text.set_text(text)

    def change_area(self):
        self.open_page("settings")
        if self.editor and self.cfg["Configured"]:
            self.editor.numbers["Radius"].grab_focus()

    def feedback(self, text):
        self.overlay.add_toast(Adw.Toast.new(text))

    def refresh_overview(self):
        c = self.cfg
        if c["Configured"]:
            basis = " above site (estimated)" if c["AGL"] else ""
            self.area_text.set_text(f"{c['Lat']:.4f}, {c['Lon']:.4f} · {c['Radius']:g} mi radius · "
                                    f"{c['MinAlt']:g}–{c['MaxAlt']:g} ft{basis} · {c['Provider']}")
            self.toggle.set_label("Pause monitoring" if c["Enabled"] else "Resume monitoring")
        empty(self.recent)
        for f in reversed(self.history.flights[-3:]):
            self.recent.append(label(f"{f['Title']} · {f['Position']}"))
        if not self.history.flights:
            self.recent.append(label("No flights recorded yet.", "dim-label"))

    def history_page(self):
        p = self.pages["history"]
        p.append(label("Flight history", "title-1"))
        self.search = Gtk.SearchEntry(placeholder_text="Search flights, registration or date (YYYY-MM-DD)")
        self.search.connect("search-changed", lambda *_: self.history_changed())
        p.append(self.search)
        self.records = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=8)
        p.append(self.records)
        self.clear = button("Clear flight history…", self.confirm_clear)
        p.append(self.clear)

    def history_changed(self):
        self.dirty = True
        self.refresh_history()

    def refresh_history(self):
        if not self.history or not self.dirty or self.stack.get_visible_child_name() != "history":
            return
        self.dirty = False
        empty(self.records)
        query = self.search.get_text().strip().casefold()
        rows = None
        for f in reversed(self.history.flights):
            local = timestamp(f["Time"]).astimezone()
            if query not in " ".join((f["Title"], f["Aircraft"], f.get("Callsign") or "",
                                      f.get("Registration") or "", local.date().isoformat())).casefold():
                continue
            if rows is None:
                rows = group(self.records, "Recent encounters")
            r = Adw.ExpanderRow(title=f["Title"], subtitle=local.strftime("%x %X") + " · " + f["Position"], use_markup=False)
            origin = departure(f)
            lines = [f["Aircraft"], origin or "Departure unavailable", "Destination unavailable"]
            if origin and (f.get("FromTrack") or f.get("ReportedOrigin")):
                lines.append("Departure data: FlyItalyADSB (CC BY-SA 4.0)")
            if f["Route"] and f["Route"] != "Route unavailable":
                lines.append("Unverified callsign reference: " + f["Route"].removesuffix(" (route lookup)"))
            identity = f["Full"].splitlines()[-1:] or [""]
            if identity[0].startswith("Callsign: "):
                lines.append(identity[0])
            details = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=6, margin_start=12, margin_end=12,
                              margin_top=8, margin_bottom=8)
            details.append(label("\n".join(lines)))
            request = lookup_request(f, now()) if self.cfg["LookupDepartures"] and self.cfg["Enabled"] else None
            if request:
                details.append(button("Check departure with FlyItalyADSB", lambda q=request: self.lookup(q)))
            r.add_row(details)
            rows.add(r)
        if rows is None:
            self.records.append(label("No matching flights." if query else "No flights recorded yet."))
        self.clear.set_sensitive(bool(self.history.flights))

    def lookup(self, request):
        try:
            self.worker.send({"Lookup": request})
        except (OSError, GLib.Error) as err:
            self.feedback(str(err))

    def confirm_clear(self):
        dialog = Adw.MessageDialog.new(self.win, "Clear flight history?", "Recorded flights will be removed. Previously delivered flights will not alert again.")
        dialog.add_response("cancel", "Cancel")
        dialog.add_response("clear", "Clear history")
        dialog.set_response_appearance("clear", Adw.ResponseAppearance.DESTRUCTIVE)
        dialog.set_default_response("cancel")
        def respond(_, response):
            if response == "clear":
                try:
                    self.history.clear()
                except OSError as err:
                    self.feedback("Cannot clear flight history: " + str(err))
                else:
                    self.history_changed()
                    self.refresh_overview()
        dialog.connect("response", respond)
        dialog.present()

    def monitor(self):
        enabled = self.cfg["Configured"] and self.cfg["Enabled"]
        self.status("Starting monitoring…" if enabled else
                    ("Monitoring paused." if self.cfg["Configured"] else "Apply a location to start monitoring."))
        self.worker.configure(enabled)

    def apply_theme(self):
        self.get_style_manager().set_color_scheme({"System": Adw.ColorScheme.DEFAULT, "Light": Adw.ColorScheme.FORCE_LIGHT,
                                                   "Dark": Adw.ColorScheme.FORCE_DARK}[self.cfg["Theme"]])

    def commit(self, changes, keys=None, saved=None):
        if self.error or self.busy:
            self.feedback(self.error or "A settings change is in progress.")
            return
        old = self.cfg
        self.busy = True
        self.pages["settings"].set_sensitive(False)
        def finish(result, error):
            self.busy = False
            self.pages["settings"].set_sensitive(True)
            if error:
                self.feedback(error)
                return
            self.cfg, warning = result
            if saved:
                saved()
            self.editor.monitor.set_active(self.cfg["Enabled"])
            self.apply_theme()
            self.refresh_overview()
            self.history_changed()
            if any(old.get(k) != v for k, v in self.cfg.items() if k not in ("Theme", "Notifications")):
                self.monitor()
            self.feedback(warning or "Settings saved.")
        background(lambda: save_settings(self.binary, self.profile / "settings.json", old, changes, keys or {}), finish)

    def receive(self, msg):
        kind = msg["Kind"]
        if kind in ("status", "fatal"):
            self.status(msg["Status"])
            if kind == "fatal":
                self.worker.configure(False)
        elif kind == "event":
            f = msg["Event"]
            fresh = self.history.record(f)
            if fresh:
                self.refresh_overview()
                self.history_changed()
            self.worker.send({"Ack": f["EncounterId"]})
            if fresh:
                plan = self.alerts.lifetime(f["Time"], now()) if self.cfg["Notifications"] else None
                if plan:
                    self.notify(f["EncounterId"], f["Title"], "\n".join(filter(None, (f["Aircraft"], f["Position"], departure(f)))), *plan)
        elif kind == "departure":
            self.history.update_departure(msg["Event"])
            self.history_changed()
            self.feedback(msg["Status"])
        else:
            raise ValueError("Unrecognized worker message; update the app and worker together.")

    def notify(self, identifier, title, body, lifetime, quiet):
        n = Gio.Notification.new(title)
        n.set_body(body)
        n.set_icon(Gio.ThemedIcon.new(APP_ID))
        n.set_default_action("app.history")
        n.set_priority(Gio.NotificationPriority.LOW if quiet else Gio.NotificationPriority.NORMAL)
        self.send_notification(identifier, n)
        def expire():
            self.withdraw_notification(identifier)
            return False
        GLib.timeout_add_seconds(lifetime, expire)

    def test_notification(self):
        self.notify("test", "Overhead test flight", "Example aircraft · 1.2 mi · 7,500 ft · 280 kt", 60, False)
        self.feedback("Test sent. Your desktop notification settings still apply.")


if __name__ == "__main__":
    sys.exit(Overhead().run(sys.argv))
