"""Prepare the same version on the Windows builder and the release runner."""
from pathlib import Path
import re
import subprocess
import sys


def next_version(stable, current, bump):
    def parse(value):
        if not re.fullmatch(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)", value):
            raise ValueError("Expected a three-part version")
        return list(map(int, value.split(".")))

    parts = parse(stable)
    index = ["major", "minor", "patch"].index(bump)
    parts[index] += 1
    parts[index + 1:] = [0] * (2 - index)
    if parse(current) != parts and current != stable:
        raise ValueError("Project version conflicts with the selected increment")
    if any(n > limit for n, limit in zip(parts, [255, 255, 65534])):
        raise ValueError("Version exceeds MSI limits")
    return ".".join(map(str, parts))


def prepare(base, bump):
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", base):
        raise ValueError("Invalid stable release")
    subprocess.run(["git", "merge-base", "--is-ancestor", base, "HEAD"], check=True)
    if subprocess.check_output(["git", "rev-list", "--count", f"{base}..HEAD"]).strip() == b"0":
        raise ValueError("No changes since the stable release")
    project = Path("app/Overhead.csproj")
    xml = project.read_text(encoding="utf-8")
    current, = re.findall(r"<Version>([^<]+)</Version>", xml)
    version = next_version(base[1:], current, bump)
    project.write_text(xml.replace(f"<Version>{current}</Version>", f"<Version>{version}</Version>"), encoding="utf-8")
    readme = Path("README.md")
    text = readme.read_text(encoding="utf-8")
    readme.write_text(text.replace(f"Overhead-{base[1:]}-x64.msi", f"Overhead-{version}-x64.msi"), encoding="utf-8")
    notes = Path(f"releases/{version}.md")
    if not notes.exists():
        commits = subprocess.check_output(
            ["git", "log", "--no-merges", "--format=%h %s", f"{base}..HEAD"], encoding="utf-8", errors="replace")
        changes = "\n".join("- `" + line.replace("`", "'") + "`" for line in commits.splitlines())
        notes.write_text(f"## Changes since {base}\n\n{changes}\n\n"
                         f"Download **Overhead-{version}-x64.msi** and its matching checksum. "
                         "The installer is unsigned. Quit Overhead before upgrading.\n", encoding="utf-8")
    if not notes.read_text(encoding="utf-8").strip():
        raise ValueError("Empty release notes")
    return version


if __name__ == "__main__":
    print(prepare(*sys.argv[1:]))
