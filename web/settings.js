import { initializeLive } from './live.js';

const $ = id => document.getElementById(id);
const prefKey = 'overhead.live.preferences.v1';
const defaults = {Radius:2, MinAlt:0, MaxAlt:40000, AGL:false, Elevation:0, IncludeUnknown:false,
  Interval:15, Reentry:5, Adaptive:true, EstimatedCrossings:true, Notifications:true};
const number = new Intl.NumberFormat();
function valid(p) {
  const range = (n, low, high) => Number.isFinite(n) && n >= low && n <= high;
  return p && range(p.Radius,.1,50) && range(p.MinAlt,-1500,100000) && range(p.MaxAlt,p.MinAlt,100000) &&
    range(p.Elevation,-1500,30000) && Number.isInteger(p.Interval) && range(p.Interval,10,600) &&
    Number.isInteger(p.Reentry) && range(p.Reentry,1,120) &&
    ['AGL','IncludeUnknown','Adaptive','EstimatedCrossings','Notifications'].every(k => typeof p[k] === 'boolean');
}

function readPrefs() {
  const raw = localStorage.getItem(prefKey);
  if (raw === null) return {...defaults};
  const value = JSON.parse(raw);
  if (!valid(value)) throw Error('Invalid saved detection settings.');
  return value;
}

export function setupMonitoring({showFlights, openHistory, focusSetting, report}) {
  const area = $('area-form'), data = $('data-form'), loc = $('location-form');
  let prefs = {...defaults}, location, candidate, lookup = 0, key = '', running = false, wanted = false;
  let task, revision = 0, storageOK = true, pausedByUser = false;
  try { prefs = readPrefs(); }
  catch { storageOK = false; report('Cannot load saved detection settings. Monitoring is paused to protect your data.'); }
  function feedback(form, text) { form.querySelector('output').textContent = text; }
  for (const form of [loc,area,data]) form.oninput = () => feedback(form, '');
  function status(text) {
    $('overview-status').textContent = $('live-status').textContent = text;
  }
  function idleStatus() {
    if (!location) return 'Choose your monitoring location in Settings.';
    if (!key) return 'Enter your FlyItalyADSB API key in Settings → Aircraft data.';
    return pausedByUser ? 'Monitoring paused.' : 'Ready to start monitoring.';
  }
  function render() {
    const range = `${prefs.Radius} mi radius · ${number.format(prefs.MinAlt)}–${number.format(prefs.MaxAlt)} ft` +
      (prefs.AGL ? ' above site (estimated)' : '');
    $('area-summary').textContent = $('overview-range').textContent = range;
    $('data-summary').textContent = `flyitalyadsb.com · ${prefs.Adaptive ? 'Adaptive · ' : ''}${prefs.Interval} s target`;
    $('location-summary').textContent = $('overview-location').textContent = location?.label ?? 'Choose a location';
    $('overview-area').hidden = !location;
    const setupAction = !location ? 'Set monitoring location' : !key ? $('next-data').textContent : null;
    const startAction = pausedByUser ? 'Resume monitoring' : 'Start monitoring';
    $('monitor-title').textContent = setupAction ? 'Set up monitoring' : running ? 'Monitoring on' : pausedByUser ? 'Monitoring paused' : 'Monitoring off';
    $('monitor-action').textContent = setupAction ?? (running ? 'Pause monitoring' : startAction);
    $('next-monitor').textContent = startAction;
    $('monitoring').checked = running;
    $('next-data').hidden = !location || Boolean(key);
    $('next-monitor').hidden = !location || !key || running;
    $('flight-notifications').checked = prefs.Notifications;
    $('overview-delivery').textContent = prefs.Notifications ? '' : 'Flight notifications are off.';
    $('monitor-action').disabled = $('monitoring').disabled = !storageOK;
  }
  function syncNotifications() {
    let enabled;
    try { enabled = readPrefs().Notifications; }
    catch { enabled = false; report('Cannot read notification preferences. Flight alerts are suppressed; history is still recorded.'); }
    if (enabled !== prefs.Notifications) { prefs.Notifications = enabled; render(); }
    if (!enabled) $('live-notice').hidden = true;
    return enabled;
  }
  window.addEventListener('storage', e => {
    if (e.key === prefKey || e.key === null) syncNotifications();
  });
  const live = initializeLive({showFlights, openHistory, report, status,
    running:value => { running = value; render(); }, notificationsEnabled:syncNotifications});
  function setPrefs(changes) {
    if (!storageOK) { report('Saved settings cannot be read. They have not been replaced.'); return false; }
    let next;
    try {
      next = {...readPrefs(), ...changes};
      if (!valid(next)) { report('Check the detection area, interval and time away. Nothing was changed.'); return false; }
      localStorage.setItem(prefKey, JSON.stringify(next));
    }
    catch { report('Could not save settings. Nothing was changed. Check browser storage.'); return false; }
    // Detection edits apply to this tab's worker; the notification switch is origin-wide.
    prefs = {...prefs, ...changes, Notifications:next.Notifications};
    render();
    return true;
  }
  async function setMonitoring(on) {
    const id = ++revision;
    wanted = on;
    if (running) {
      pausedByUser = !on;
      live.stop();
    }
    await task;
    if (revision !== id) return;
    if (!on) { status(idleStatus()); return; }
    if (!location || !key) {
      wanted = false; render();
      const section = location ? 'data' : 'location';
      focusSetting(section);
      feedback(location ? data : loc, location ? 'Enter your FlyItalyADSB API key, then select Apply data settings.' : 'Apply a monitoring location first.');
      return;
    }
    const {Lat,Lon} = location;
    const {Radius,MinAlt,MaxAlt,EstimatedCrossings,AGL,Elevation,IncludeUnknown,Interval,Adaptive,Reentry} = prefs;
    pausedByUser = false;
    task = live.start({Lat,Lon,Key:key, Filters:{Radius,MinAlt,MaxAlt,EstimatedCrossings},
      Options:{AGL,Elevation,IncludeUnknown,Interval,Adaptive,Reentry}});
    await task;
    if (id === revision) wanted = false;
  }
  function applied() { render(); if (wanted) void setMonitoring(true); }
  $('monitor-action').onclick = () => location ? void setMonitoring(!running) : focusSetting('location');
  $('monitoring').onchange = e => void setMonitoring(e.target.checked);
  $('change-area').onclick = () => focusSetting('area');
  $('next-data').onclick = () => focusSetting('data');
  $('next-monitor').onclick = () => { $('monitoring').focus(); void setMonitoring(true); };
  $('flight-notifications').onchange = e => {
    if (!setPrefs({Notifications:e.target.checked})) render();
    if (!prefs.Notifications) $('live-notice').hidden = true;
  };
  function updateMethod() {
    lookup++; candidate = null;
    const manual = $('method').value !== 'device';
    $('address-help').hidden = $('method').value !== 'address';
    $('coordinates').hidden = !manual; $('locate').hidden = manual;
    loc.elements.Lat.disabled = loc.elements.Lon.disabled = !manual;
    $('apply-location').disabled = !manual;
    $('candidate').textContent = '';
  }
  $('method').onchange = updateMethod;
  $('locate').onclick = () => {
    candidate = null; $('apply-location').disabled = true;
    if (!navigator.geolocation) { $('candidate').textContent = 'Device location unavailable. Choose Enter coordinates.'; return; }
    const id = ++lookup;
    $('candidate').textContent = 'Looking up location…';
    navigator.geolocation.getCurrentPosition(({coords}) => {
      if (id !== lookup || $('settings').hidden) return;
      candidate = {Lat:coords.latitude,Lon:coords.longitude,label:'Device location'};
      $('candidate').textContent = `${coords.latitude.toFixed(5)}, ${coords.longitude.toFixed(5)}`;
      $('apply-location').disabled = false;
    }, () => {
      if (id === lookup) $('candidate').textContent = 'Location unavailable or not permitted. Choose Enter coordinates instead.';
    }, {timeout:15000, maximumAge:0});
  };
  loc.onsubmit = e => {
    e.preventDefault();
    if ($('method').value !== 'device') {
      const Lat = loc.elements.Lat.valueAsNumber, Lon = loc.elements.Lon.valueAsNumber;
      location = {Lat,Lon,label:`${Lat.toFixed(4)}, ${Lon.toFixed(4)}`};
    } else if (candidate) location = candidate;
    else return;
    feedback(loc, 'Location applied for this tab.');
    if (!running) status(idleStatus());
    applied();
  };
  for (const k of ['Radius','MinAlt','MaxAlt','Elevation']) area.elements[k].value = prefs[k];
  area.elements.IncludeUnknown.checked = prefs.IncludeUnknown;
  area.elements.AGL.value = prefs.AGL ? 'site' : 'reported';
  function elevation() {
    $('elevation').hidden = area.elements.Elevation.disabled = area.elements.AGL.value !== 'site';
  }
  area.elements.AGL.onchange = elevation;
  area.onsubmit = e => {
    e.preventDefault();
    const f = area.elements;
    if (f.MinAlt.valueAsNumber > f.MaxAlt.valueAsNumber) { feedback(area, 'Minimum altitude must not exceed maximum altitude.'); f.MinAlt.focus(); return; }
    if (setPrefs({Radius:f.Radius.valueAsNumber, MinAlt:f.MinAlt.valueAsNumber, MaxAlt:f.MaxAlt.valueAsNumber,
      IncludeUnknown:f.IncludeUnknown.checked, AGL:f.AGL.value === 'site', Elevation:f.Elevation.disabled ? prefs.Elevation : f.Elevation.valueAsNumber})) {
      feedback(area, 'Detection area saved.'); applied();
    }
  };
  for (const k of ['Interval','Reentry']) data.elements[k].value = prefs[k];
  for (const k of ['Adaptive','EstimatedCrossings']) data.elements[k].checked = prefs[k];
  data.onsubmit = e => {
    e.preventDefault();
    const f = data.elements, nextKey = f.Key.value.trim();
    if (!nextKey) { feedback(data, 'Enter a FlyItalyADSB key.'); return; }
    if (setPrefs({Interval:f.Interval.valueAsNumber, Reentry:f.Reentry.valueAsNumber,
      Adaptive:f.Adaptive.checked, EstimatedCrossings:f.EstimatedCrossings.checked})) {
      key = nextKey; feedback(data, 'Data settings saved. The key stays in this tab.');
      if (!running) status(idleStatus());
      applied();
    }
  };
  window.addEventListener('pagehide', () => {
    ++revision; wanted = false; pausedByUser = false; key = ''; location = null; loc.reset(); data.elements.Key.value = ''; updateMethod(); render();
    status(idleStatus());
  });
  updateMethod(); elevation(); render(); status(idleStatus());
  return {clearHistory:live.clearHistory, leaveSettings:() => {
    lookup++;
    if ($('candidate').textContent === 'Looking up location…') $('candidate').textContent = '';
  }};
}
