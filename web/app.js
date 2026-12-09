import { setupMonitoring } from './settings.js';
import { setupDemo } from './demo.js';

const $ = id => document.getElementById(id);
const stamp = new Intl.DateTimeFormat(undefined, {dateStyle:'medium',timeStyle:'short'});
function report(text) {
  $('error').textContent = text; $('error').hidden = !text;
  if (text) $('error').scrollIntoView({block:'nearest'});
}
function element(tag, text) {
  const node = document.createElement(tag); node.textContent = text; return node;
}
function airport(s) {
  return typeof s === 'string' && /^[a-z0-9]{3,5}$/i.test(s) && /[a-z]/i.test(s) && !/^(ZZZZ|UNK|XXX)$/i.test(s) ? s.toUpperCase() : '';
}
function departure(f) {
  const inferred = airport(f.InferredOrigin), report = f.ReportedOrigin;
  if (!report) return inferred ? `Inferred departure: ${inferred}` : '';
  const code = airport(report.Airport), at = Date.parse(f.Time);
  return code && (!inferred || inferred === code) && typeof report.FirstSeen === 'string' && typeof report.LastSeen === 'string' &&
    Date.parse(report.FirstSeen) < at && at < Date.parse(report.LastSeen)
    ? `Provider-reported departure: ${code}` : '';
}
class FlightList extends HTMLElement {
  show(items, demo = false, empty = 'No flights detected yet.') {
    const expanded = new Set([...this.querySelectorAll('details[open]')].map(d => d.dataset.key));
    const focused = this.contains(document.activeElement) ? document.activeElement : null;
    const focusKey = focused?.closest('details')?.dataset.key;
    const tz = demo ? {timeZone:'America/Los_Angeles'} : {};
    const day = new Intl.DateTimeFormat(undefined,{dateStyle:'full',...tz});
    const time = new Intl.DateTimeFormat(undefined,{timeStyle:'short',...tz});
    const rows = [], sorted = [...items].sort((a,b) => Date.parse(b.Time)-Date.parse(a.Time));
    let lastDay, restore;
    for (const f of sorted) {
      const date = new Date(f.Time), dateLabel = day.format(date);
      if (dateLabel !== lastDay) { rows.push(element('h2',dateLabel)); lastDay = dateLabel; }
      const entry = document.createElement('details'), summary = document.createElement('summary');
      entry.dataset.key = f.EncounterId || `${f.Time}:${f.Title}`; entry.open = expanded.has(entry.dataset.key);
      const label = document.createElement('span');
      label.append(element('strong',f.Title), element('small',f.Position));
      const when = element('time',time.format(date) + (demo ? ' PT' : '')); when.dateTime = f.Time;
      summary.append(label,when);
      const more = document.createElement('div'); more.className = 'more';
      const origin = departure(f);
      const lines = [f.Aircraft, f.Callsign && `Callsign: ${f.Callsign}`, f.Registration && `Registration: ${f.Registration}`,
        f.AircraftId && `Aircraft ID: ${f.AircraftId}`, `${origin || 'Departure unavailable'} · Destination unavailable`,
        origin && (f.FromTrack || f.ReportedOrigin) && 'Departure data: FlyItalyADSB (CC BY-SA 4.0)',
        f.Route?.endsWith(' (route lookup)') && `Unverified callsign reference: ${f.Route.slice(0,-15)}`].filter(Boolean);
      const copy = element('button','Copy details'), feedback = document.createElement('output');
      copy.onclick = async () => {
        try { await navigator.clipboard.writeText([f.Title, f.Position, ...lines].join('\n')); feedback.textContent = 'Copied to clipboard'; }
        catch { feedback.textContent = 'Could not copy flight details. Select the text to copy it manually.'; }
      };
      more.append(...lines.map(s => element('div',s)), copy, feedback);
      entry.append(summary,more); rows.push(entry);
      if (focusKey === entry.dataset.key) restore = focused.tagName === 'BUTTON' ? copy : summary;
    }
    const none = element('p',empty); none.className = 'empty';
    this.replaceChildren(...(rows.length ? rows : [none]));
    restore?.focus({preventScroll:true});
  }
}
customElements.define('flight-list', FlightList);

let flights = [], imported = null, page, destinationFocus;
function showHistory() {
  const q = $('search').value.toLowerCase().trim();
  const source = imported ?? flights;
  $('all').show(source.filter(f => [f.Title,f.Aircraft,f.Callsign,f.Registration].join(' ').toLowerCase().includes(q)), false,
    q ? 'No flights match this search.' : imported ? 'No flights in this file.' : 'No flights detected yet.');
  $('import-info').hidden = imported === null;
  $('clear-history').disabled = imported !== null || !flights.length;
}
function showFlights(value) {
  flights = value;
  const f = flights.reduce((best,next) => !best || Date.parse(best.Time) < Date.parse(next.Time) ? next : best, null);
  $('latest-title').textContent = f?.Title ?? 'No flights detected yet';
  $('latest-detail').textContent = f ? [f.Aircraft,f.Position,departure(f)].filter(Boolean).join('\n') : '';
  $('latest-time').textContent = f ? stamp.format(new Date(f.Time)) : '';
  if (page === 'history') showHistory();
}
function openHistory() {
  imported = null; $('search').value = ''; showHistory(); location.hash = 'history';
}
$('overview').querySelector('a[href="#history"]').onclick = e => { e.preventDefault(); openHistory(); };
function focusSetting(name) {
  const panel = $(name+'-settings');
  panel.open = true;
  destinationFocus = panel.querySelector(name === 'area' ? '[name=Radius]' : name === 'data' ? '[name=Key]' : '#method');
  if (page !== 'settings') location.hash = 'settings';
  else { destinationFocus.focus(); destinationFocus = null; }
}
const live = setupMonitoring({showFlights, openHistory, focusSetting, report});
const demo = setupDemo(report);
const compact = matchMedia('(max-width:699px)');
function menu(open) {
  document.body.classList.toggle('menu-open',open);
  $('menu').setAttribute('aria-expanded', String(open));
}
$('menu').onclick = () => menu(!document.body.classList.contains('menu-open'));
compact.addEventListener('change', () => menu(false));
document.addEventListener('keydown', e => {
  if (e.key === 'Escape' && document.body.classList.contains('menu-open')) { menu(false); $('menu').focus(); }
});
$('nav').onclick = e => {
  if (e.target.closest('a')?.hash === location.hash) { menu(false); $(page).querySelector('h1').focus(); }
};
function navigate(event) {
  if (page === 'settings') live.leaveSettings();
  if (page === 'demo') demo.stop();
  if (event) report('');
  const hash = location.hash.slice(1);
  page = ['overview','history','settings','demo'].includes(hash) ? hash : 'settings';
  if (page !== hash) history.replaceState(null,'','#'+page);
  for (const section of document.querySelectorAll('main>section')) section.hidden = section.id !== page;
  for (const a of $('nav').querySelectorAll('a')) {
    if (a.hash === '#'+page) a.setAttribute('aria-current','page'); else a.removeAttribute('aria-current');
  }
  menu(false);
  if (page === 'history') showHistory();
  if (page === 'demo') void demo.open();
  const title = $(page).querySelector('h1');
  document.title = title.textContent+' · Overhead';
  if (destinationFocus) { destinationFocus.focus(); destinationFocus = null; }
  else { if (event) title.focus({preventScroll:true}); window.scrollTo(0,0); }
}
window.addEventListener('hashchange', navigate);
function theme(value) {
  $('theme').value = value === 'light' || value === 'dark' ? value : 'system';
  document.documentElement.dataset.theme = $('theme').value;
}
try { theme(JSON.parse(localStorage.getItem('overhead.v1.theme'))); }
catch { report('Saved app theme could not be read.'); }
$('theme').onchange = e => {
  theme(e.target.value);
  try { localStorage.setItem('overhead.v1.theme', JSON.stringify(e.target.value)); }
  catch { report('Browser storage unavailable. The theme applies only to this tab.'); }
};
$('clear-history').onclick = () => $('clear-dialog').showModal();
$('clear-dialog').addEventListener('close', () => {
  if ($('clear-dialog').returnValue === 'clear') void live.clearHistory();
  $('clear-dialog').returnValue = '';
});
$('search').oninput = showHistory;
$('open').onclick = () => $('file').click();
$('reset').onclick = () => { imported = null; $('search').value = ''; report(''); showHistory(); };
$('file').onchange = async () => {
  const file = $('file').files[0]; if (!file) return;
  $('file').value = '';
  try {
    if (file.size > 8 * 1024 * 1024) throw Error();
    const {Flights} = JSON.parse(await file.text());
    if (!Array.isArray(Flights) || Flights.length > 200 || Flights.some(f =>
      !['Title','Aircraft','Position','Time'].every(k => typeof f?.[k] === 'string' && f[k].length < 2048) ||
      ['Callsign','AircraftId','Registration','InferredOrigin','Route','EncounterId'].some(k => f[k] != null && (typeof f[k] !== 'string' || f[k].length > 2048)) ||
      !Number.isFinite(Date.parse(f.Time)))) throw Error();
    imported = Flights.map(({Title,Aircraft,Position,Time,Callsign,AircraftId,Registration,InferredOrigin,Route,EncounterId,ReportedOrigin,FromTrack}) =>
      ({Title,Aircraft,Position,Time,Callsign,AircraftId,Registration,InferredOrigin,Route,EncounterId,ReportedOrigin,FromTrack:FromTrack === true}));
    $('search').value = ''; report(''); showHistory();
  } catch { report('Could not open this file. Choose a valid Overhead history-v3.json file under 8 MB.'); }
};
navigate();
