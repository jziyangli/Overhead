"""Exercise the built Pages project under its real subpath in a disposable browser."""
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from threading import Thread
import json
import os

from playwright.sync_api import sync_playwright

root = Path(__file__).resolve().parents[1] / ".build-tools"
server = ThreadingHTTPServer(("127.0.0.1", 0), partial(SimpleHTTPRequestHandler, directory=root/"pages"))
Thread(target=server.serve_forever, daemon=True).start()
with sync_playwright() as p:
    browser = p.chromium.launch(channel="chrome")
    for width in [1280, 820, 390, 320]:
        page = browser.new_page(viewport={"width": width, "height": 920}, color_scheme="light")
        errors, requests = [], []
        page.on("pageerror", lambda e: errors.append(str(e)))
        page.on("request", lambda req: requests.append(req.url))
        page.goto(f"http://127.0.0.1:{server.server_port}/Overhead/")
        page.locator("#recent details").first.wait_for(timeout=10000)
        def check(name):
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), (width,name)
            if os.getenv("OVERHEAD_SCREENSHOTS"):
                page.screenshot(path=root/f"{name}-{width}.png", full_page=True)
        check("overview")
        page.click("#replay")
        assert page.locator("#recent details").count() == 1
        page.click("#replay")
        page.click("a.button[href='#settings']")
        check("settings")
        page.fill("[name=MinAlt]", "5000")
        page.fill("[name=MaxAlt]", "2000")
        page.click("#apply")
        page.wait_for_selector("#error", timeout=3000)
        page.fill("[name=MaxAlt]", "40000")
        page.fill("[name=Radius]", "0.5")
        page.uncheck("[name=EstimatedCrossings]")
        page.click("#apply")
        page.wait_for_selector("#overview")
        assert page.locator("#recent details").count() == 1
        page.reload()
        page.wait_for_selector("#recent details")
        assert "ASA328" in page.inner_text("#recent")
        page.click("nav a[href='#history']")
        page.wait_for_selector("#history")
        page.locator("#all summary").first.press("Enter")
        page.wait_for_selector("#all details[open] .more")
        assert "Itinerary unavailable" in page.inner_text("#all")
        check("history")
        before = list(requests)
        flight = dict(Title="<img src=x>", Aircraft="Boeing · TEST", Position="0.4 mi", Time="2026-05-01T12:00:00Z", Route="ABC → DEF")
        def load(data):
            page.set_input_files("#file", {"name":"history-v3.json","mimeType":"application/json","buffer":json.dumps(data).encode()})
        load({"Flights":[flight]})
        page.wait_for_selector("#reset")
        assert "<img src=x>" in page.inner_text("#all") and page.locator("#all img").count() == 0
        assert "DEF" not in page.locator("#all").text_content()
        page.fill("#search","zzz")
        assert page.locator("#all details").count() == 0
        load({"Flights":[{}]})
        page.wait_for_selector("#error")
        assert requests == before and "Boeing" not in page.evaluate("JSON.stringify(localStorage)")
        page.click("#reset")
        page.click("nav a[href='#settings']")
        page.select_option("#theme","dark")
        page.click("#defaults")
        page.wait_for_selector("#overview")
        assert page.locator("#recent details").count() == 4
        check("dark")
        assert not errors, errors
        page.close()
        print(f"PASS {width}px")
    browser.close()
server.shutdown()
