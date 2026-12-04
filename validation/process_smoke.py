"""Offline end-to-end worker smoke test; no real location, credentials or live APIs.
Usage: python validation/process_smoke.py /path/to/worker[.exe]
"""
import datetime as dt
import json
import os
from pathlib import Path
import queue
import subprocess
import sys
import tempfile
import threading
import time

exe = str(Path(sys.argv[1]).resolve())
now = dt.datetime.now(dt.timezone.utc)
iso = lambda t: t.isoformat().replace('+00:00', 'Z')
with tempfile.TemporaryDirectory(prefix='overhead-smoke-') as root:
    env = dict(os.environ, APPDATA=root, XDG_CONFIG_HOME=root)
    data = Path(root) / 'Overhead'
    data.mkdir()
    config = {'Configured': True, 'Enabled': True, 'Lat': 0, 'Lon': 0, 'Radius': 2,
              'Interval': 180, 'Provider': 'adsb.lol', 'MaxAlt': 40000, 'Reentry': 5}
    (data / 'settings.json').write_text(json.dumps(config), encoding='utf-8')
    path = data / 'presence-v1.json'
    state = {'Version': 2, 'Lat': 0, 'Lon': 0, 'Tracker': {'Aircraft': {}},
             'RetryUntil': iso(now + dt.timedelta(hours=1)), 'RetryProvider': 'adsb.lol',
             'Pending': [{'Time': iso(now - dt.timedelta(minutes=5)), 'Sample': {'hex': 'abc123', 'flight': 'DAL881',
                          'desc': 'Boeing 737-900', 'r': 'N123XX', 'Distance': 1.2, 'Alt': 7500, 'AltBasis': 'pressure alt.'},
                          'Detail': {'Route': {'callsign_iata': 'DL881', 'airline': {'name': 'Delta Air Lines'},
                                    'origin': {'iata_code': 'LAX'}, 'destination': {'iata_code': 'CVG'}}}}]}
    path.write_text(json.dumps(state), encoding='utf-8')
    def launch():
        p = subprocess.Popen([exe], env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                             text=True, encoding='utf-8', bufsize=1)
        messages = queue.Queue()
        def read():
            for line in p.stdout:
                messages.put(json.loads(line))
        threading.Thread(target=read, daemon=True).start()
        return p, messages
    def until(q, kind):
        deadline = time.monotonic()+5
        while time.monotonic()<deadline:
            m=q.get(timeout=max(0.01,deadline-time.monotonic()))
            if m['Kind']==kind: return m
        raise AssertionError(f'No {kind} message')
    def stop(p):
        p.stdin.close()
        try: assert p.wait(timeout=5)==0, p.stderr.read()
        finally:
            if p.poll() is None: p.kill(); p.wait()
            p.stdout.close();p.stderr.close()
    p,q=launch()
    try:
        assert 'cooldown' in until(q,'status')['Status'].lower()
        f=until(q,'event')['Event']
        assert f['Route']=='LAX → CVG (route lookup)', f
        assert ' · ' in f['Aircraft'] and f['AircraftId']=='abc123'
        assert f['EncounterId'].startswith('abc123:')
        print('PASS: real subprocess emits a UTF-8 persisted encounter during rate-limit cooldown')
    finally:
        # Terminate the worker before an ACK, as with an abrupt process crash.
        p.kill()
        p.wait(timeout=5)
        p.stdin.close()
        p.stdout.close()
        p.stderr.close()
    p,q=launch()
    try:
        replay=until(q,'event')['Event']
        assert replay['EncounterId']==f['EncounterId']
        p.stdin.write(json.dumps({'Ack': replay['EncounterId']})+'\n');p.stdin.flush()
        deadline=time.monotonic()+5
        while time.monotonic()<deadline:
            if not json.loads(path.read_text(encoding='utf-8')).get('Pending'): break
            time.sleep(.05)
        assert not json.loads(path.read_text(encoding='utf-8')).get('Pending')
        print('PASS: interrupted delivery replays the identical ID and ACK persists removal')
    finally: stop(p)
    p,q=launch()
    try:
        until(q,'status')
        try:
            m=q.get(timeout=.5)
            assert m['Kind']!='event', m
        except queue.Empty: pass
        print('PASS: acknowledged encounter is not replayed after restart')
    finally: stop(p)
    path.write_text('{bad JSON', encoding='utf-8')
    p,q=launch()
    try:
        assert 'could not be read' in until(q,'fatal')['Status']
        assert path.read_text(encoding='utf-8')=='{bad JSON'
        print('PASS: corrupt journal stops monitoring without overwriting original data')
    finally: stop(p)
