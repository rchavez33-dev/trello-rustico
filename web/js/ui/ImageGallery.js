import { el } from './dom.js';

/**
 * Render-only image attachment gallery with upload, cover toggle, lightbox trigger, and delete.
 */
export function renderImageGallery({ attachments = [], coverAttachmentId = '', uploading = false }, handlers) {
  return el(
    'div',
    null,
    el(
      'div',
      { className: 'inline-form' },
      el(
        'label',
        { className: 'btn btn-sm' },
        uploading ? 'Subiendo…' : '+ Subir imagen (PNG/JPEG/GIF/WEBP)',
        el('input', {
          type: 'file',
          accept: 'image/png,image/jpeg,image/gif,image/webp',
          className: 'sr-only',
          disabled: uploading,
          dataset: { testid: 'attachment-file-input' },
          onChange: (e) => {
            const file = e.target.files?.[0];
            e.target.value = '';
            if (file) handlers.onUploadImage?.(file);
          },
        })
      )
    ),
    attachments.length === 0
      ? el('p', { className: 'muted', style: { fontSize: '12px', marginTop: '6px' } }, 'Sin imágenes adjuntas.')
      : el(
          'div',
          { className: 'image-gallery', dataset: { testid: 'image-gallery' } },
          attachments.map((att) => {
            const isCover = att.id === coverAttachmentId;
            const url = att.url || `/api/attachments/${att.id}`;
            return el(
              'div',
              { className: 'gallery-item', dataset: { attachmentId: att.id } },
              el('img', {
                className: 'gallery-thumb',
                src: url,
                alt: att.filename,
                loading: 'lazy',
                onClick: () => handlers.onOpenLightbox?.(att),
              }),
              el(
                'div',
                { className: 'gallery-actions' },
                el(
                  'button',
                  {
                    type: 'button',
                    className: `btn btn-ghost btn-sm ${isCover ? 'is-active' : ''}`,
                    title: isCover ? 'Quitar portada' : 'Usar como portada',
                    onClick: () => handlers.onSetCover?.(isCover ? '' : att.id),
                  },
                  isCover ? '★ Portada' : 'Portada'
                ),
                el(
                  'button',
                  {
                    type: 'button',
                    className: 'btn btn-ghost btn-icon btn-sm',
                    'aria-label': `Eliminar ${att.filename}`,
                    onClick: () => handlers.onDeleteAttachment?.(att),
                  },
                  '✕'
                )
              )
            );
          })
        )
  );
}
