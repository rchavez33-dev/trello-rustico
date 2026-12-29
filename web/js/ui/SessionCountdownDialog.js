import { el } from './dom.js';

/**
 * Render-only non-dismissible 5-minute inactivity warning dialog with live 1-minute countdown.
 */
export function syncSessionCountdownDialog(root, sessionSnap, handlers = {}) {
  if (!root) return;
  const shouldOpen = Boolean(sessionSnap && sessionSnap.state === 'WARNING');
  let dlg = root.querySelector('dialog[data-testid="session-warning-dialog"]');

  if (!shouldOpen) {
    if (dlg && dlg.open) dlg.close();
    root.replaceChildren();
    return;
  }

  const pct = Math.max(0, Math.min(100, Math.round((sessionSnap.progress ?? 0) * 100)));

  if (dlg && dlg.open) {
    const clockEl = dlg.querySelector('[data-testid="session-countdown-clock"]');
    if (clockEl) clockEl.textContent = sessionSnap.countdownText || '00:00';
    const fillEl = dlg.querySelector('[data-testid="session-countdown-bar"]');
    if (fillEl) fillEl.style.width = `${pct}%`;
    return;
  }

  const extendBtn = el(
    'button',
    {
      type: 'button',
      className: 'btn btn-primary',
      dataset: { testid: 'session-extend-btn' },
      onClick: () => handlers.onExtend?.(),
    },
    'Continuar sesión'
  );

  const logoutBtn = el(
    'button',
    {
      type: 'button',
      className: 'btn btn-danger',
      dataset: { testid: 'session-logout-btn' },
      onClick: () => handlers.onLogout?.(),
    },
    'Cerrar sesión ahora'
  );

  dlg = el(
    'dialog',
    {
      className: 'app-dialog',
      role: 'alertdialog',
      'aria-modal': 'true',
      'aria-labelledby': 'session-warn-title',
      dataset: { testid: 'session-warning-dialog' },
      onCancel: (e) => {
        // Non-dismissible via Escape key
        e.preventDefault();
      },
    },
    el(
      'div',
      { className: 'dialog-header' },
      el('h2', { id: 'session-warn-title', className: 'dialog-title' }, 'Sesión próxima a expirar')
    ),
    el(
      'div',
      { className: 'dialog-body' },
      el('p', null, 'Por inactividad, tu sesión se cerrará automáticamente al finalizar la cuenta regresiva.'),
      el(
        'div',
        { className: 'countdown-display' },
        el(
          'div',
          {
            className: 'countdown-clock tabular-nums',
            'aria-live': 'off',
            dataset: { testid: 'session-countdown-clock' },
          },
          sessionSnap.countdownText || '01:00'
        ),
        el(
          'div',
          { className: 'progress-track', role: 'progressbar', 'aria-valuemin': '0', 'aria-valuemax': '100', 'aria-valuenow': String(pct) },
          el('div', {
            className: 'progress-fill',
            style: { width: `${pct}%` },
            dataset: { testid: 'session-countdown-bar' },
          })
        )
      )
    ),
    el('div', { className: 'dialog-footer' }, logoutBtn, extendBtn)
  );

  root.replaceChildren(dlg);
  if (typeof dlg.showModal === 'function') {
    dlg.showModal();
  } else {
    dlg.setAttribute('open', '');
  }
  extendBtn.focus();
}
