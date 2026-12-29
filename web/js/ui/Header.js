import { el } from './dom.js';

/**
 * Render-only sticky header containing all global navigation and workspace controls.
 */
export function renderHeader(props, handlers) {
  const {
    user,
    boards = [],
    activeBoardId = '',
    filtersOpen = false,
    activeFilterCount = 0,
    sessionState = 'IDLE',
  } = props;

  const brand = el(
    'div',
    { className: 'brand-mark' },
    el('span', { className: 'brand-square', 'aria-hidden': 'true' }, el('span'), el('span')),
    el('span', null, 'Trello Rústico')
  );

  if (!user) {
    return el(
      'header',
      { className: 'app-header', role: 'banner' },
      el('div', { className: 'header-group' }, brand),
      el('div', { className: 'header-group' }, el('span', { className: 'muted' }, 'Acceso por API REST'))
    );
  }

  const boardSelect = el(
    'select',
    {
      className: 'select input-inline',
      'aria-label': 'Seleccionar tablero',
      dataset: { testid: 'board-selector' },
      onChange: (e) => handlers.onSelectBoard?.(e.target.value),
    },
    boards.length === 0
      ? el('option', { value: '' }, 'Sin tableros')
      : boards.map((b) =>
          el('option', { value: b.id, selected: b.id === activeBoardId }, b.title)
        )
  );

  const leftNav = el(
    'nav',
    { className: 'header-group', 'aria-label': 'Navegación principal' },
    brand,
    boardSelect,
    el(
      'button',
      {
        type: 'button',
        className: 'btn btn-primary btn-sm',
        dataset: { testid: 'new-board-btn' },
        onClick: () => handlers.onOpenCreateBoard?.(),
      },
      '+ Tablero'
    ),
    activeBoardId
      ? el(
          'button',
          {
            type: 'button',
            className: 'btn btn-sm',
            dataset: { testid: 'edit-board-btn' },
            onClick: () => handlers.onOpenEditBoard?.(),
          },
          'Editar'
        )
      : null,
    activeBoardId
      ? el(
          'button',
          {
            type: 'button',
            className: 'btn btn-danger btn-sm',
            dataset: { testid: 'delete-board-btn' },
            onClick: () => handlers.onDeleteBoard?.(),
          },
          'Eliminar'
        )
      : null,
    activeBoardId
      ? el(
          'button',
          {
            type: 'button',
            className: `btn btn-sm ${filtersOpen || activeFilterCount > 0 ? 'is-active' : ''}`,
            'aria-expanded': String(Boolean(filtersOpen)),
            dataset: { testid: 'toggle-filters-btn' },
            onClick: () => handlers.onToggleFilters?.(),
          },
          activeFilterCount > 0 ? `Filtros (${activeFilterCount})` : 'Filtros'
        )
      : null
  );

  const isWarning = sessionState === 'WARNING';
  const rightControls = el(
    'div',
    { className: 'header-group' },
    el(
      'span',
      {
        className: 'session-pill',
        title: isWarning ? 'Sesión próxima a expirar' : 'Sesión activa',
        dataset: { testid: 'user-email' },
      },
      el('span', { className: `session-dot ${isWarning ? 'is-warning' : ''}`, 'aria-hidden': 'true' }),
      user.email
    ),
    el(
      'button',
      {
        type: 'button',
        className: 'btn btn-sm',
        dataset: { testid: 'logout-btn' },
        onClick: () => handlers.onLogout?.(),
      },
      'Salir'
    )
  );

  return el('header', { className: 'app-header', role: 'banner' }, leftNav, rightControls);
}
