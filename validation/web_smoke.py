"""Exercise the built Pages project under its real subpath in a disposable browser."""
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from threading import Thread
import json
import os
import time

from playwright.sync_api import sync_playwright


def check_live(browser, url):
    ctx = browser.new_context(geolocation={"latitude":12.345678,"longitude":34.567891},
                              permissions=["geolocation","notifications"])
    ctx.add_init_script("""window.testBanners = [];
        ServiceWorkerRegistration.prototype.showNotification = async function(title, options) {
            window.testBanners.push({title, ...options});
            document.documentElement.dataset.testBanners = String(window.testBanners.length);
        };""")
    polls = []
    def network(route):
        req = route.request
        cors = {"Access-Control-Allow-Origin":"*", "Access-Control-Allow-Headers":"x-api-key",
                "Access-Control-Allow-Methods":"GET, OPTIONS"}
        if req.url.startswith(url):
            route.continue_()
        elif req.method == "OPTIONS":
            route.fulfill(status=204, headers=cors)
        elif req.url.startswith("https://api.flyitalyadsb.com/api/aircraft/v2/point/"):
            polls.append(req.url)
            assert req.headers.get("x-api-key") == "fixture-only"
            aircraft = dict(hex="abc123", flight="TEST123", desc="Test jet", r="NTEST",
                            alt_baro=8000, gs=220, lat=12.345678, lon=34.567891, seen_pos=0)
            route.fulfill(headers=cors, json={"now":time.time(),"ac":[aircraft, dict(aircraft,hex="abc124",alt_baro=90000)],"total":2})
        elif req.url == "https://api.adsbdb.com/v0/callsign/TEST123":
            assert "x-api-key" not in req.headers
            assert page.evaluate("JSON.parse(localStorage['overhead.live.history.v1']).pending[0].Callsign") == "TEST123"
            route.fulfill(headers=cors, json={"response":{"flightroute":{"callsign_icao":"TEST123","callsign_iata":"TT123",
                "airline":{"name":"Test Air"},"origin":{"iata_code":"AAA"},"destination":{"iata_code":"BBB"}}}})
        else:
            route.abort()
            raise AssertionError("Unexpected external request in offline fixture")
    ctx.route("**/*", network)
    page = ctx.new_page()
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.goto(url + "#live")
    page.wait_for_selector("#live-form")
    assert not polls
    def start(tab):
        tab.click("#locate")
        tab.get_by_text("Location ready.", exact=False).wait_for()
        tab.fill("#live-form [name=Key]", "fixture-only")
        tab.click("#live-start")
    start(page)
    page.locator("html[data-test-banners='1']").wait_for(timeout=20000)
    banner = page.evaluate("window.testBanners[0]")
    assert banner["title"] == "TEST123 · Test Air TT123 (callsign reference)"
    assert banner["body"] == "Test jet · NTEST · 0.00 mi away · 8000 ft pressure alt. · 220 kt"
    assert len(polls) == 1 and page.locator("#live-list details").count() == 1
    assert "BBB" not in banner["body"] and "TEST123" in page.inner_text("#live-notice")
    saved = page.evaluate("JSON.stringify(localStorage)")
    assert not any(private in saved for private in ["fixture-only","12.345678","34.567891"])
    other = ctx.new_page()
    other.goto(url + "#live")
    start(other)
    other.get_by_text("Another Overhead tab is already monitoring.").wait_for()
    other.close()
    page.click("#live-stop")
    page.locator("#live-start:enabled").wait_for()
    page.reload()
    assert page.input_value("#live-form [name=Key]") == ""
    page.wait_for_selector("#live-list details")
    page.click("#live-clear")
    page.get_by_text("No live encounters recorded.").wait_for()
    start(page)
    page.locator("#live-status").filter(has_text="Next check:").wait_for()
    assert len(polls) == 1 and not page.evaluate("window.testBanners.length")
    page.click("#live-stop")
    assert not errors, errors
    ctx.close()

    ctx = browser.new_context()
    ctx.route("**/*", network)
    ctx.add_init_script("""const save = Storage.prototype.setItem;
        Storage.prototype.setItem = function(k, v) {
            if (k === 'overhead.live.quota.v1' && !window.allowQuotaWrite) throw Error('fixture storage failure');
            return save.call(this, k, v);
        };""")
    page = ctx.new_page()
    page.goto(url + "#live")
    page.fill("#live-form [name=Lat]", "12.345678")
    page.fill("#live-form [name=Lon]", "34.567891")
    page.fill("#live-form [name=Key]", "fixture-only")
    page.click("#live-start")
    page.get_by_text("Could not commit live state.", exact=False).wait_for()
    assert len(polls) == 1
    page.evaluate("window.allowQuotaWrite = true")
    page.fill("#live-form [name=Key]", "fixture-only")
    page.click("#live-start")
    page.locator("#live-notice").filter(has_text="TEST123").wait_for()
    assert len(polls) == 2 and "In-page alerts only" in page.inner_text("#live-delivery")
    ctx.close()
    print("PASS foreground live monitoring, native notification payload, privacy, quota and tab lock")


root = Path(__file__).resolve().parents[1] / ".build-tools"
server = ThreadingHTTPServer(("127.0.0.1", 0), partial(SimpleHTTPRequestHandler, directory=root/"pages"))
Thread(target=server.serve_forever, daemon=True).start()
with sync_playwright() as p:
    browser = p.chromium.launch(channel=os.getenv("OVERHEAD_BROWSER_CHANNEL", "chrome"))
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
        page.fill("#filters [name=MinAlt]", "5000")
        page.fill("#filters [name=MaxAlt]", "2000")
        page.click("#apply")
        page.wait_for_selector("#error", timeout=3000)
        page.fill("#filters [name=MaxAlt]", "40000")
        page.fill("#filters [name=Radius]", "0.5")
        page.uncheck("#filters [name=EstimatedCrossings]")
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
        page.click("nav a[href='#live']")
        page.wait_for_selector("#live-form")
        check("live")
        assert not errors, errors
        page.close()
        print(f"PASS {width}px")
    check_live(browser, f"http://127.0.0.1:{server.server_port}/Overhead/")
    browser.close()
server.shutdown()
