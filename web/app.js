import { initializeLive } from './live.js';

const $ = id => document.getElementById(id);
const form = $('filters');
const number = new Intl.NumberFormat('en-US');
const time = new Intl.DateTimeFormat(undefined, {hour:'numeric', minute:'2-digit', timeZone:'America/Los_Angeles'});
const local = new Intl.DateTimeFormat(undefined, {dateStyle:'medium', timeStyle:'short'});
let demo = [], imported = null, timer = null, count = 0, snapshots;
let pending = false, editing = false;

function error(message = '') {
  $('error').textContent = message;
  $('error').hidden = !message;
}
function read(key) {
  try { return JSON.parse(localStorage.getItem('overhead.v1.' + key)); }
  catch { return null; }
}
function save(key, value) {
  try { localStorage.setItem('overhead.v1.' + key, JSON.stringify(value)); }
  catch { error('Browser storage unavailable. Changes apply to this tab only.'); }
}
function theme(value) {
  $('theme').value = ['light','dark'].includes(value) ? value : 'system';
  document.documentElement.style.colorScheme = $('theme').value === 'system' ? 'light dark' : value;
}
theme(read('theme'));
$('theme').onchange = () => { theme($('theme').value); save('theme', $('theme').value); };

function element(tag, content, className = '') {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = content;
  return node;
}

// Treat imported fields as untrusted text. Never promote Route or legacy Full into an itinerary.
class FlightList extends HTMLElement {
  show(flights, localTime = false, empty = 'No flights match these filters.') {
    const expanded = new Set([...this.querySelectorAll('details[open]')].map(d => d.dataset.key));
    const rows = flights.map(f => {
      const row = document.createElement('details');
      row.dataset.key = f.EncounterId || f.Time + f.Title;
      row.open = expanded.has(row.dataset.key);
      const summary = document.createElement('summary');
      const glyph = element('span', '', 'glyph');
      glyph.innerHTML = '<svg aria-hidden="true"><use href="#plane"/></svg>';
      const name = element('span', '', 'identity');
      name.append(element('strong', f.Title), element('small', f.Aircraft));
      const stamp = new Date(f.Time);
      const when = element('time', localTime ? local.format(stamp) : time.format(stamp) + ' PT');
      summary.append(glyph, name, element('span', f.Position, 'position'), when);
      const more = element('div', '', 'more');
      for (const [label, value] of [['Callsign',f.Callsign],['Registration',f.Registration],['Aircraft ID',f.AircraftId]]) {
        if (typeof value === 'string' && value) more.append(element('span',label + ' · ' + value));
      }
      more.append(element('span', f.InferredOrigin ? 'Inferred departure: ' + f.InferredOrigin + ' · Destination unavailable' : 'Itinerary unavailable'));
      if (f.Route && f.Route !== 'Route unavailable') more.append(element('span', 'Unverified callsign reference: ' + f.Route));
      row.append(summary, more);
      return row;
    });
    this.replaceChildren(...(rows.length ? rows : [element('p', empty, 'empty')]));
  }
}
customElements.define('flight-list', FlightList);
initializeLive();

function historyList() {
  const query = $('search').value.trim().toLowerCase();
  const source = imported ?? demo;
  $('all').show(source.filter(f => [f.Title,f.Aircraft,f.Registration,f.Callsign].join(' ').toLowerCase().includes(query)), imported !== null);
  $('source').textContent = imported ? 'Windows history' : 'Seattle demo';
  $('caption').textContent = imported ? imported.length + ' saved flights · Local time' : 'Simulated flights · May 14, 2026';
  $('reset').hidden = !imported;
}

function stop() {
  clearInterval(timer);
  timer = null;
  $('replay').querySelector('span').textContent = 'Replay flights';
  $('replay').querySelector('use').setAttribute('href','#play');
}
function overview() {
  $('recent').show(demo.slice(demo.length - count).slice(0, 4));
  $('status').textContent = count + (count === 1 ? ' detection' : ' detections') + ' · May 14, 2026';
  $('replay').disabled = pending;
  $('replay').hidden = demo.length < 2;
}
$('replay').onclick = () => {
  if (timer) { stop(); count = demo.length; overview(); return; }
  count = 1;
  overview();
  if (count === demo.length) return;
  $('replay').querySelector('span').textContent = 'End replay';
  $('replay').querySelector('use').setAttribute('href','#clock');
  timer = setInterval(() => {
    count++;
    overview();
    if (count >= demo.length) stop();
  }, 1800);
};
function navigate(event) {
  const page = ['#settings','#history','#live'].includes(location.hash) ? location.hash.slice(1) : 'overview';
  stop();
  count = demo.length;
  if (page === 'history') historyList();
  if (page !== 'settings') editing = false;
  if (page === 'overview' && snapshots && !pending) overview();
  for (const section of document.querySelectorAll('main section')) section.hidden = section.id !== page;
  for (const link of document.querySelectorAll('nav a')) {
    if (link.hash === '#' + page) link.setAttribute('aria-current','page');
    else link.removeAttribute('aria-current');
  }
  const title = $(page).querySelector('h1');
  if (event) title.focus({preventScroll:true});
  window.scrollTo(0,0);
}
window.onhashchange = navigate;
navigate();
$('search').oninput = historyList;
$('open').onclick = () => $('file').click();
$('reset').onclick = () => {
  imported = null;
  $('search').value = '';
  error();
  historyList();
};
$('file').onchange = async () => {
  const file = $('file').files[0];
  if (!file) return;
  $('file').value = '';
  try {
    if (file.size > 8 * 1024 * 1024) throw Error();
    const { Flights } = JSON.parse(await file.text());
    if (!Array.isArray(Flights) || Flights.length > 200 || Flights.some(f =>
      !['Title','Aircraft','Position','Time'].every(k => typeof f?.[k] === 'string' && f[k].length < 2048)
      || ['Registration','Callsign','AircraftId'].some(k => f[k] != null && (typeof f[k] !== 'string' || f[k].length > 256))
      || !Number.isFinite(Date.parse(f.Time)))) throw Error();
    imported = Flights.map(({Title,Aircraft,Position,Time,Registration,Callsign,AircraftId}) =>
      ({Title,Aircraft,Position,Time,Registration,Callsign,AircraftId})).sort((a,b) => Date.parse(b.Time)-Date.parse(a.Time));
    $('search').value = '';
    historyList();
    error();
  } catch { error('Could not open this file. Choose a valid Overhead history-v3.json file under 8 MB.'); }
};

const worker = new Worker('./worker.js');
function busy(value) {
  pending = value;
  for (const field of form.elements) field.disabled = value;
}
function calculate(filters) {
  error();
  busy(true);
  worker.postMessage({Filters:filters, Snapshots:snapshots});
}
worker.onerror = () => error('Could not load the detection engine. Reload to try again.');
worker.onmessage = ({data}) => {
  busy(false);
  if (data.Error) {
    if (!editing && read('filters') && !demo.length && !retried) {
      retried = true;
      calculate(null);
      return;
    }
    error(data.Error);
    return;
  }
  const f = data.Filters;
  for (const key of ['Radius','MinAlt','MaxAlt']) form.elements[key].value = f[key];
  form.elements.EstimatedCrossings.checked = f.EstimatedCrossings;
  $('area').textContent = f.Radius + ' mi radius · ' + number.format(f.MinAlt) + '–' + number.format(f.MaxAlt) + ' ft';
  demo = data.Flights.reverse();
  count = demo.length;
  overview();
  historyList();
  if (retried) {
    save('filters',f);
    error('Saved settings were invalid. Restored the default detection area.');
    retried = false;
  }
  if (editing) {
    save('filters',f);
    editing = false;
    location.hash = 'overview';
  }
};
form.onsubmit = event => {
  event.preventDefault();
  const fields = form.elements;
  editing = true;
  calculate({Radius:fields.Radius.valueAsNumber, MinAlt:fields.MinAlt.valueAsNumber,
    MaxAlt:fields.MaxAlt.valueAsNumber, EstimatedCrossings:fields.EstimatedCrossings.checked});
};
$('defaults').onclick = () => { editing = true; calculate(null); };
let retried = false;
busy(true);
try {
  const response = await fetch('./sample.json');
  if (!response.ok) throw Error();
  snapshots = await response.json();
  calculate(read('filters'));
} catch { error('The Seattle demo could not load. Reload to try again.'); }
