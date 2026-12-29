import { el } from './dom.js';
import { renderColorPicker } from './ColorPicker.js';
import { renderEmojiPicker } from './EmojiPicker.js';
import { renderMarkdownEditor } from './MarkdownEditor.js';
import { renderImageGallery } from './ImageGallery.js';
import { renderLinksView } from './LinksView.js';
import { renderTaskTreeView } from './TaskTreeView.js';
import { renderRelationsView } from './RelationsView.js';

/**
 * Render-only full Card Detail modal dialog (+ optional image lightbox).
 */
export function renderCardDetailModal(props, handlers) {
  const {
    detail,
    columns = [],
    boardCards = [],
    markdownTab = 'edit',
    draftDescription = '',
    emojiPickerOpen = false,
    emojiSearch = '',
    addingSubtaskParentId = null,
    uploadingImage = false,
    lightboxAttachment = null,
  } = props;

  if (!detail || !detail.card) return null;
  const { card, attachments = [], tasks = [], task_summary, relations = [] } = detail;

  let titleInput;

  const dialog = el(
    'dialog',
    {
      className: 'app-dialog dialog-wide',
      'aria-modal': 'true',
      dataset: { testid: 'card-detail-modal' },
      onCancel: (e) => {
        e.preventDefault();
        handlers.onCloseCard?.();
      },
    },
    el(
      'div',
      { className: 'dialog-header' },
      el(
        'form',
        {
          className: 'inline-form',
          style: { flex: '1' },
          onSubmit: (e) => {
            e.preventDefault();
            const title = titleInput.value.trim();
            if (title) handlers.onSaveTitle?.(title);
          },
        },
        (titleInput = el('input', {
          type: 'text',
          className: 'input',
          style: { flex: '1', fontWeight: '600' },
          value: card.title,
          maxlength: '200',
          'aria-label': 'Título de la tarjeta',
          dataset: { testid: 'card-detail-title-input' },
        })),
        el('button', { type: 'submit', className: 'btn btn-sm', dataset: { testid: 'card-detail-save-title' } }, 'Renombrar')
      ),
      el(
        'select',
        {
          className: 'select input-inline',
          'aria-label': 'Mover a columna',
          dataset: { testid: 'card-detail-column-select' },
          onChange: (e) => handlers.onMoveCard?.(card.id, e.target.value, 0),
        },
        columns.map((c) => el('option', { value: c.id, selected: c.id === card.column_id }, c.title))
      ),
      el('button', { type: 'button', className: 'btn btn-ghost btn-icon btn-sm', 'aria-label': 'Cerrar detalle', onClick: () => handlers.onCloseCard?.() }, '✕')
    ),
    el(
      'div',
      { className: 'dialog-body' },
      lightboxAttachment
        ? el(
            'div',
            { className: 'detail-section', style: { textAlign: 'center' }, dataset: { testid: 'image-lightbox' } },
            el('img', {
              className: 'lightbox-img',
              src: lightboxAttachment.url || `/api/attachments/${lightboxAttachment.id}`,
              alt: lightboxAttachment.filename,
            }),
            el(
              'div',
              { style: { marginTop: '8px', display: 'flex', justifyContent: 'center', gap: '8px', alignItems: 'center' } },
              el('span', { className: 'muted' }, lightboxAttachment.filename),
              el('button', { type: 'button', className: 'btn btn-sm', onClick: () => handlers.onCloseLightbox?.() }, 'Cerrar vista ampliada')
            )
          )
        : null,
      el(
        'section',
        { className: 'detail-section' },
        el('div', { className: 'detail-section-title' }, 'Color de tarjeta'),
        renderColorPicker({ selectedColor: card.color }, handlers)
      ),
      el(
        'section',
        { className: 'detail-section' },
        el('div', { className: 'detail-section-title' }, 'Emojis'),
        renderEmojiPicker(
          { emoji: card.emoji, emojis: card.emojis || [], searchQuery: emojiSearch, open: emojiPickerOpen },
          handlers
        )
      ),
      el(
        'section',
        { className: 'detail-section' },
        el('div', { className: 'detail-section-title' }, 'Descripción (Markdown)'),
        renderMarkdownEditor({ description: draftDescription, tab: markdownTab }, handlers)
      ),
      el(
        'section',
        { className: 'detail-section' },
        el('div', { className: 'detail-section-title' }, 'Imágenes adjuntas'),
        renderImageGallery(
          { attachments, coverAttachmentId: card.cover_attachment_id, uploading: uploadingImage },
          handlers
        )
      ),
      el(
        'section',
        { className: 'detail-section' },
        el('div', { className: 'detail-section-title' }, 'Hipervínculos'),
        renderLinksView({ links: card.links || [] }, handlers)
      ),
      el(
        'section',
        { className: 'detail-section' },
        el('div', { className: 'detail-section-title' }, 'Árbol de tareas'),
        renderTaskTreeView(
          { tasks, taskSummary: task_summary || card.task_summary, addingParentId: addingSubtaskParentId },
          handlers
        )
      ),
      el(
        'section',
        { className: 'detail-section' },
        el('div', { className: 'detail-section-title' }, 'Relaciones entre tarjetas'),
        renderRelationsView({ cardId: card.id, relations, boardCards }, handlers)
      )
    ),
    el(
      'div',
      { className: 'dialog-footer', style: { justifyContent: 'space-between' } },
      el(
        'button',
        {
          type: 'button',
          className: 'btn btn-danger btn-sm',
          dataset: { testid: 'card-delete-btn' },
          onClick: () => handlers.onDeleteCard?.(card),
        },
        'Eliminar tarjeta'
      ),
      el(
        'button',
        {
          type: 'button',
          className: 'btn btn-sm',
          onClick: () => handlers.onCloseCard?.(),
        },
        'Cerrar'
      )
    )
  );

  return dialog;
}
