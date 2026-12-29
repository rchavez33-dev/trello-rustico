import { el } from './dom.js';
import { renderCardItem } from './CardItem.js';

/**
 * Render-only Kanban column with drag-drop target, column actions, and quick card creation.
 */
export function renderColumn(props, handlers) {
  const { column, cards = [], columns = [], index = 0, totalColumns = 1 } = props;

  let newCardInput;
  const addCardForm = el(
    'form',
    {
      className: 'inline-form',
      onSubmit: (e) => {
        e.preventDefault();
        const title = newCardInput.value.trim();
        if (!title) return;
        newCardInput.value = '';
        handlers.onCreateCard?.(column.id, title);
      },
    },
    (newCardInput = el('input', {
      type: 'text',
      className: 'input',
      style: { flex: '1' },
      placeholder: '+ Nueva tarjeta…',
      'aria-label': `Nueva tarjeta en ${column.title}`,
      dataset: { testid: `new-card-input-${column.id}` },
    })),
    el(
      'button',
      {
        type: 'submit',
        className: 'btn btn-sm',
        dataset: { testid: `new-card-submit-${column.id}` },
      },
      'Añadir'
    )
  );

  return el(
    'section',
    {
      className: 'kanban-column',
      'aria-label': column.title,
      dataset: { columnId: column.id, testid: `column-${column.id}` },
      onDragover: (e) => {
        e.preventDefault();
        e.currentTarget.classList.add('is-drag-over');
      },
      onDragleave: (e) => {
        e.currentTarget.classList.remove('is-drag-over');
      },
      onDrop: (e) => {
        e.preventDefault();
        e.currentTarget.classList.remove('is-drag-over');
        const cardId = e.dataTransfer?.getData('text/plain');
        if (cardId) {
          handlers.onMoveCard?.(cardId, column.id, cards.length);
        }
      },
    },
    el(
      'div',
      { className: 'column-header' },
      el(
        'div',
        { className: 'column-title' },
        el('span', null, column.title),
        el('span', { className: 'count-badge tabular-nums' }, String(cards.length))
      ),
      el(
        'div',
        { style: { display: 'flex', gap: '2px' } },
        index > 0
          ? el(
              'button',
              {
                type: 'button',
                className: 'btn btn-ghost btn-icon btn-sm',
                title: 'Mover columna a la izquierda',
                'aria-label': 'Mover columna a la izquierda',
                onClick: () => handlers.onMoveColumn?.(column.id, index - 1),
              },
              '‹'
            )
          : null,
        index < totalColumns - 1
          ? el(
              'button',
              {
                type: 'button',
                className: 'btn btn-ghost btn-icon btn-sm',
                title: 'Mover columna a la derecha',
                'aria-label': 'Mover columna a la derecha',
                onClick: () => handlers.onMoveColumn?.(column.id, index + 1),
              },
              '›'
            )
          : null,
        el(
          'button',
          {
            type: 'button',
            className: 'btn btn-ghost btn-icon btn-sm',
            title: 'Renombrar columna',
            'aria-label': 'Renombrar columna',
            onClick: () => handlers.onOpenRenameColumn?.(column),
          },
          '✎'
        ),
        el(
          'button',
          {
            type: 'button',
            className: 'btn btn-ghost btn-icon btn-sm',
            title: 'Eliminar columna',
            'aria-label': 'Eliminar columna',
            onClick: () => handlers.onDeleteColumn?.(column),
          },
          '✕'
        )
      )
    ),
    el(
      'div',
      { className: 'column-cards' },
      cards.length === 0
        ? el('p', { className: 'muted', style: { fontSize: '12px', padding: '6px 2px' } }, 'Sin tarjetas')
        : cards.map((card) => renderCardItem({ card, columns }, handlers))
    ),
    el('div', { className: 'column-footer' }, addCardForm)
  );
}
