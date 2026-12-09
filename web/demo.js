const $ = id => document.getElementById(id);

export function setupDemo(report) {
  const form = $('filters');
  let worker, snapshots, flights = [], count = 0, timer, editing = false, restoring = false;
  function draw() {
    $('recent').show(flights.slice(0,count).reverse(), true, 'No simulated flights match these filters.');
    $('demo-status').textContent = `${count} simulated detection${count === 1 ? '' : 's'}`;
    $('replay').disabled = flights.length < 2;
  }
  function stop() {
    clearInterval(timer); timer = null; count = flights.length;
    $('replay').textContent = 'Replay flights';
    if (snapshots) draw();
  }
  function calculate(filters) {
    stop(); $('replay').disabled = true;
    for (const f of form.elements) f.disabled = true;
    worker.postMessage({Filters:filters,Snapshots:snapshots});
  }
  function failed() {
    worker?.terminate(); worker = null; snapshots = null;
    $('demo-status').textContent = 'Demo unavailable. Reopen the demo to try again.';
  }
  async function open() {
    if (worker) return;
    try {
      worker = new Worker('./worker.js'); worker.onerror = failed;
      worker.onmessage = ({data}) => {
        for (const f of form.elements) f.disabled = false;
        if (data.Error) {
          if (restoring) { restoring = false; editing = true; calculate(null); form.querySelector('output').textContent = 'Invalid saved demo filters. Restored defaults.'; return; }
          form.querySelector('output').textContent = data.Error; draw(); return;
        }
        restoring = false;
        const f = data.Filters;
        for (const k of ['Radius','MinAlt','MaxAlt']) form.elements[k].value = f[k];
        form.elements.EstimatedCrossings.checked = f.EstimatedCrossings;
        $('demo-area').textContent = `${f.Radius} mi radius · ${f.MinAlt.toLocaleString()}–${f.MaxAlt.toLocaleString()} ft`;
        flights = data.Flights; count = flights.length; draw();
        if (editing) {
          try { localStorage.setItem('overhead.v1.filters',JSON.stringify(f)); }
          catch { report('Demo filters apply to this tab only; browser storage is unavailable.'); }
          editing = false;
        }
      };
      const r = await fetch('./sample.json'); if (!r.ok) throw Error();
      snapshots = await r.json();
      let saved;
      try { saved = JSON.parse(localStorage.getItem('overhead.v1.filters')); }
      catch { report('Saved demo filters could not be read. Using demo defaults.'); }
      restoring = Boolean(saved); calculate(saved);
    } catch { failed(); }
  }
  $('replay').onclick = () => {
    if (timer) { stop(); return; }
    count = 1; draw(); $('replay').textContent = 'End replay';
    timer = setInterval(() => { count++; draw(); if (count >= flights.length) stop(); },1800);
  };
  form.onsubmit = e => {
    e.preventDefault(); if (!snapshots) return;
    const f = form.elements; editing = true; form.querySelector('output').textContent = '';
    calculate({Radius:f.Radius.valueAsNumber,MinAlt:f.MinAlt.valueAsNumber,MaxAlt:f.MaxAlt.valueAsNumber,EstimatedCrossings:f.EstimatedCrossings.checked});
  };
  $('defaults').onclick = () => { if (snapshots) { editing = true; form.querySelector('output').textContent = ''; calculate(null); } };
  return {open, stop};
}
