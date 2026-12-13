"""Build only public assets. No user history, repository metadata or provider keys."""
import os
from pathlib import Path
import shutil
import subprocess

root = Path(__file__).resolve().parents[1]
out = root / ".build-tools" / "pages" / "Overhead"
out.mkdir(parents=True, exist_ok=True)
go = shutil.which("go") or str(root / ".build-tools/go/bin/go.exe")
goroot = Path(subprocess.check_output([go, "env", "GOROOT"], text=True).strip())
runtime = next(p for p in [goroot/"lib/wasm/wasm_exec.js", goroot/"misc/wasm/wasm_exec.js"] if p.exists())
subprocess.run([go, "build", "-trimpath", "-ldflags=-s -w", "-o", str(out/"overhead.wasm"), "./cmd/web"],
               cwd=root/"engine", env=dict(os.environ, GOOS="js", GOARCH="wasm"), check=True)
shutil.copy(runtime, out)
shutil.copy(root/"app/Overhead.ico", out)
for obsolete in ["demo.js", "sample.json"]:
    (out / obsolete).unlink(missing_ok=True)
for name in ["index.html", "app.js", "settings.js", "live.js", "notifications.js", "style.css", "worker.js"]:
    shutil.copy(root/"web"/name, out)
print(out)
