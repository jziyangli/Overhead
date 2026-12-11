"""Build a native Debian package without root, a virtualenv, or network dependencies."""
from pathlib import Path
import os
import shutil
import struct
import subprocess
import tempfile
import xml.etree.ElementTree as ET

from state import APP_ID

ROOT = Path(__file__).resolve().parents[1]


def build():
    version = ET.parse(ROOT / "app/Overhead.csproj").findtext(".//Version")
    arch = subprocess.check_output(["dpkg", "--print-architecture"], text=True).strip()
    out = ROOT / ".build-tools" / "linux" / f"overhead_{version}-1_{arch}.deb"
    out.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="overhead-package-") as temp:
        tree = Path(temp)
        lib = tree / "usr/lib/overhead"
        lib.mkdir(parents=True)
        for name in ("main.py", "settings_ui.py", "desktop.py", "state.py", "worker.py", "tray.py"):
            (lib / name).write_text((ROOT / "linux" / name).read_text(encoding="utf-8"), encoding="utf-8")
        (lib / "main.py").chmod(0o755)
        shutil.copyfile(ROOT / "web/flight.svg", lib / "flight.svg")
        env = dict(os.environ, GOOS="linux", CGO_ENABLED="0")
        env.pop("GOARCH", None)
        subprocess.run(["go", "build", "-trimpath", "-ldflags=-s -w", "-o", lib / "overhead-worker", "./cmd/worker"],
                       cwd=ROOT / "engine", env=env, check=True)
        (tree / "usr/bin").mkdir()
        (tree / "usr/bin/overhead").symlink_to("../lib/overhead/main.py")
        desktop = tree / "usr/share/applications" / (APP_ID + ".desktop")
        desktop.parent.mkdir(parents=True)
        desktop.write_text((ROOT / "linux" / desktop.name).read_text(encoding="utf-8"), encoding="utf-8")
        subprocess.run(["desktop-file-validate", desktop], check=True)

        # The Windows, browser and Linux launchers use the same icon artwork.
        ico = (ROOT / "app/Overhead.ico").read_bytes()
        count = struct.unpack_from("<H", ico, 4)[0]
        for i in range(count):
            w, h, _, _, _, _, length, offset = struct.unpack_from("<BBBBHHII", ico, 6 + 16*i)
            png = ico[offset:offset+length]
            if not png.startswith(b"\x89PNG\r\n\x1a\n"):
                raise ValueError("Expected PNG in shared Overhead icon")
            icon = tree / "usr/share/icons/hicolor" / f"{w or 256}x{h or 256}" / "apps" / (APP_ID + ".png")
            icon.parent.mkdir(parents=True)
            icon.write_bytes(png)
        control = tree / "DEBIAN/control"
        control.parent.mkdir()
        control.write_text(f"""Package: overhead
Version: {version}-1
Architecture: {arch}
Section: utils
Priority: optional
Maintainer: Overhead contributors <noreply@github.com>
Depends: python3 (>= 3.10), python3-gi, gir1.2-gtk-4.0 (>= 4.8), gir1.2-adw-1 (>= 1.2), librsvg2-common, libsecret-tools, ca-certificates
Recommends: gir1.2-geoclue-2.0, geoclue-2.0, gir1.2-ayatanaappindicator3-0.1
Description: Personal desktop aircraft notifications
 Monitor a location directly with a selected aircraft data provider.
""", encoding="utf-8")
        subprocess.run(["dpkg-deb", "--root-owner-group", "--build", tree, out], check=True)
    print(out)
    return out


if __name__ == "__main__":
    build()
