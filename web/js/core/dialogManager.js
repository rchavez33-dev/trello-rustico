/**
 * Promise-based confirmation and notice dialog manager (DOM-free).
 * Replaces native browser alert/confirm/prompt.
 */
export function createDialogManager() {
  let current = null;
  let resolver = null;
  const listeners = new Set();

  function notify() {
    const snap = current ? { ...current } : null;
    for (const fn of listeners) {
      fn(snap);
    }
  }

  function open(config) {
    if (resolver) {
      resolver(false);
      resolver = null;
    }
    return new Promise((resolve) => {
      current = config;
      resolver = resolve;
      notify();
    });
  }

  function confirm({
    title = 'Confirmar acción',
    message = '',
    confirmLabel = 'Confirmar',
    cancelLabel = 'Cancelar',
    danger = false,
  } = {}) {
    return open({ mode: 'confirm', title, message, confirmLabel, cancelLabel, danger });
  }

  function notice({
    title = 'Aviso',
    message = '',
    okLabel = 'Entendido',
  } = {}) {
    return open({ mode: 'notice', title, message, confirmLabel: okLabel, cancelLabel: null, danger: false });
  }

  function resolve(value) {
    const fn = resolver;
    current = null;
    resolver = null;
    notify();
    if (fn) {
      fn(Boolean(value));
    }
  }

  return {
    confirm,
    notice,
    accept: () => resolve(true),
    cancel: () => resolve(false),
    getDialog: () => (current ? { ...current } : null),
    subscribe: (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  };
}
