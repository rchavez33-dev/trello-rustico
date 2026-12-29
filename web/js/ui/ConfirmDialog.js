import { el } from './dom.js';

/**
 * Render-only native <dialog> for confirmations and notices.
 * Focuses Cancel button first when danger=true.
 */
export function syncConfirmDialog(root, dialogState, handlers = {}) {
  if (!root) return;
  let dlg = root.querySelector('dialog');
  if (!dialogState) {
    if (dlg && dlg.open) dlg.close();
    root.replaceChildren();
    return;
  }

  const cancelBtn = dialogState.cancelLabel
    ? el(
        'button',
        {
          type: 'button',
          className: 'btn',
          dataset: { testid: 'dialog-cancel-btn' },
          onClick: () => handlers.onCancel?.(),
        },
        dialogState.cancelLabel
      )
    : null;

  const confirmBtn = el(
    'button',
    {
      type: 'button',
      className: `btn ${dialogState.danger ? 'btn-danger' : 'btn-primary'}`,
      dataset: { testid: 'dialog-confirm-btn' },
      onClick: () => handlers.onConfirm?.(),
    },
    dialogState.confirmLabel || 'Confirmar'
  );

  dlg = el(
    'dialog',
    {
      className: 'app-dialog',
      role: 'alertdialog',
      'aria-modal': 'true',
      'aria-labelledby': 'confirm-dialog-title',
      dataset: { testid: 'confirm-dialog' },
      onCancel: (e) => {
        e.preventDefault();
        handlers.onCancel?.();
      },
    },
    el(
      'div',
      { className: 'dialog-header' },
      el('h2', { id: 'confirm-dialog-title', className: 'dialog-title' }, dialogState.title)
    ),
    el('div', { className: 'dialog-body' }, el('p', null, dialogState.message)),
    el('div', { className: 'dialog-footer' }, cancelBtn, confirmBtn)
  );

  root.replaceChildren(dlg);
  if (typeof dlg.showModal === 'function') {
    dlg.showModal();
  } else {
    dlg.setAttribute('open', '');
  }
  if (dialogState.danger && cancelBtn) {
    cancelBtn.focus();
  } else {
    confirmBtn.focus();
  }
}
