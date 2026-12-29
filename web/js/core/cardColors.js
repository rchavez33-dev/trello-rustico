/**
 * Strict allowlist of 8 sober card color presets (DOM-free).
 */
export const CARD_COLORS = [
  { id: 'none', label: 'Sin color' },
  { id: 'navy', label: 'Azul marino' },
  { id: 'steel', label: 'Acero' },
  { id: 'slate', label: 'Pizarra' },
  { id: 'sage', label: 'Salvia' },
  { id: 'amber', label: 'Ámbar' },
  { id: 'burgundy', label: 'Borgoña' },
  { id: 'plum', label: 'Ciruela' },
];

const COLOR_SET = new Set(CARD_COLORS.map((c) => c.id));

export function normalizeCardColor(color) {
  const c = String(color || '').trim().toLowerCase();
  return COLOR_SET.has(c) ? c : 'none';
}

export function getCardColorLabel(color) {
  const found = CARD_COLORS.find((c) => c.id === normalizeCardColor(color));
  return found ? found.label : 'Sin color';
}
