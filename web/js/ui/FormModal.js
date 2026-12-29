import { el } from './dom.js';

/**
 * Render-only modal dialog for creating/editing a board or renaming a column.
 */
export function renderFormModal(props, handlers) {
  const { mode, initialTitle = '', initialDescription = '' } = props;
  if (!mode) return null;

  const isBoardCreate = mode === 'create-board';
  const isBoardEdit = mode === 'edit-board';
  const isColRename = mode === 'rename-column';

  const heading = isBoardCreate
    ? 'Nuevo tablero'
    : isBoardEdit
      ? 'Editar tablero'
      : 'Renombrar columna';

  let titleInput;
  let descInput;

  return el(
    'dialog',
    {
      className: 'app-dialog',
      'aria-modal': 'true',
      dataset: { testid: `modal-${mode}` },
      onCancel: (e) => {
        e.preventDefault();
        handlers.onClose?.();
      },
    },
    el(
      'div',
      { className: 'dialog-header' },
      el('h2', { className: 'dialog-title' }, heading),
      el('button', { type: 'button', className: 'btn btn-ghost btn-icon btn-sm', 'aria-label': 'Cerrar', onClick: () => handlers.onClose?.() }, '✕')
    ),
    el(
      'form',
      {
        onSubmit: (e) => {
          e.preventDefault();
          const title = titleInput.value.trim();
          if (!title) return;
          handlers.onSubmit?.({
            title,
            description: descInput ? descInput.value : undefined,
          });
        },
      },
      el(
        'div',
        { className: 'dialog-body' },
        el(
          'div',
          { className: 'field' },
          el('label', { className: 'field-label', for: 'form-modal-title' }, 'Título'),
          (titleInput = el('input', {
            id: 'form-modal-title',
            type: 'text',
            className: 'input',
            value: initialTitle,
            required: true,
            maxlength: '200',
            dataset: { testid: 'form-modal-title' },
          }))
        ),
        !isColRename
          ? el(
              'div',
              { className: 'field' },
              el('label', { className: 'field-label', for: 'form-modal-desc' }, 'Descripción'),
              (descInput = el('textarea', {
                id: 'form-modal-desc',
                className: 'textarea',
                value: initialDescription,
                dataset: { testid: 'form-modal-desc' },
              }))
            )
          : null
      ),
      el(
        'div',
        { className: 'dialog-footer' },
        el('button', { type: 'button', className: 'btn', onClick: () => handlers.onClose?.() }, 'Cancelar'),
        el('button', { type: 'submit', className: 'btn btn-primary', dataset: { testid: 'form-modal-submit' } }, 'Guardar')
      )
    )
  );
}
