import { el } from './dom.js';
import { renderMarkdown } from '../core/markdown.js';

/**
 * Render-only Markdown editor with Edit / Preview tabs and sanitized HTML output.
 */
export function renderMarkdownEditor({ description = '', tab = 'edit' }, handlers) {
  let textarea;
  const isPreview = tab === 'preview';

  return el(
    'div',
    null,
    el(
      'div',
      { className: 'md-tabs' },
      el(
        'button',
        {
          type: 'button',
          className: `btn btn-sm ${!isPreview ? 'is-active' : ''}`,
          dataset: { testid: 'md-tab-edit' },
          onClick: () => handlers.onChangeMarkdownTab?.('edit'),
        },
        'Editar'
      ),
      el(
        'button',
        {
          type: 'button',
          className: `btn btn-sm ${isPreview ? 'is-active' : ''}`,
          dataset: { testid: 'md-tab-preview' },
          onClick: () => handlers.onChangeMarkdownTab?.('preview'),
        },
        'Vista previa'
      ),
      !isPreview
        ? el(
            'button',
            {
              type: 'button',
              className: 'btn btn-primary btn-sm',
              style: { marginLeft: 'auto' },
              dataset: { testid: 'save-description-btn' },
              onClick: () => handlers.onSaveDescription?.(textarea ? textarea.value : description),
            },
            'Guardar descripción'
          )
        : null
    ),
    isPreview
      ? el(
          'div',
          { className: 'md-preview', dataset: { testid: 'md-preview' } },
          description.trim()
            ? renderMarkdown(description)
            : el('p', { className: 'muted' }, 'Sin descripción todavía.')
        )
      : (textarea = el('textarea', {
          className: 'textarea',
          rows: '5',
          placeholder: 'Escribe en Markdown (# título, **negrita**, `código`, [enlace](https://...), :rocket:)…',
          value: description,
          dataset: { testid: 'md-textarea' },
          onInput: (e) => handlers.onDraftDescription?.(e.target.value),
        }))
  );
}
