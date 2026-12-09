// This worker displays foreground-generated alerts; it never polls or subscribes to push.
self.addEventListener('notificationclick', event => {
  event.notification.close();
  event.waitUntil((async () => {
    const url = new URL('./', self.registration.scope);
    for (const client of await self.clients.matchAll({ type: 'window', includeUncontrolled: true })) {
      const page = new URL(client.url);
      if (page.origin === url.origin && (page.pathname === url.pathname || page.pathname === url.pathname + 'index.html')) {
        await client.focus();
        client.postMessage('overhead:live-history');
        return;
      }
    }
    url.hash = 'history';
    await self.clients.openWindow(url.href);
  })());
});
