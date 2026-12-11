"""Optional GTK3 indicator. All actions run in the primary GTK4 application."""
import sys

import gi
gi.require_version("Gtk", "3.0")
gi.require_version("AyatanaAppIndicator3", "0.1")
from gi.repository import AyatanaAppIndicator3 as Indicator, Gio, GLib, Gtk

from state import APP_ID


def main():
    bus = Gio.bus_get_sync(Gio.BusType.SESSION)
    actions = Gio.DBusActionGroup.get(bus, APP_ID, "/" + APP_ID.replace(".", "/"))
    icon = Indicator.Indicator.new(APP_ID, APP_ID, Indicator.IndicatorCategory.APPLICATION_STATUS)
    menu = Gtk.Menu()
    for text, action in (("Overview", "overview"), ("Pause or resume monitoring", "toggle"),
                         ("Flight history", "history"), ("Settings", "settings"), ("Quit Overhead", "quit")):
        item = Gtk.MenuItem(label=text)
        item.connect("activate", lambda _, name: actions.activate_action(name, None), action)
        menu.append(item)
    menu.show_all()
    icon.set_menu(menu)
    icon.set_status(Indicator.IndicatorStatus.ACTIVE)
    def closed(*_):
        Gtk.main_quit()
        return False
    GLib.io_add_watch(sys.stdin.fileno(), GLib.PRIORITY_DEFAULT, GLib.IO_HUP | GLib.IO_ERR, closed)
    Gtk.main()


if __name__ == "__main__":
    main()
