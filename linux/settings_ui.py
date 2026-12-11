from gi.repository import Adw, Gtk

from desktop import autostart_enabled, background, census, device_location, set_autostart
from state import PROVIDERS


def button(text, action, primary=False):
    b = Gtk.Button(label=text, halign=Gtk.Align.START)
    if primary:
        b.add_css_class("suggested-action")
    b.connect("clicked", lambda _: action())
    return b


def group(page, title, description=None):
    g = Adw.PreferencesGroup(title=title)
    if description:
        g.set_description(description)
    page.append(g)
    return g


def entry(g, title, value="", password=False):
    cls = Adw.PasswordEntryRow if password else Adw.EntryRow
    r = cls(title=title)
    r.set_text(str(value))
    g.add(r)
    return r


def switch(g, title, active):
    row = Adw.ActionRow(title=title)
    control = Gtk.Switch(active=active, valign=Gtk.Align.CENTER)
    row.add_suffix(control)
    row.set_activatable_widget(control)
    g.add(row)
    return control


def choices(g, title, options, value):
    row = Adw.ComboRow(title=title, model=Gtk.StringList.new(options), selected=options.index(value))
    g.add(row)
    return row


class Settings:
    def __init__(self, app, page):
        self.app, self.page = app, page
        cfg = app.cfg
        heading = Gtk.Label(label="Settings" if cfg["Configured"] else "Set up Overhead", xalign=0)
        heading.add_css_class("title-1")
        page.append(heading)
        self.heading = heading
        location = group(page, "Monitoring location", "Choose a location, then apply it. Your aircraft provider receives these coordinates.")
        self.lat = entry(location, "Latitude", cfg["Lat"] if cfg["Configured"] else "")
        self.lon = entry(location, "Longitude", cfg["Lon"] if cfg["Configured"] else "")
        self.address = entry(location, "U.S. street address")
        self.find = button("Find address with Census", self.find_address)
        self.device = button("Get current location", self.find_device)
        page.append(self.find)
        page.append(self.device)
        self.matches = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=4)
        page.append(self.matches)
        page.append(button("Apply location", self.apply_location, True))

        area = group(page, "Detection area", "Distances are statute miles. Altitudes are in feet.")
        self.numbers = {}
        for field, title in (("Radius", "Radius (0.1–50 mi)"), ("MinAlt", "Minimum altitude (ft)"),
                             ("MaxAlt", "Maximum altitude (ft)"), ("Elevation", "Site elevation (ft)")):
            self.numbers[field] = entry(area, title, cfg[field])
        self.agl = switch(area, "Estimate height above site elevation", cfg["AGL"])
        self.unknown = switch(area, "Include aircraft with unknown altitude", cfg["IncludeUnknown"])
        page.append(button("Apply detection area", self.apply_area))

        data = group(page, "Aircraft data", "Position requests go directly to your provider. Its quota and minimum interval take precedence. ADSBDB receives identifiers for encounter enrichment.")
        self.provider = choices(data, "Aircraft provider", PROVIDERS, cfg["Provider"])
        self.key = entry(data, "Provider API key", password=True)
        self.forget = switch(data, "Remove saved provider key", False)
        self.feeder = switch(data, "I have an ADSB.lol feeder key", cfg["FeederKey"])
        self.interval = entry(data, "Target interval (10–600 seconds)", cfg["Interval"])
        self.reentry = entry(data, "Time away before another alert (1–120 min)", cfg["Reentry"])
        self.adaptive = switch(data, "Check more often as aircraft approach", cfg["Adaptive"])
        self.estimated = switch(data, "Include estimated crossings", cfg["EstimatedCrossings"])
        self.lookups = switch(data, "Look up departures with FlyItalyADSB", cfg["LookupDepartures"])
        self.history_key = entry(data, "FlyItalyADSB history key", password=True)
        self.terms = Gtk.LinkButton()
        self.terms.set_halign(Gtk.Align.START)
        page.append(self.terms)
        guidance = Gtk.Label(label="A departure lookup sends the aircraft ID and date to FlyItalyADSB. "
                                   "Blank key fields keep an existing key for the same provider.", wrap=True, xalign=0)
        page.append(guidance)
        self.provider.connect("notify::selected", self.provider_changed)
        self.lookups.connect("notify::active", lambda *_: self.options())
        self.options()
        page.append(button("Apply data settings", self.apply_data))

        general = group(page, "General")
        self.monitor = switch(general, "Monitoring", cfg["Enabled"])
        self.notify = switch(general, "Flight notifications", cfg["Notifications"])
        self.theme = choices(general, "App theme", ("System", "Light", "Dark"), cfg["Theme"])
        page.append(button("Apply preferences", self.apply_general))
        page.append(button("Send test notification", app.test_notification))
        startup = group(page, "Desktop integration", "Closing a configured window keeps monitoring active. Reopen Overhead from the applications menu.")
        self.startup = switch(startup, "Start at sign-in", autostart_enabled())
        self.startup.connect("state-set", self.set_startup)
        page.append(Gtk.Label(label="For personal use only. Unsuitable for navigation.", xalign=0, wrap=True))

    def set_startup(self, _, enabled):
        try:
            set_autostart(enabled)
        except OSError:
            self.app.feedback("Cannot update the desktop autostart entry.")
            return True
        return False

    def apply_general(self):
        self.app.commit({"Enabled": self.monitor.get_active(), "Notifications": self.notify.get_active(),
                         "Theme": self.theme.get_selected_item().get_string()})

    def apply_area(self):
        try:
            values = {key: float(e.get_text()) for key, e in self.numbers.items()}
        except ValueError:
            self.app.feedback("Enter numbers for the radius, altitude limits and site elevation.")
            return
        self.app.commit(values | {"AGL": self.agl.get_active(), "IncludeUnknown": self.unknown.get_active()})

    def provider_changed(self, *_):
        self.key.set_text("")
        self.forget.set_active(False)
        self.feeder.set_active(False)
        self.options()

    def options(self):
        provider = PROVIDERS[self.provider.get_selected()]
        keyed = provider in ("adsb.lol", "flyitalyadsb.com")
        self.key.set_visible(keyed)
        self.forget.get_ancestor(Adw.ActionRow).set_visible(keyed and provider == self.app.cfg["Provider"]
                                                            and bool(self.app.cfg.get("EncryptedAPIKey")))
        self.feeder.get_ancestor(Adw.ActionRow).set_visible(provider == "adsb.lol")
        self.history_key.set_visible(self.lookups.get_active() and provider != "flyitalyadsb.com")
        self.terms.set_uri({"adsb.lol": "https://www.adsb.lol/docs/open-data/api", "adsb.fi": "https://adsb.fi/",
                            "flyitalyadsb.com": "https://flyitalyadsb.com/data/api/",
                            "airplanes.live": "https://airplanes.live/api-docs/"}[provider])
        self.terms.set_label("Aircraft positions provided by adsb.fi (personal use only)" if provider == "adsb.fi"
                             else provider + " terms and attribution")

    def apply_data(self):
        provider = PROVIDERS[self.provider.get_selected()]
        try:
            interval, reentry = int(self.interval.get_text()), int(self.reentry.get_text())
        except ValueError:
            self.app.feedback("Enter whole numbers for the target interval and time away.")
            return
        lookup = self.lookups.get_active()
        key = self.key.get_text().strip() if self.key.get_visible() else ""
        if self.forget.get_active() or (not key and provider != self.app.cfg["Provider"]):
            key = None
        history_key = self.history_key.get_text().strip() if lookup and provider != "flyitalyadsb.com" else None
        self.app.commit({"Provider": provider, "Interval": interval, "Reentry": reentry,
                         "Adaptive": self.adaptive.get_active(), "EstimatedCrossings": self.estimated.get_active(),
                         "FeederKey": provider == "adsb.lol" and self.feeder.get_active(), "LookupDepartures": lookup},
                        {"EncryptedAPIKey": key, "EncryptedHistoryKey": history_key}, self.keys_saved)

    def keys_saved(self):
        self.key.set_text("")
        self.history_key.set_text("")
        self.forget.set_active(False)
        self.options()

    def select_location(self, match):
        _, lat, lon = match
        self.lat.set_text(str(lat))
        self.lon.set_text(str(lon))
        self.app.feedback("Review the coordinates and choose Apply location.")

    def find_device(self):
        self.device.set_sensitive(False)
        def finish(match, error):
            self.device.set_sensitive(True)
            if error:
                self.app.feedback(error)
            else:
                self.select_location(match)
        device_location(finish)

    def find_address(self):
        while child := self.matches.get_first_child():
            self.matches.remove(child)
        self.find.set_sensitive(False)
        def finish(matches, error):
            self.find.set_sensitive(True)
            if error or not matches:
                self.app.feedback(error or "No matching U.S. address found.")
            else:
                for match in matches:
                    self.matches.append(button(match[0], lambda m=match: self.select_location(m)))
                self.app.feedback("Choose a matching address, then apply the location.")
        address = self.address.get_text()
        background(lambda: census(address), finish)

    def apply_location(self):
        try:
            lat, lon = float(self.lat.get_text()), float(self.lon.get_text())
        except ValueError:
            self.app.feedback("Enter latitude and longitude, or choose a location result first.")
            return
        self.app.commit({"Lat": lat, "Lon": lon, "Configured": True}, saved=lambda: self.heading.set_text("Settings"))
