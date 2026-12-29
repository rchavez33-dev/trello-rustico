import { el } from './dom.js';

/**
 * Render-only structured hyperlinks list and add form.
 */
export function renderLinksView({ links = [] }, handlers) {
  let titleInput;
  let urlInput;

  const form = el(
    'form',
    {
      className: 'inline-form',
      onSubmit: (e) => {
        e.preventDefault();
        const title = titleInput.value.trim();
        const url = urlInput.value.trim();
        if (!title || !url) return;
        titleInput.value = '';
        urlInput.value = '';
        handlers.onAddLink?.({ title, url });
      },
    },
    (titleInput = el('input', {
      type: 'text',
      className: 'input',
      style: { flex: '1', minWidth: '120px' },
      placeholder: 'Título del enlace',
      required: true,
      dataset: { testid: 'link-title-input' },
    })),
    (urlInput = el('input', {
      type: 'url',
      className: 'input',
      style: { flex: '2', minWidth: '180px' },
      placeholder: 'https://ejemplo.com',
      required: true,
      dataset: { testid: 'link-url-input' },
    })),
    el('button', { type: 'submit', className: 'btn btn-sm', dataset: { testid: 'link-add-btn' } }, '+ Enlace')
  );

  return el(
    'div',
    null,
    form,
    links.length === 0
      ? el('p', { className: 'muted', style: { fontSize: '12px', marginTop: '6px' } }, 'Sin enlaces adjuntos.')
      : el(
          'ul',
          { className: 'item-list', dataset: { testid: 'links-list' } },
          links.map((lnk) =>
            el(
              'li',
              { className: 'item-row' },
              el(
                'a',
                {
                  href: lnk.url,
                  target: '_blank',
                  rel: 'noopener noreferrer',
                  style: { wordBreak: 'break-all' },
                },
                lnk.title
              ),
              el(
                'button',
                {
                  type: 'button',
                  className: 'btn btn-ghost btn-icon btn-sm',
                  'aria-label': `Eliminar enlace ${lnk.title}`,
                  onClick: () => handlers.onDeleteLink?.(lnk.id),
                },
                '✕'
              )
            )
          )
        )
  );
}
