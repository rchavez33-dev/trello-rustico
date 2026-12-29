/**
 * Offline categorized Unicode emoji catalog and :shortcode: resolver (DOM-free).
 */
export const EMOJI_CATEGORIES = [
  {
    name: 'Estado',
    items: [
      { emoji: '✅', code: 'check', label: 'completado hecho listo' },
      { emoji: '🚧', code: 'wip', label: 'en progreso construccion' },
      { emoji: '⏳', code: 'hourglass', label: 'pendiente espera' },
      { emoji: '🔒', code: 'lock', label: 'bloqueado seguridad' },
      { emoji: '🚀', code: 'rocket', label: 'lanzamiento despliegue' },
      { emoji: '🧪', code: 'test', label: 'pruebas qa laboratorio' },
    ],
  },
  {
    name: 'Prioridad',
    items: [
      { emoji: '🔥', code: 'fire', label: 'urgente critica fuego' },
      { emoji: '⚠️', code: 'warning', label: 'alerta cuidado aviso' },
      { emoji: '📌', code: 'pin', label: 'fijado importante' },
      { emoji: '⭐', code: 'star', label: 'destacado favorito' },
      { emoji: '🎯', code: 'target', label: 'objetivo meta' },
      { emoji: '🛑', code: 'stop', label: 'detenido bloqueador' },
    ],
  },
  {
    name: 'Trabajo',
    items: [
      { emoji: '💻', code: 'code', label: 'codigo desarrollo' },
      { emoji: '🐛', code: 'bug', label: 'error defecto bug' },
      { emoji: '📐', code: 'design', label: 'arquitectura diseño' },
      { emoji: '📄', code: 'doc', label: 'documento especificacion' },
      { emoji: '🗂️', code: 'folder', label: 'archivo organizacion' },
      { emoji: '🔧', code: 'wrench', label: 'ajuste mantenimiento' },
    ],
  },
  {
    name: 'Comunicación',
    items: [
      { emoji: '💬', code: 'chat', label: 'comentario discusion' },
      { emoji: '📢', code: 'announce', label: 'aviso anuncio' },
      { emoji: '🔗', code: 'link', label: 'enlace vinculo' },
      { emoji: '💡', code: 'idea', label: 'idea sugerencia' },
      { emoji: '👀', code: 'review', label: 'revision observar' },
      { emoji: '👍', code: 'ok', label: 'aprobado bien' },
    ],
  },
  {
    name: 'Símbolos',
    items: [
      { emoji: '🏷️', code: 'tag', label: 'etiqueta categoria' },
      { emoji: '📅', code: 'calendar', label: 'fecha calendario' },
      { emoji: '🖼️', code: 'image', label: 'imagen foto captura' },
      { emoji: '🌲', code: 'tree', label: 'arbol jerarquia' },
      { emoji: '⚡', code: 'zap', label: 'rapido rendimiento' },
      { emoji: '🛡️', code: 'shield', label: 'proteccion seguridad' },
    ],
  },
];

const SHORTCODE_MAP = new Map();
for (const cat of EMOJI_CATEGORIES) {
  for (const item of cat.items) {
    SHORTCODE_MAP.set(item.code, item.emoji);
  }
}

export function resolveShortcodes(text) {
  if (typeof text !== 'string' || !text.includes(':')) return String(text || '');
  return text.replace(/:([a-z0-9_]+):/gi, (match, code) => {
    const found = SHORTCODE_MAP.get(code.toLowerCase());
    return found || match;
  });
}

export function searchEmojis(query = '') {
  const q = String(query || '').trim().toLowerCase();
  if (!q) return EMOJI_CATEGORIES;
  return EMOJI_CATEGORIES.map((cat) => ({
    name: cat.name,
    items: cat.items.filter(
      (item) =>
        item.emoji.includes(q) ||
        item.code.includes(q) ||
        item.label.toLowerCase().includes(q)
    ),
  })).filter((cat) => cat.items.length > 0);
}
