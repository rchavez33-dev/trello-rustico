import { createHttpClient } from '../core/httpClient.js';
import { createAuthService } from '../core/authService.js';
import { createBoardService } from '../core/boardService.js';
import { createSessionGuard } from '../core/sessionGuard.js';
import { createStore } from '../core/store.js';
import { createToastManager } from '../core/toastManager.js';
import { createDialogManager } from '../core/dialogManager.js';
import { createEmptyFilters, countActiveFilters } from '../core/filters.js';

import { mount } from '../ui/dom.js';
import { renderHeader } from '../ui/Header.js';
import { renderAuthView } from '../ui/AuthView.js';
import { renderFilterBar } from '../ui/FilterBar.js';
import { renderBoardView } from '../ui/BoardView.js';
import { renderFormModal } from '../ui/FormModal.js';
import { renderCardDetailModal } from '../ui/CardDetailModal.js';
import { renderToastContainer } from '../ui/ToastContainer.js';
import { syncConfirmDialog } from '../ui/ConfirmDialog.js';
import { syncSessionCountdownDialog } from '../ui/SessionCountdownDialog.js';

import { createActions } from './actions.js';
import { attachActivityAdapter } from './activityAdapter.js';

const headerRoot = document.getElementById('header-root');
const filterRoot = document.getElementById('filter-root');
const mainRoot = document.getElementById('main-root');
const modalRoot = document.getElementById('modal-root');
const dialogRoot = document.getElementById('dialog-root');
const sessionDialogRoot = document.getElementById('session-dialog-root');
const toastRoot = document.getElementById('toast-root');

const store = createStore({
  bootstrapped: false,
  user: null,
  authMode: 'login',
  authLoading: false,
  authError: '',
  authNotice: '',
  boards: [],
  activeBoardId: '',
  boardSnapshot: null,
  boardLoading: false,
  filtersOpen: false,
  filters: createEmptyFilters(),
  formModal: null,
  cardDetail: null,
  markdownTab: 'edit',
  draftDescription: '',
  emojiPickerOpen: false,
  emojiSearch: '',
  addingSubtaskParentId: null,
  uploadingImage: false,
  lightboxAttachment: null,
  sessionSnapshot: { state: 'IDLE' },
});

const toastManager = createToastManager();
const dialogManager = createDialogManager();

let actions;

const sessionGuard = createSessionGuard({
  onChange: (snap) => {
    store.setState({ sessionSnapshot: snap });
    syncSessionCountdownDialog(sessionDialogRoot, snap, {
      onExtend: () => actions.extendSession(),
      onLogout: () => actions.logout(),
    });
  },
  onExpire: () => {
    actions.expireSession();
  },
});

const http = createHttpClient({
  onSessionExpired: () => {
    actions.expireSession();
  },
  onActivity: (sessionInfo) => {
    if (sessionInfo) {
      sessionGuard.syncFromServer(sessionInfo);
    } else if (sessionGuard.getSnapshot().state === 'ACTIVE') {
      sessionGuard.recordActivity();
    }
  },
});

const authService = createAuthService(http);
const boardService = createBoardService(http);

actions = createActions({
  store,
  authService,
  boardService,
  sessionGuard,
  toastManager,
  dialogManager,
});

attachActivityAdapter({
  sessionGuard,
  onKeepalive: () => actions.keepalive(),
});

// Global uncaught error handling
window.addEventListener('error', (ev) => {
  toastManager.error(ev.message || 'Error inesperado en la aplicación');
});
window.addEventListener('unhandledrejection', (ev) => {
  const msg = ev.reason?.message || 'Error en operación asíncrona';
  toastManager.error(msg);
});

toastManager.subscribe((toasts) => {
  mount(toastRoot, renderToastContainer(toasts, { onDismiss: (id) => toastManager.dismiss(id) }));
});

dialogManager.subscribe((dlg) => {
  syncConfirmDialog(dialogRoot, dlg, {
    onConfirm: () => dialogManager.accept(),
    onCancel: () => dialogManager.cancel(),
  });
});

let lastModalKey = '';

function renderAll(state) {
  mount(
    headerRoot,
    renderHeader(
      {
        user: state.user,
        boards: state.boards,
        activeBoardId: state.activeBoardId,
        filtersOpen: state.filtersOpen,
        activeFilterCount: countActiveFilters(state.filters),
        sessionState: state.sessionSnapshot?.state || 'IDLE',
      },
      {
        onSelectBoard: (id) => actions.loadBoard(id),
        onOpenCreateBoard: () => store.setState({ formModal: { mode: 'create-board', initialTitle: '', initialDescription: '' } }),
        onOpenEditBoard: () => {
          const b = state.boardSnapshot?.board;
          if (b) store.setState({ formModal: { mode: 'edit-board', initialTitle: b.title, initialDescription: b.description || '' } });
        },
        onDeleteBoard: () => actions.deleteActiveBoard(),
        onToggleFilters: () => store.setState({ filtersOpen: !state.filtersOpen }),
        onLogout: () => actions.logout(),
      }
    )
  );

  if (!state.bootstrapped) {
    mount(filterRoot, null);
    return;
  }

  if (!state.user) {
    mount(filterRoot, null);
    mount(
      mainRoot,
      renderAuthView(
        {
          mode: state.authMode,
          loading: state.authLoading,
          errorMessage: state.authError,
          noticeMessage: state.authNotice,
        },
        {
          onSwitchMode: (mode) => store.setState({ authMode: mode, authError: '' }),
          onLogin: (creds) => actions.login(creds),
          onRegister: (creds) => actions.register(creds),
        }
      )
    );
    mount(modalRoot, null);
    lastModalKey = '';
    return;
  }

  const snap = state.boardSnapshot;
  mount(
    filterRoot,
    renderFilterBar(
      {
        open: state.filtersOpen,
        filters: state.filters,
        columns: snap?.columns || [],
        totalCards: snap?.total_cards ?? (snap?.cards?.length || 0),
        filteredCards: snap?.filtered_cards ?? (snap?.cards?.length || 0),
      },
      {
        onChangeFilter: (next) => actions.setFilters(next),
        onClearFilters: () => actions.clearFilters(),
      }
    )
  );

  mount(
    mainRoot,
    renderBoardView(
      {
        board: snap?.board || null,
        columns: snap?.columns || [],
        cards: snap?.cards || [],
        loading: state.boardLoading,
      },
      {
        onOpenCreateBoard: () => store.setState({ formModal: { mode: 'create-board', initialTitle: '', initialDescription: '' } }),
        onCreateColumn: (title) => actions.createColumn(title),
        onOpenRenameColumn: (col) => store.setState({ formModal: { mode: 'rename-column', columnId: col.id, initialTitle: col.title } }),
        onMoveColumn: (colId, pos) => actions.moveColumn(colId, pos),
        onDeleteColumn: (col) => actions.deleteColumn(col),
        onCreateCard: (colId, title) => actions.createCard(colId, title),
        onOpenCard: (cardId) => actions.openCard(cardId),
        onMoveCard: (cardId, targetColId, pos) => actions.moveCard(cardId, targetColId, pos),
      }
    )
  );

  // Render active modal (FormModal or CardDetailModal)
  if (state.formModal) {
    const dlg = renderFormModal(state.formModal, {
      onClose: () => store.setState({ formModal: null }),
      onSubmit: (data) => actions.submitFormModal(data),
    });
    mount(modalRoot, dlg);
    if (dlg && typeof dlg.showModal === 'function') dlg.showModal();
    lastModalKey = `form:${state.formModal.mode}`;
  } else if (state.cardDetail) {
    const dlg = renderCardDetailModal(
      {
        detail: state.cardDetail,
        columns: snap?.columns || [],
        boardCards: snap?.cards || [],
        markdownTab: state.markdownTab,
        draftDescription: state.draftDescription,
        emojiPickerOpen: state.emojiPickerOpen,
        emojiSearch: state.emojiSearch,
        addingSubtaskParentId: state.addingSubtaskParentId,
        uploadingImage: state.uploadingImage,
        lightboxAttachment: state.lightboxAttachment,
      },
      {
        onCloseCard: () => actions.closeCard(),
        onSaveTitle: (title) => actions.updateActiveCard({ title }, 'Título actualizado'),
        onMoveCard: (cardId, targetColId, pos) => actions.moveCard(cardId, targetColId, pos),
        onDeleteCard: (card) => actions.deleteCard(card),
        onSelectColor: (color) => actions.updateActiveCard({ color }, 'Color actualizado'),
        onSetEmoji: (emoji) => actions.updateActiveCard({ emoji }, 'Emoji actualizado'),
        onToggleEmojiPicker: () => store.setState({ emojiPickerOpen: !state.emojiPickerOpen }),
        onSearchEmoji: (q) => store.setState({ emojiSearch: q }),
        onPickEmoji: (emoji) => actions.pickEmoji(emoji),
        onRemoveEmojiTag: (emoji) => actions.removeEmojiTag(emoji),
        onChangeMarkdownTab: (tab) => store.setState({ markdownTab: tab }),
        onDraftDescription: (val) => {
          // Update draft without tearing down focused textarea
          state.draftDescription = val;
        },
        onSaveDescription: (description) => actions.updateActiveCard({ description }, 'Descripción guardada'),
        onUploadImage: (file) => actions.uploadImage(file),
        onSetCover: (coverId) => actions.updateActiveCard({ cover_attachment_id: coverId }, coverId ? 'Portada actualizada' : 'Portada quitada'),
        onDeleteAttachment: (att) => actions.deleteAttachment(att),
        onOpenLightbox: (att) => store.setState({ lightboxAttachment: att }),
        onCloseLightbox: () => store.setState({ lightboxAttachment: null }),
        onAddLink: (lnk) => actions.addLink(lnk),
        onDeleteLink: (id) => actions.deleteLink(id),
        onStartAddSubtask: (parentId) => store.setState({ addingSubtaskParentId: parentId }),
        onCreateTask: (parentId, title) => actions.createTask(parentId, title),
        onToggleTask: (taskId, completed, hasChildren) => actions.toggleTask(taskId, completed, hasChildren),
        onDeleteTask: (node) => actions.deleteTask(node),
        onCreateRelation: (rel) => actions.createRelation(rel),
        onDeleteRelation: (id) => actions.deleteRelation(id),
        onOpenCard: (cardId) => actions.openCard(cardId),
      }
    );
    mount(modalRoot, dlg);
    if (dlg && typeof dlg.showModal === 'function') dlg.showModal();
    lastModalKey = `card:${state.cardDetail.card.id}`;
  } else if (lastModalKey) {
    mount(modalRoot, null);
    lastModalKey = '';
  }
}

store.subscribe(renderAll);
renderAll(store.getState());
actions.bootstrap();
