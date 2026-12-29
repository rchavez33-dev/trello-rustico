import { el } from './dom.js';
import { renderColumn } from './Column.js';

/**
 * Render-only Kanban Board view with columns and inline add-column control.
 */
export function renderBoardView(props, handlers) {
  const { board, columns = [], cards = [], loading = false } = props;

  if (loading && !board) {
    return el('div', { className: 'loading-state' }, 'Cargando tablero…');
  }

  if (!board) {
    return el(
      'section',
      { className: 'loading-state' },
      el('h2', { style: { fontSize: '16px', color: 'var(--accent-900)', marginBottom: '8px' } }, 'Aún no tienes tableros'),
      el('p', { className: 'muted', style: { marginBottom: '16px' } }, 'Crea tu primer tablero Kanban para organizar tus tarjetas y árboles de tareas.'),
      el(
        'button',
        {
          type: 'button',
          className: 'btn btn-primary',
          dataset: { testid: 'empty-new-board-btn' },
          onClick: () => handlers.onOpenCreateBoard?.(),
        },
        '+ Crear primer tablero'
      )
    );
  }

  const cardsByCol = new Map();
  for (const col of columns) {
    cardsByCol.set(col.id, []);
  }
  for (const card of cards) {
    if (!cardsByCol.has(card.column_id)) {
      cardsByCol.set(card.column_id, []);
    }
    cardsByCol.get(card.column_id).push(card);
  }

  let newColInput;
  const addColumnBox = el(
    'div',
    { className: 'add-column-box' },
    el(
      'form',
      {
        onSubmit: (e) => {
          e.preventDefault();
          const title = newColInput.value.trim();
          if (!title) return;
          newColInput.value = '';
          handlers.onCreateColumn?.(title);
        },
      },
      el('div', { className: 'field', style: { marginBottom: '8px' } },
        el('label', { className: 'field-label', for: 'new-column-title' }, 'Nueva columna'),
        (newColInput = el('input', {
          id: 'new-column-title',
          type: 'text',
          className: 'input',
          placeholder: 'Ej. Revisión',
          dataset: { testid: 'new-column-input' },
        }))
      ),
      el(
        'button',
        {
          type: 'submit',
          className: 'btn btn-sm',
          style: { width: '100%' },
          dataset: { testid: 'new-column-submit' },
        },
        '+ Agregar columna'
      )
    )
  );

  return el(
    'div',
    { style: { display: 'flex', flexDirection: 'column', flex: '1', minHeight: '0' } },
    el(
      'div',
      { className: 'board-header-strip' },
      el(
        'div',
        null,
        el('h1', { style: { fontSize: '17px', color: 'var(--accent-900)' }, dataset: { testid: 'board-title' } }, board.title),
        board.description ? el('p', { className: 'muted', style: { fontSize: '13px', marginTop: '2px' } }, board.description) : null
      )
    ),
    el(
      'div',
      { className: 'board-canvas', dataset: { testid: 'board-canvas' } },
      columns.map((col, idx) =>
        renderColumn(
          {
            column: col,
            cards: cardsByCol.get(col.id) || [],
            columns,
            index: idx,
            totalColumns: columns.length,
          },
          handlers
        )
      ),
      addColumnBox
    )
  );
}
