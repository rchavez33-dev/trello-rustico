import { el } from './dom.js';
import { normalizeCardColor } from '../core/cardColors.js';

/**
 * Render-only Kanban card item with sober left accent, cover banner, and metadata badges.
 */
export function renderCardItem(props, handlers) {
  const { card, columns = [] } = props;
  const color = normalizeCardColor(card.color);
  const summary = card.task_summary || { total: 0, completed: 0, percent: 0 };
  const coverAtt = card.cover_attachment_id
    ? (card.attachments || []).find((a) => a.id === card.cover_attachment_id)
    : null;

  const extraEmojis = (card.emojis || []).filter((e) => e && e !== card.emoji);

  const metaChips = [];
  if (summary.total > 0) {
    const allDone = summary.completed === summary.total;
    metaChips.push(
      el(
        'span',
        { className: `meta-chip tabular-nums ${allDone ? 'is-done' : ''}`, title: 'Árbol de tareas' },
        `☑ ${summary.completed}/${summary.total}`
      )
    );
  }
  if ((card.attachment_count || (card.attachments || []).length) > 0) {
    metaChips.push(
      el('span', { className: 'meta-chip tabular-nums', title: 'Imágenes adjuntas' }, `🖼️ ${card.attachment_count || card.attachments.length}`)
    );
  }
  if ((card.links || []).length > 0) {
    metaChips.push(
      el('span', { className: 'meta-chip tabular-nums', title: 'Enlaces' }, `🔗 ${card.links.length}`)
    );
  }
  if ((card.relation_count || 0) > 0) {
    metaChips.push(
      el('span', { className: 'meta-chip tabular-nums', title: 'Relaciones' }, `↔ ${card.relation_count}`)
    );
  }
  if (card.description && card.description.trim()) {
    metaChips.push(el('span', { className: 'meta-chip', title: 'Tiene descripción Markdown' }, '≡'));
  }

  const colIndex = columns.findIndex((c) => c.id === card.column_id);
  const prevCol = colIndex > 0 ? columns[colIndex - 1] : null;
  const nextCol = colIndex >= 0 && colIndex < columns.length - 1 ? columns[colIndex + 1] : null;

  return el(
    'article',
    {
      className: 'kanban-card',
      draggable: 'true',
      tabindex: '0',
      dataset: { color, cardId: card.id, testid: `card-${card.id}` },
      onClick: () => handlers.onOpenCard?.(card.id),
      onKeydown: (e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          handlers.onOpenCard?.(card.id);
        }
      },
      onDragstart: (e) => {
        e.dataTransfer?.setData('text/plain', card.id);
        e.currentTarget.classList.add('is-dragging');
      },
      onDragend: (e) => {
        e.currentTarget.classList.remove('is-dragging');
      },
    },
    coverAtt
      ? el('img', {
          className: 'card-cover',
          src: coverAtt.url || `/api/attachments/${coverAtt.id}`,
          alt: coverAtt.filename || card.title,
          loading: 'lazy',
        })
      : null,
    el(
      'div',
      { className: 'card-title-row' },
      card.emoji ? el('span', { 'aria-hidden': 'true' }, card.emoji) : null,
      el('span', null, card.title)
    ),
    extraEmojis.length > 0
      ? el(
          'div',
          { style: { marginTop: '4px', fontSize: '12px', display: 'flex', gap: '4px', flexWrap: 'wrap' } },
          extraEmojis.map((em) => el('span', null, em))
        )
      : null,
    metaChips.length > 0 ? el('div', { className: 'card-meta-row' }, metaChips) : null,
    prevCol || nextCol
      ? el(
          'div',
          { className: 'card-quick-actions' },
          prevCol
            ? el(
                'button',
                {
                  type: 'button',
                  className: 'btn btn-ghost btn-sm',
                  title: `Mover a ${prevCol.title}`,
                  'aria-label': `Mover a ${prevCol.title}`,
                  onClick: (e) => {
                    e.stopPropagation();
                    handlers.onMoveCard?.(card.id, prevCol.id, 0);
                  },
                },
                '←'
              )
            : el('span'),
          nextCol
            ? el(
                'button',
                {
                  type: 'button',
                  className: 'btn btn-ghost btn-sm',
                  title: `Mover a ${nextCol.title}`,
                  'aria-label': `Mover a ${nextCol.title}`,
                  onClick: (e) => {
                    e.stopPropagation();
                    handlers.onMoveCard?.(card.id, nextCol.id, 0);
                  },
                },
                '→'
              )
            : el('span')
        )
      : null
  );
}
