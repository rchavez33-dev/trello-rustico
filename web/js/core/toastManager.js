/**
 * Accessible toast queue manager (DOM-free, max 4 visible).
 */
export function createToastManager({
  maxToasts = 4,
  defaultDurationMs = 4000,
  setTimeoutFn = (fn, ms) => globalThis.setTimeout(fn, ms),
  clearTimeoutFn = (id) => globalThis.clearTimeout(id),
} = {}) {
  let seq = 0;
  let toasts = [];
  const timers = new Map();
  const listeners = new Set();

  function notify() {
    const snapshot = toasts.map((t) => ({ ...t }));
    for (const fn of listeners) {
      fn(snapshot);
    }
  }

  function dismiss(id) {
    const timer = timers.get(id);
    if (timer !== undefined) {
      clearTimeoutFn(timer);
      timers.delete(id);
    }
    const next = toasts.filter((t) => t.id !== id);
    if (next.length !== toasts.length) {
      toasts = next;
      notify();
    }
  }

  function push({ type = 'info', message = '', durationMs = defaultDurationMs } = {}) {
    if (!message) return null;
    const id = `toast_${++seq}`;
    const toast = { id, type, message };
    toasts = [...toasts, toast];
    while (toasts.length > maxToasts) {
      const oldest = toasts[0];
      dismiss(oldest.id);
    }
    if (durationMs > 0) {
      const timer = setTimeoutFn(() => dismiss(id), durationMs);
      timers.set(id, timer);
    }
    notify();
    return id;
  }

  function clear() {
    for (const timer of timers.values()) {
      clearTimeoutFn(timer);
    }
    timers.clear();
    toasts = [];
    notify();
  }

  return {
    push,
    success: (message, durationMs) => push({ type: 'success', message, durationMs }),
    info: (message, durationMs) => push({ type: 'info', message, durationMs }),
    warning: (message, durationMs) => push({ type: 'warning', message, durationMs }),
    error: (message, durationMs) => push({ type: 'error', message, durationMs: durationMs ?? 6000 }),
    dismiss,
    clear,
    getToasts: () => toasts.map((t) => ({ ...t })),
    subscribe: (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  };
}
