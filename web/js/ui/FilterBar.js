import { el } from './dom.js';
import { CARD_COLORS } from '../core/cardColors.js';
import { RELATION_TYPES } from '../core/relations.js';

/**
 * Render-only collapsible horizontal multi-criteria filter bar.
 */
export function renderFilterBar(props, handlers) {
  const { open = false, filters = {}, columns = [], totalCards = 0, filteredCards = 0 } = props;
  if (!open) return null;

  const update = (key, value) => handlers.onChangeFilter?.({ ...filters, [key]: value });

  return el(
    'section',
    { className: 'filter-bar', 'aria-label': 'Filtros de tarjetas', dataset: { testid: 'filter-bar' } },
    el('input', {
      type: 'search',
      className: 'input input-inline',
      placeholder: 'Buscar texto, tareas, enlaces…',
      value: filters.q || '',
      dataset: { testid: 'filter-q' },
      onInput: (e) => update('q', e.target.value),
    }),
    el(
      'select',
      {
        className: 'select input-inline',
        'aria-label': 'Filtrar por columna',
        dataset: { testid: 'filter-column' },
        onChange: (e) => update('column_id', e.target.value),
      },
      el('option', { value: '', selected: !filters.column_id }, 'Todas las columnas'),
      columns.map((c) => el('option', { value: c.id, selected: filters.column_id === c.id }, c.title))
    ),
    el(
      'select',
      {
        className: 'select input-inline',
        'aria-label': 'Filtrar por color',
        dataset: { testid: 'filter-color' },
        onChange: (e) => update('color', e.target.value),
      },
      el('option', { value: '', selected: !filters.color }, 'Todos los colores'),
      CARD_COLORS.map((c) => el('option', { value: c.id, selected: filters.color === c.id }, c.label))
    ),
    el('input', {
      type: 'text',
      className: 'input',
      style: { width: '96px' },
      placeholder: 'Emoji 🚀',
      value: filters.emoji || '',
      dataset: { testid: 'filter-emoji' },
      onInput: (e) => update('emoji', e.target.value),
    }),
    el(
      'select',
      {
        className: 'select input-inline',
        'aria-label': 'Filtrar por tareas',
        dataset: { testid: 'filter-task-status' },
        onChange: (e) => update('task_status', e.target.value),
      },
      el('option', { value: '', selected: !filters.task_status }, 'Tareas: todas'),
      el('option', { value: 'pending', selected: filters.task_status === 'pending' }, 'Con tareas pendientes'),
      el('option', { value: 'completed', selected: filters.task_status === 'completed' }, 'Tareas completadas'),
      el('option', { value: 'has_tasks', selected: filters.task_status === 'has_tasks' }, 'Con árbol de tareas'),
      el('option', { value: 'no_tasks', selected: filters.task_status === 'no_tasks' }, 'Sin tareas')
    ),
    el(
      'select',
      {
        className: 'select input-inline',
        'aria-label': 'Filtrar por relación',
        dataset: { testid: 'filter-relation-type' },
        onChange: (e) => update('relation_type', e.target.value),
      },
      el('option', { value: '', selected: !filters.relation_type }, 'Relación: todas'),
      RELATION_TYPES.map((rt) => el('option', { value: rt.id, selected: filters.relation_type === rt.id }, rt.label))
    ),
    el(
      'button',
      {
        type: 'button',
        className: `btn btn-sm ${filters.has_images === 'true' ? 'is-active' : ''}`,
        dataset: { testid: 'filter-has-images' },
        onClick: () => update('has_images', filters.has_images === 'true' ? '' : 'true'),
      },
      '🖼️ Imágenes'
    ),
    el(
      'button',
      {
        type: 'button',
        className: `btn btn-sm ${filters.has_links === 'true' ? 'is-active' : ''}`,
        dataset: { testid: 'filter-has-links' },
        onClick: () => update('has_links', filters.has_links === 'true' ? '' : 'true'),
      },
      '🔗 Enlaces'
    ),
    el(
      'button',
      {
        type: 'button',
        className: `btn btn-sm ${filters.has_relations === 'true' ? 'is-active' : ''}`,
        dataset: { testid: 'filter-has-relations' },
        onClick: () => update('has_relations', filters.has_relations === 'true' ? '' : 'true'),
      },
      '↔ Relaciones'
    ),
    el(
      'span',
      { className: 'muted tabular-nums', style: { fontSize: '12px', marginLeft: 'auto' }, dataset: { testid: 'filter-count' } },
      `${filteredCards} / ${totalCards} tarjetas`
    ),
    el(
      'button',
      {
        type: 'button',
        className: 'btn btn-ghost btn-sm',
        dataset: { testid: 'filter-clear-btn' },
        onClick: () => handlers.onClearFilters?.(),
      },
      'Limpiar'
    )
  );
}
