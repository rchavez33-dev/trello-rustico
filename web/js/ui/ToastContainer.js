import { el } from './dom.js';

/**
 * Render-only toast notification stack.
 */
export function renderToastContainer(toasts = [], handlers = {}) {
  const frag = document.createDocumentFragment();
  for (const t of toasts) {
    const role = t.type === 'error' || t.type === 'warning' ? 'alert' : 'status';
    const node = el(
      'div',
      {
        className: 'toast',
        role,
        dataset: { type: t.type, testid: `toast-${t.type}` },
      },
      el('span', null, t.message),
      el(
        'button',
        {
          type: 'button',
          className: 'btn btn-ghost btn-icon btn-sm',
          'aria-label': 'Cerrar notificación',
          onClick: () => handlers.onDismiss?.(t.id),
        },
        '✕'
      )
    );
    frag.appendChild(node);
  }
  return frag;
}
