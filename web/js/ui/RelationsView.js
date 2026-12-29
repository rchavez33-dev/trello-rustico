import { el } from './dom.js';
import { RELATION_TYPES, getRelationDisplayLabel } from '../core/relations.js';

/**
 * Render-only card relations list (outgoing & incoming) and creator form.
 */
export function renderRelationsView({ cardId, relations = [], boardCards = [] }, handlers) {
  const candidates = boardCards.filter((c) => c.id !== cardId);
  let typeSelect;
  let targetSelect;

  const form = candidates.length > 0
    ? el(
        'form',
        {
          className: 'inline-form',
          onSubmit: (e) => {
            e.preventDefault();
            if (!targetSelect.value) return;
            handlers.onCreateRelation?.({
              type: typeSelect.value,
              target_card_id: targetSelect.value,
            });
          },
        },
        (typeSelect = el(
          'select',
          { className: 'select input-inline', 'aria-label': 'Tipo de relación', dataset: { testid: 'relation-type-select' } },
          RELATION_TYPES.map((rt) => el('option', { value: rt.id }, rt.label))
        )),
        (targetSelect = el(
          'select',
          { className: 'select', style: { flex: '1', minWidth: '160px' }, 'aria-label': 'Tarjeta relacionada', dataset: { testid: 'relation-target-select' } },
          candidates.map((c) => el('option', { value: c.id }, `${c.emoji ? `${c.emoji} ` : ''}${c.title}`))
        )),
        el('button', { type: 'submit', className: 'btn btn-sm', dataset: { testid: 'relation-add-btn' } }, '+ Relación')
      )
    : el('p', { className: 'muted', style: { fontSize: '12px' } }, 'Crea otra tarjeta en el tablero para poder relacionarlas.');

  return el(
    'div',
    null,
    form,
    relations.length === 0
      ? el('p', { className: 'muted', style: { fontSize: '12px', marginTop: '6px' } }, 'Sin relaciones registradas.')
      : el(
          'ul',
          { className: 'item-list', dataset: { testid: 'relations-list' } },
          relations.map((rel) =>
            el(
              'li',
              { className: 'item-row' },
              el(
                'div',
                { style: { display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' } },
                el('span', { className: 'relation-badge' }, getRelationDisplayLabel(rel.display_type)),
                el(
                  'button',
                  {
                    type: 'button',
                    className: 'btn btn-ghost btn-sm',
                    onClick: () => handlers.onOpenCard?.(rel.related_card.id),
                  },
                  `${rel.related_card.emoji ? `${rel.related_card.emoji} ` : ''}${rel.related_card.title}`
                )
              ),
              el(
                'button',
                {
                  type: 'button',
                  className: 'btn btn-ghost btn-icon btn-sm',
                  'aria-label': 'Eliminar relación',
                  onClick: () => handlers.onDeleteRelation?.(rel.id),
                },
                '✕'
              )
            )
          )
        )
  );
}
