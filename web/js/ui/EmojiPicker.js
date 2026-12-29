import { el } from './dom.js';
import { searchEmojis } from '../core/emoji.js';

/**
 * Render-only offline categorized emoji picker.
 */
export function renderEmojiPicker({ emoji = '', emojis = [], searchQuery = '', open = false }, handlers) {
  const categories = searchEmojis(searchQuery);

  return el(
    'div',
    null,
    el(
      'div',
      { className: 'inline-form' },
      el('span', { className: 'meta-chip' }, emoji ? `Principal: ${emoji}` : 'Sin emoji principal'),
      emoji
        ? el(
            'button',
            {
              type: 'button',
              className: 'btn btn-ghost btn-sm',
              onClick: () => handlers.onSetEmoji?.(''),
            },
            'Quitar'
          )
        : null,
      el(
        'button',
        {
          type: 'button',
          className: 'btn btn-sm',
          dataset: { testid: 'toggle-emoji-picker' },
          onClick: () => handlers.onToggleEmojiPicker?.(),
        },
        open ? 'Ocultar selector' : 'Elegir emoji'
      )
    ),
    emojis.length > 0
      ? el(
          'div',
          { style: { display: 'flex', gap: '4px', flexWrap: 'wrap', marginTop: '6px' } },
          emojis.map((em) =>
            el(
              'button',
              {
                type: 'button',
                className: 'meta-chip',
                title: 'Quitar etiqueta emoji',
                onClick: () => handlers.onRemoveEmojiTag?.(em),
              },
              `${em} ×`
            )
          )
        )
      : null,
    open
      ? el(
          'div',
          { className: 'emoji-picker', dataset: { testid: 'emoji-picker' } },
          el('input', {
            type: 'search',
            className: 'input',
            placeholder: 'Buscar emoji o :codigo: (ej. rocket, bug)…',
            value: searchQuery,
            dataset: { testid: 'emoji-search-input' },
            onInput: (e) => handlers.onSearchEmoji?.(e.target.value),
          }),
          categories.map((cat) =>
            el(
              'div',
              { style: { marginTop: '8px' } },
              el('div', { className: 'muted', style: { fontSize: '11px', fontWeight: '600' } }, cat.name),
              el(
                'div',
                { className: 'emoji-grid' },
                cat.items.map((item) =>
                  el(
                    'button',
                    {
                      type: 'button',
                      className: 'emoji-btn',
                      title: `:${item.code}: (${item.label})`,
                      dataset: { emoji: item.emoji },
                      onClick: () => handlers.onPickEmoji?.(item.emoji),
                    },
                    item.emoji
                  )
                )
              )
            )
          )
        )
      : null
  );
}
