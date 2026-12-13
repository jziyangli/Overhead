"""Exercise the built Pages project under its real subpath in a disposable browser."""
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from threading import Thread
import json
import os
import time

from playwright.sync_api import sync_playwright


def navigate(page, destination):
    if page.locator("#menu").is_visible() and not page.locator("#nav").is_visible():
        page.click("#menu")
    page.click(f"nav a[href='#{destination}']")
    page.wait_for_selector("#" + destination)


def check_live(browser, url):
    def notification_context():
        ctx = browser.new_context(geolocation={"latitude":12.345678,"longitude":34.567891},
                                  permissions=["geolocation","notifications"])
        ctx.add_init_script("""window.testBanners = [];
            ServiceWorkerRegistration.prototype.showNotification = async function(title, options) {
                window.testBanners.push({title, ...options});
                document.documentElement.dataset.testBanners = String(window.testBanners.length);
            };""")
        ctx.route("**/*", network)
        return ctx
    polls = []
    before_enrichment = None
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
            route.fulfill(headers=cors, json={"now":time.time()-2,"ac":[aircraft, dict(aircraft,hex="abc124",alt_baro=90000)],"total":2})
        elif req.url == "https://api.adsbdb.com/v0/callsign/TEST123":
            assert "x-api-key" not in req.headers
            assert page.evaluate("JSON.parse(localStorage['overhead.live.history.v1']).pending[0].Callsign") == "TEST123"
            if before_enrichment:
                before_enrichment()
            route.fulfill(headers=cors, json={"response":{"flightroute":{"callsign_icao":"TEST123","callsign_iata":"TT123",
                "airline":{"name":"Test Air"},"origin":{"iata_code":"AAA"},"destination":{"iata_code":"BBB"}}}})
        else:
            route.abort()
            raise AssertionError("Unexpected external request in offline fixture")
    ctx = notification_context()
    page = ctx.new_page()
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.goto(url)
    page.wait_for_selector("#location-form")
    assert not polls
    def setup(tab, *, from_settings=False):
        tab.click("#locate")
        tab.click("#apply-location:enabled")
        if not from_settings:
            navigate(tab, "overview")
            tab.get_by_role("heading", name="Set up monitoring", exact=True).wait_for()
        tab.get_by_role("button", name="Set up aircraft data", exact=True).click()
        tab.locator("#data-form [name=Key]:focus").wait_for()
        tab.fill("#data-form [name=Key]", "fixture-only")
        tab.get_by_role("button", name="Apply data settings").click()
        if from_settings:
            assert not polls and not tab.locator("#monitoring").is_checked()
        else:
            navigate(tab, "overview")
        tab.get_by_role("button", name="Start monitoring", exact=True).click()
    # Resume on a clock that is subsequently corrected backwards. Fresh real flights must still alert.
    page.evaluate("""() => { const clock = Date.now; Date.now = () => clock() + 3600000;
        try { document.dispatchEvent(new Event('resume')); } finally { Date.now = clock; } }""")
    setup(page, from_settings=True)
    page.locator("html[data-test-banners='1']").wait_for(timeout=20000)
    navigate(page, "overview")
    assert page.get_by_role("button", name="Pause monitoring", exact=True).is_visible()
    assert page.workers[0].evaluate("typeof self.overheadReplay") == "undefined"
    banner = page.evaluate("window.testBanners[0]")
    assert banner["title"] == "TEST123 · Test Air TT123 (callsign reference)"
    assert banner["body"] == "Test jet · NTEST · 0.00 mi away · 8000 ft pressure alt. · 220 kt"
    assert len(polls) == 1 and "TEST123" in page.inner_text("#latest-title")
    assert "BBB" not in banner["body"] and "TEST123" in page.inner_text("#live-notice")
    saved = page.evaluate("JSON.stringify(localStorage)")
    assert not any(private in saved for private in ["fixture-only","12.345678","34.567891"])
    navigate(page,"settings")
    page.click("#area-settings summary")
    page.fill("#area-form [name=Radius]","1.5")
    page.get_by_role("button",name="Apply detection area",exact=True).click()
    page.locator("#live-status").filter(has_text="Next check:").wait_for()
    assert page.locator("#monitoring").is_checked() and len(polls) == 1
    page.click("#test-notification")
    page.locator("html[data-test-banners='2']").wait_for()
    assert "(example)" in page.evaluate("window.testBanners[1].body")
    page.evaluate("navigator.serviceWorker.dispatchEvent(new MessageEvent('message',{data:'overhead:live-history'}))")
    page.wait_for_selector("#history")
    assert page.locator("#all details").count() == 1
    other = ctx.new_page()
    other.goto(url + "#live")
    setup(other)
    other.locator("#error").filter(has_text="Another Overhead tab is already monitoring.").wait_for()
    assert other.get_by_role("button", name="Start monitoring", exact=True).is_visible()
    other.close()
    page.locator("#all summary").first.press("Enter")
    assert "Destination unavailable" in page.inner_text("#all") and "Unverified callsign reference: AAA" in page.inner_text("#all")
    page.click("#clear-history")
    assert page.evaluate("document.activeElement.textContent") == "Cancel"
    page.keyboard.press("Escape")
    assert page.locator("#all details").count() == 1
    page.click("#clear-history")
    page.get_by_role("button",name="Clear",exact=True).click()
    page.get_by_text("No flights detected yet.",exact=True).wait_for()
    navigate(page,"overview")
    page.get_by_role("button",name="Pause monitoring").click()
    page.get_by_role("heading",name="Monitoring paused",exact=True).wait_for()
    page.get_by_role("button",name="Resume monitoring").click()
    page.locator("#overview-status").filter(has_text="Next check:").wait_for()
    assert len(polls) == 1 and page.evaluate("window.testBanners.length") == 2
    navigate(page,"settings")
    assert page.locator("#monitoring").is_checked()
    page.uncheck("#monitoring")
    page.reload()
    assert page.input_value("#data-form [name=Key]") == "" and not page.locator("#monitoring").is_checked()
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
    page.select_option("#method","address")
    assert page.locator("#address-help a").is_visible()
    page.fill("#location-form [name=Lat]", "12.345678")
    page.fill("#location-form [name=Lon]", "34.567891")
    page.click("#apply-location")
    page.click("#data-settings summary")
    page.fill("#data-form [name=Key]", "fixture-only")
    page.get_by_role("button",name="Apply data settings").click()
    page.click("#monitoring")
    page.locator("#error").filter(has_text="Could not commit live state.").wait_for()
    assert len(polls) == 1
    page.evaluate("window.allowQuotaWrite = true")
    page.check("#monitoring")
    page.locator("#live-notice").filter(has_text="TEST123").wait_for()
    assert len(polls) == 2 and "In-page alerts only" in page.inner_text("#live-delivery")
    ctx.close()
    # Change delivery eligibility after the encounter is committed but before its notification.
    for reason in ("other-tab", "resume"):
        ctx = notification_context()
        page = ctx.new_page()
        page.goto(url)
        if reason == "other-tab":
            other = ctx.new_page()
            other.goto(url)
            before_enrichment = lambda: other.uncheck("#flight-notifications")
        else:
            before_enrichment = lambda: page.evaluate("document.dispatchEvent(new Event('resume'))")
        setup(page)
        page.locator("#overview-status").filter(has_text="Next check:").wait_for()
        state = page.evaluate("JSON.parse(localStorage['overhead.live.history.v1'])")
        assert len(state["flights"]) == len(state["delivered"]) == 1 and not state["pending"]
        assert page.locator("#live-notice").is_hidden() and not page.evaluate("window.testBanners")
        if reason == "other-tab":
            assert not page.locator("#flight-notifications").is_checked()
            other.check("#flight-notifications")
            page.locator("#flight-notifications:checked").wait_for(state="attached")
        ctx.close()
    print("PASS foreground live monitoring, notification opt-out across tabs, resume and clock correction, privacy, quota and tab lock")


root = Path(__file__).resolve().parents[1] / ".build-tools"
assert not any((root/"pages"/"Overhead"/name).exists() for name in ("demo.js", "sample.json"))
server = ThreadingHTTPServer(("127.0.0.1", 0), partial(SimpleHTTPRequestHandler, directory=root/"pages"))
Thread(target=server.serve_forever, daemon=True).start()
with sync_playwright() as p:
    browser = p.chromium.launch(channel=os.getenv("OVERHEAD_BROWSER_CHANNEL", "chrome"))
    for width in [1280, 820, 390, 320]:
        page = browser.new_page(viewport={"width": width, "height": 920}, color_scheme="light", has_touch=width == 320)
        errors, requests = [], []
        page.on("pageerror", lambda e: errors.append(str(e)))
        page.on("request", lambda req: requests.append(req.url))
        page.goto(f"http://127.0.0.1:{server.server_port}/Overhead/" + ("#demo" if width == 320 else ""))
        page.wait_for_selector("#location-form")
        assert page.url.endswith("#settings")
        assert page.locator('#demo, #replay, a[href="#demo"]').count() == 0
        def check(name):
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), (width,name)
            if os.getenv("OVERHEAD_SCREENSHOTS"):
                page.screenshot(path=root/f"{name}-{width}.png", full_page=True)
        check("settings")
        assert "FlyItalyADSB API key" in page.locator("#location-form").inner_text()
        assert page.locator("#settings h2").all_text_contents() == ["Detection","Notifications","General","About"]
        assert not any(u.endswith("sample.json") for u in requests)
        if width < 700:
            page.click("#menu")
            page.keyboard.press("Escape")
            assert not page.locator("nav").is_visible() and page.locator("#menu").evaluate("n => n === document.activeElement")
        navigate(page,"overview")
        page.get_by_role("button",name="Set monitoring location").click()
        page.wait_for_selector("#settings")
        assert page.locator("#method").evaluate("n => n === document.activeElement")
        page.select_option("#method","manual")
        page.fill("[name=Lat]", "0")
        page.fill("[name=Lon]", "0")
        page.click("#apply-location")
        navigate(page,"overview")
        check("overview")
        page.click("#change-area")
        page.wait_for_selector("#area-form")
        assert page.locator("#area-form [name=Radius]").evaluate("n => n === document.activeElement")
        page.fill("#area-form [name=MinAlt]", "5000")
        page.fill("#area-form [name=MaxAlt]", "2000")
        page.get_by_role("button",name="Apply detection area",exact=True).click()
        assert "must not exceed" in page.inner_text("#area-form output")
        page.fill("#area-form [name=MaxAlt]", "40000")
        page.fill("#area-form [name=Radius]", "0.5")
        page.select_option("[name=AGL]", "site")
        page.fill("[name=Elevation]", "100")
        page.get_by_role("button",name="Apply detection area",exact=True).click()
        page.uncheck("#flight-notifications")
        navigate(page,"overview")
        assert "0.5 mi radius" in page.inner_text("#overview-area") and "above site" in page.inner_text("#overview-range")
        assert "notifications are off" in page.inner_text("#overview-delivery")
        navigate(page,"history")
        page.wait_for_selector("#history")
        assert not page.locator("#all details").count()
        check("history")
        before = list(requests)
        flight = dict(Title="<img src=x>", Aircraft="Boeing · TEST", Position="0.4 mi", Time="2026-05-01T12:00:00Z", Route="ABC → DEF")
        def load(data):
            page.set_input_files("#file", {"name":"history-v3.json","mimeType":"application/json","buffer":json.dumps(data).encode()})
        report = {"Airport":"KSEA","FirstSeen":"2026-04-30T08:00:00Z","LastSeen":"2026-04-30T14:00:00Z"}
        flight2 = dict(flight,Title="Earlier flight",Time="2026-04-30T12:00:00Z",ReportedOrigin=report)
        load({"Flights":[flight2,flight]})
        page.wait_for_selector("#reset")
        assert page.locator("#clear-history").is_disabled()
        page.locator("#all summary").first.press("Enter")
        page.wait_for_selector("#all details[open] .more")
        assert len(page.locator("#all h2").all_text_contents()) == 2
        assert page.locator("#all summary strong").all_text_contents() == ["<img src=x>","Earlier flight"]
        page.locator("#all summary").last.press("Enter")
        assert "Provider-reported departure: KSEA" in page.locator("#all .more").last.inner_text()
        page.evaluate("navigator.clipboard.writeText = async s => { window.fixtureCopy = s; }")
        page.locator("#all .more button").last.click()
        assert "Provider-reported departure: KSEA" in page.evaluate("window.fixtureCopy")
        assert "Departure unavailable · Destination unavailable" in page.inner_text("#all")
        assert "<img src=x>" in page.inner_text("#all") and page.locator("#all img").count() == 0
        assert "DEF" not in page.locator("#all").text_content()
        page.fill("#search","zzz")
        assert page.locator("#all details").count() == 0
        load({"Flights":[{}]})
        page.wait_for_selector("#error")
        assert requests == before and "Boeing" not in page.evaluate("JSON.stringify(localStorage)")
        page.click("#reset")
        load({"Flights":[flight]})
        page.wait_for_selector("#import-info")
        navigate(page,"overview")
        page.get_by_role("link",name="View flight history").click()
        page.get_by_text("No flights detected yet.",exact=True).wait_for()
        assert not page.locator("#import-info").is_visible()
        navigate(page,"settings")
        page.select_option("#theme","dark")
        page.reload()
        page.wait_for_selector("#settings")
        assert page.input_value("#theme") == "dark" and "0.5 mi" in page.inner_text("#area-summary")
        assert page.locator("#location-summary").inner_text() == "Choose a location"
        check("dark")
        if width == 320:
            page.emulate_media(forced_colors="active")
            page.locator("html").evaluate("n => n.style.fontSize = '160%'")
            page.locator("#theme").scroll_into_view_if_needed()
            page.locator("#menu").tap()
            toggle = page.locator("#menu").bounding_box()
            header = page.locator("header").bounding_box()
            assert page.locator("#nav").bounding_box()["y"] >= header["y"] + header["height"] - 0.5
            page.touchscreen.tap(toggle["x"] + toggle["width"]/2, toggle["y"] + toggle["height"] - 2)
            page.locator("#nav").wait_for(state="hidden")
            assert page.url.endswith("#settings")
            navigate(page,"overview")
            check("large-text-contrast")
            assert page.get_by_role("button",name="Set monitoring location").is_visible()
        assert not errors, errors
        page.close()
        print(f"PASS {width}px")
    check_live(browser, f"http://127.0.0.1:{server.server_port}/Overhead/")
    browser.close()
server.shutdown()
