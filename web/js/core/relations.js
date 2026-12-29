/**
 * Typed card relation labels and inverse mapping (DOM-free).
 */
export const RELATION_TYPES = [
  { id: 'relates_to', label: 'Relacionada con' },
  { id: 'blocks', label: 'Bloquea a' },
  { id: 'depends_on', label: 'Depende de' },
  { id: 'duplicates', label: 'Duplica a' },
  { id: 'parent_of', label: 'Padre de' },
];

const DISPLAY_LABELS = {
  relates_to: 'Relacionada con',
  blocks: 'Bloquea a',
  blocked_by: 'Bloqueada por',
  depends_on: 'Depende de',
  required_by: 'Requerida por',
  duplicates: 'Duplica a',
  duplicated_by: 'Duplicada por',
  parent_of: 'Padre de',
  child_of: 'Hija de',
};

export function getRelationDisplayLabel(displayType) {
  return DISPLAY_LABELS[displayType] || String(displayType || '');
}
