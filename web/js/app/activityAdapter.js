/**
 * Browser DOM activity adapter for SessionGuard.
 * Only notifies activity while session is ACTIVE; never dismisses WARNING state.
 */
export function attachActivityAdapter({ target = window, sessionGuard, onKeepalive, throttleMs = 1000, keepaliveMinMs = 30_000 }) {
  let lastLocal = 0;
  let lastServer = 0;

  function onUserEvent() {
    const snap = sessionGuard.getSnapshot();
    if (snap.state !== 'ACTIVE') {
      return;
    }
    const now = Date.now();
    if (now - lastLocal >= throttleMs) {
      lastLocal = now;
      sessionGuard.recordActivity();
    }
    if (typeof onKeepalive === 'function' && now - lastServer >= keepaliveMinMs) {
      lastServer = now;
      onKeepalive();
    }
  }

  const events = ['pointerdown', 'keydown', 'mousemove', 'scroll', 'touchstart'];
  for (const ev of events) {
    target.addEventListener(ev, onUserEvent, { passive: true });
  }

  return () => {
    for (const ev of events) {
      target.removeEventListener(ev, onUserEvent);
    }
  };
}
