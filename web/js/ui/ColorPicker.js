import { el } from './dom.js';
import { CARD_COLORS, normalizeCardColor } from '../core/cardColors.js';

/**
 * Render-only sober per-card color selector.
 */
export function renderColorPicker({ selectedColor = 'none' }, handlers) {
  const current = normalizeCardColor(selectedColor);
  return el(
    'div',
    { className: 'color-swatches', role: 'radiogroup', 'aria-label': 'Color de tarjeta' },
    CARD_COLORS.map((c) =>
      el(
        'button',
        {
          type: 'button',
          role: 'radio',
          'aria-checked': String(current === c.id),
          className: `color-swatch ${current === c.id ? 'is-selected' : ''}`,
          dataset: { testid: `color-${c.id}` },
          onClick: () => handlers.onSelectColor?.(c.id),
        },
        el('span', { className: 'swatch-dot', dataset: { color: c.id }, 'aria-hidden': 'true' }),
        c.label
      )
    )
  );
}
