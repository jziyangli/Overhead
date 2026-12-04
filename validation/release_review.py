"""Produce a plain-text review of every change since the last stable release."""
from pathlib import Path
import re
import subprocess
import sys


def review(repo, published):
    def git(*args):
        return subprocess.check_output(
            ["git", *args], cwd=repo, encoding="utf-8", errors="replace"
        ).rstrip()

    if git("rev-parse", "--is-shallow-repository") != "false":
        raise ValueError("Fetch the full history and tags before reviewing a release")
    tags = [tag for tag in published if re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag)]
    if published and not tags:
        raise ValueError("No published version uses vMAJOR.MINOR.PATCH. Check the baseline.")
    head = git("rev-parse", "HEAD")
    if tags:
        tag = max(tags, key=lambda t: tuple(map(int, t[1:].split("."))))
        base = git("rev-parse", "--verify", f"refs/tags/{tag}^{{commit}}")
        if git("merge-base", base, head) != base:
            raise ValueError(f"Published release {tag} is outside this history")
        revision = f"{base}..{head}"
        changes = git("diff", "--stat", base, head)
        title = f"Since {tag} ({base})"
    else:
        revision = head
        changes = git("ls-tree", "-r", "--name-only", head)
        title = "First release review (no published stable version)"
    commits = git("log", "--reverse", "--topo-order", "--format=%h %s", revision)
    return (f"{title} through {head}\n\nAll commits, including merges\n{commits}\n\n"
            f"Net file changes (full inventory for first release)\n{changes}\n")


if __name__ == "__main__":
    tags = Path(sys.argv[1]).read_text(encoding="utf-8").splitlines()
    sys.stdout.buffer.write(review(".", tags).encode("utf-8"))
