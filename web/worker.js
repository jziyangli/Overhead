// The Go runtime is isolated from rendering and receives no imported history.
importScripts('./wasm_exec.js');
const go = new Go();
const ready = WebAssembly.instantiateStreaming(fetch('./overhead.wasm'), go.importObject)
  .then(({ instance }) => {
    go.run(instance).catch(() => postMessage({ Error: 'Engine stopped. Reload to restart.' }));
  });

onmessage = async ({ data }) => {
  try {
    await ready;
    if (data.live) {
      overheadLive(data.live, JSON.stringify(data.input ?? null), result => postMessage(JSON.parse(result)));
    } else {
      postMessage(JSON.parse(overheadReplay(JSON.stringify(data))));
    }
  } catch {
    postMessage({ Error: 'Could not start the flight engine. Reload to try again.' });
  }
};
