const $ = id => document.getElementById(id);
const historyKey = 'overhead.live.history.v1', quotaKey = 'overhead.live.quota.v1';
const lockName = 'overhead.live.monitor.v1';

function stored(key) {
  const raw = localStorage.getItem(key);
  if (raw === null) return null;
  const value = JSON.parse(raw);
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw Error('Invalid saved live data.');
  return value;
}
function history() {
  const h = stored(historyKey) ?? {area:'', tracker:{}, flights:[], delivered:[], pending:[]};
  if (typeof h.area !== 'string' || !h.tracker || !Array.isArray(h.flights) || !Array.isArray(h.delivered) ||
      !Array.isArray(h.pending) || h.delivered.some(id => typeof id !== 'string') ||
      [...h.flights, ...h.pending].some(f => !f?.EncounterId || typeof f.Title !== 'string' || !Number.isFinite(Date.parse(f.Time)))) {
    throw Error('Invalid saved live history.');
  }
  return h;
}
function display(h) {
  $('live-list').show(h.flights, true, 'No live encounters recorded.');
}
function fresh(f) {
  const age = Date.now() - Date.parse(f.Time);
  return age >= -30000 && age < 60000;
}
function body(f) {
  return [f.InferredOrigin && 'Inferred departure: ' + f.InferredOrigin, f.Aircraft + ' · ' + f.Position].filter(Boolean).join('\n');
}
async function areaId(lat, lon) {
  const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(JSON.stringify([lat, lon])));
  return Array.from(new Uint8Array(bytes), x => x.toString(16).padStart(2, '0')).join('');
}

export function initializeLive() {
  const form = $('live-form'), fields = form.elements;
  const status = text => { $('live-status').textContent = text; };
  const delivery = text => { $('live-delivery').textContent = text; };
  let active, registration, locationRequest = 0, noticeExpiry, resumed = 0;
  const banners = [];
  function refreshHistory() {
    try { display(history()); }
    catch { status('Cannot read live history. The saved data has not been replaced.'); }
  }
  refreshHistory();
  window.addEventListener('storage', e => { if (e.key === historyKey) refreshHistory(); });
  const systemSupported = 'Notification' in window && 'serviceWorker' in navigator;
  document.addEventListener('resume', () => { resumed = Date.now(); $('live-notice').hidden = true; });
  function deliveryState() {
    const state = systemSupported ? Notification.permission : 'unavailable';
    $('live-notifications').disabled = state !== 'default';
    delivery(state === 'granted' ? 'System notifications allowed.' :
      state === 'denied' ? 'System notifications blocked in browser settings. Alerts still appear here.' :
      state === 'unavailable' ? 'System notifications unavailable in this browser. Alerts still appear here.' :
      'In-page alerts only. Enable system notifications to also receive a banner.');
  }
  deliveryState();
  $('live-notifications').onclick = async () => {
    try { await Notification.requestPermission(); deliveryState(); }
    catch { delivery('Could not request notification permission. Alerts still appear here.'); }
  };
  navigator.serviceWorker?.addEventListener('message', e => {
    if (e.data === 'overhead:live-history') location.hash = 'live';
  });
  async function notify(f, run) {
    const current = () => fresh(f) && Date.parse(f.Time) >= resumed && active === run;
    if (!current()) return;
    $('live-notice').textContent = 'Live · ' + f.Title + '\n' + body(f);
    $('live-notice').hidden = false;
    clearTimeout(noticeExpiry);
    noticeExpiry = setTimeout(() => { $('live-notice').hidden = true; }, Math.min(Date.parse(f.Time) - Date.now() + 60000, 60000));
    if (!systemSupported || Notification.permission !== 'granted') return;
    try {
      registration ??= navigator.serviceWorker.register('./notifications.js').then(() => navigator.serviceWorker.ready);
      const sw = await registration;
      if (!current()) return;
      const now = performance.now();
      while (banners.length && now - banners[0] >= 15000) banners.shift();
      const silent = banners.length >= 3;
      if (!silent) banners.push(now);
      await sw.showNotification(f.Title, {body:body(f), icon:'./Overhead.ico', tag:f.EncounterId, ...(silent && {silent:true})});
    } catch {
      registration = null;
      delivery('System notification could not be displayed. The encounter is in live history.');
    }
  }

  $('locate').onclick = () => {
    if (!navigator.geolocation) { status('Device location unavailable. Enter coordinates instead.'); return; }
    const id = ++locationRequest;
    status('Requesting device location…');
    navigator.geolocation.getCurrentPosition(({coords}) => {
      if (id !== locationRequest) return;
      fields.Lat.value = coords.latitude;
      fields.Lon.value = coords.longitude;
      status('Location ready. Nothing is sent until you start monitoring.');
    }, () => {
      if (id === locationRequest) status('Location unavailable or not permitted. Enter coordinates instead.');
    }, {timeout:15000, maximumAge:0});
  };
  function controls(running) {
    $('live-fields').disabled = $('live-start').disabled = $('live-clear').disabled = running;
    $('live-stop').disabled = !running;
  }
  if (!navigator.locks || !crypto.subtle) {
    $('live-start').disabled = $('live-clear').disabled = true;
    status('Live monitoring needs a secure browser with Web Locks support.');
    return;
  }
  $('live-clear').onclick = async () => {
    try {
      await navigator.locks.request(lockName, {ifAvailable:true}, lock => {
        if (!lock) { status('Stop the active live tab before clearing visible flights.'); return; }
        const h = history();
        h.flights = [];
        h.pending = [];
        localStorage.setItem(historyKey, JSON.stringify(h));
        display(h);
        $('live-notice').hidden = true;
        status('Visible live history cleared. Duplicate protection is retained.');
      });
    } catch { status('Could not clear live history. Check browser storage.'); }
  };

  async function monitor(run, input) {
    const area = await areaId(input.Lat, input.Lon);
    if (run.signal.aborted) return;
    let h = history();
    const quota = stored(quotaKey);
    if (quota && (!quota.Budget || typeof quota.Next !== 'string' || !Number.isInteger(quota.Failures))) {
      throw Error('Invalid saved request budget. Monitoring stopped without polling.');
    }
    input.Tracker = h.area === area ? h.tracker : {};
    input.Quota = quota ?? {};
    const worker = new Worker('./worker.js');
    function finishDelivery(enriched = []) {
      if (!h.pending.length) return;
      const byId = new Map(enriched.map(f => [f.EncounterId, f]));
      const ready = h.area === area ? h.pending.map(f => byId.get(f.EncounterId) ?? f) : [];
      const next = {...h, pending:[], flights:h.flights.map(f => byId.get(f.EncounterId) ?? f)};
      localStorage.setItem(historyKey, JSON.stringify(next));
      h = next;
      display(h);
      for (const f of ready) void notify(f, run);
    }
    await new Promise((resolve, reject) => {
      let timer, deadline, op, last = 'Monitoring started.';
      function finish(err) {
        clearTimeout(timer);
        clearTimeout(deadline);
        worker.terminate();
        run.signal.removeEventListener('abort', stop);
        if (err) reject(err); else resolve();
      }
      const stop = () => finish();
      run.signal.addEventListener('abort', stop, {once:true});
      function send(operation, arg) {
        op = operation;
        deadline = setTimeout(() => finish(Error('Flight engine did not respond. Monitoring stopped.')), 30000);
        worker.postMessage({live:op, input:arg});
      }
      worker.onerror = e => { e.preventDefault(); finish(Error('Flight engine stopped unexpectedly.')); };
      worker.onmessage = ({data}) => {
        clearTimeout(deadline);
        if (run.signal.aborted) return;
        if (data.Error) { finish(Error(data.Error)); return; }
        try {
          if (op === 'start' || op === 'enrich') { finishDelivery(data.Flights); send('reserve'); return; }
          if (op === 'reserve') {
            if (data.Reserved) {
              // Fail closed on storage failure; no provider request before this write.
              localStorage.setItem(quotaKey, JSON.stringify(data.Quota));
              status('Checking live aircraft…');
              send('poll');
            } else {
              const next = new Date(Date.now() + data.WaitMS).toLocaleTimeString();
              status(last + ' Next check: ' + next + '.');
              timer = setTimeout(() => send('reserve'), Math.max(50, Math.min(data.WaitMS, 3600000)));
            }
            return;
          }
          localStorage.setItem(quotaKey, JSON.stringify(data.Quota));
          last = data.Status;
          if (data.Tracker) {
            const ids = new Set(h.delivered);
            const flights = [];
            for (const f of data.Flights ?? []) {
              if (!ids.has(f.EncounterId)) { ids.add(f.EncounterId); flights.push(f); }
            }
            const next = {area, tracker:data.Tracker, flights:[...flights].reverse().concat(h.flights).slice(0,200),
              delivered:[...ids].slice(-10000), pending:flights};
            // Preserve the encounter even if the tab closes during enrichment.
            localStorage.setItem(historyKey, JSON.stringify(next));
            h = next;
            display(h);
            if (flights.length) { send('enrich'); return; }
          }
          send('reserve');
        } catch { finish(Error('Could not commit live state. Monitoring stopped; check browser storage.')); }
      };
      send('start', input);
      input.Key = '';
    });
  }
  form.onsubmit = async event => {
    event.preventDefault();
    if (active) return;
    if (fields.MinAlt.valueAsNumber > fields.MaxAlt.valueAsNumber) {
      status('Minimum altitude must not exceed maximum altitude.'); fields.MinAlt.focus(); return;
    }
    const run = new AbortController();
    active = run;
    locationRequest++;
    controls(true);
    $('live-notice').hidden = true;
    status('Starting live monitoring…');
    try {
      await navigator.locks.request(lockName, {ifAvailable:true}, async lock => {
        if (!lock) throw Error('Another Overhead tab is already monitoring.');
        if (run.signal.aborted) return;
        const input = {Lat:fields.Lat.valueAsNumber, Lon:fields.Lon.valueAsNumber, Key:fields.Key.value.trim(),
          Filters:{Radius:fields.Radius.valueAsNumber, MinAlt:fields.MinAlt.valueAsNumber,
            MaxAlt:fields.MaxAlt.valueAsNumber, EstimatedCrossings:fields.EstimatedCrossings.checked}};
        fields.Key.value = '';
        await monitor(run, input);
      });
      status('Monitoring stopped.');
    } catch (e) {
      status(e instanceof SyntaxError ? 'Damaged live storage. Monitoring stopped without replacing it.' :
        e instanceof DOMException ? 'Live monitoring unavailable. Check browser permissions and storage.' : e.message);
    } finally { active = null; controls(false); }
  };
  $('live-stop').onclick = () => active?.abort();
  window.addEventListener('pagehide', () => { locationRequest++; active?.abort(); fields.Key.value = ''; });
}
