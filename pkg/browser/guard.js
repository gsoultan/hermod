// Runs in every page, frame and worker before its own scripts.
// hosts: [{name, port, wildcard}], noSockets: boolean.
(function (hosts, noSockets) {
  const ports = { 'http:': '80', 'ws:': '80', 'https:': '443', 'wss:': '443' };
  const allowed = (raw) => {
    let u;
    try { u = new URL(raw, self.location.href); } catch { return true; } // the constructor says what is wrong with it
    const host = u.hostname.toLowerCase().replace(/\.$/, '').replace(/^\[|\]$/g, '');
    const port = u.port || ports[u.protocol];
    return hosts.some((h) => (!h.port || h.port === port) &&
      (h.wildcard ? host.endsWith('.' + h.name) : host === h.name));
  };
  const Native = self.WebSocket;
  if (Native) {
    self.WebSocket = new Proxy(Native, {
      construct(target, args, newTarget) {
        if (noSockets || !allowed(String(args[0]))) {
          throw new DOMException('This connection is not allowed for this robot.', 'SecurityError');
        }
        return Reflect.construct(target, args, newTarget);
      },
    });
  }
  for (const name of ['WebTransport', 'RTCPeerConnection', 'webkitRTCPeerConnection']) {
    if (name in self) {
      try { Object.defineProperty(self, name, { value: undefined }); } catch { /* not configurable: leave it */ }
    }
  }
  if (typeof window === 'undefined' || window.top !== window) return;
  // The robot has one window, so what asks for a new one gets this one.
  window.open = (url) => {
    if (url) window.location.href = new URL(url, window.location.href).href;
    return window;
  };
  const sameWindow = (e) => {
    const el = e.target instanceof Element ? e.target.closest('a[target], area[target], form[target]') : null;
    if (el && !['', '_self', '_top', '_parent'].includes(el.target)) el.target = '_self';
  };
  window.addEventListener('click', sameWindow, true);
  window.addEventListener('submit', sameWindow, true);
})
