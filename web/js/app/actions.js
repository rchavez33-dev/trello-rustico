import { normalizeError } from '../core/errors.js';
import { createEmptyFilters } from '../core/filters.js';
import { validateImageFile } from '../core/imageValidator.js';

/**
 * Application actions layer coordinating core services, state store, toasts, dialogs, and session guard.
 */
export function createActions({ store, authService, boardService, sessionGuard, toastManager, dialogManager }) {
  function handleError(err, fallbackMsg) {
    const e = normalizeError(err);
    toastManager.error(e.message || fallbackMsg || 'Ocurrió un error');
    return e;
  }

  function resetWorkspace(noticeMessage = '') {
    sessionGuard.stop();
    store.setState({
      bootstrapped: true,
      user: null,
      authMode: 'login',
      authLoading: false,
      authError: '',
      authNotice: noticeMessage,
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
    });
  }

  async function loadBoardsAndSelect(preferredBoardId = '') {
    store.setState({ boardLoading: true });
    try {
      const res = await boardService.listBoards();
      const boards = res?.boards || [];
      const currentId = preferredBoardId || store.getState().activeBoardId;
      const targetId = boards.some((b) => b.id === currentId) ? currentId : (boards[0]?.id || '');
      store.setState({ boards, activeBoardId: targetId });
      if (targetId) {
        await loadBoard(targetId);
      } else {
        store.setState({ boardSnapshot: null, boardLoading: false });
      }
    } catch (err) {
      store.setState({ boardLoading: false });
      handleError(err);
    }
  }

  async function loadBoard(boardId, filtersOverride = null) {
    if (!boardId) {
      store.setState({ boardSnapshot: null, boardLoading: false });
      return;
    }
    const filters = filtersOverride || store.getState().filters;
    store.setState({ boardLoading: true, activeBoardId: boardId });
    try {
      const snap = await boardService.getBoard(boardId, filters);
      store.setState({ boardSnapshot: snap, boardLoading: false });
    } catch (err) {
      store.setState({ boardLoading: false });
      handleError(err);
    }
  }

  async function refreshActiveCard(cardId) {
    if (!cardId) return;
    try {
      const detail = await boardService.getCard(cardId);
      store.setState({
        cardDetail: detail,
        draftDescription: detail.card?.description || '',
      });
    } catch (err) {
      handleError(err);
    }
  }

  async function bootstrap() {
    try {
      const res = await authService.me({ peek: true });
      if (res?.user) {
        store.setState({ bootstrapped: true, user: res.user, authNotice: '', authError: '' });
        if (res.session) sessionGuard.syncFromServer(res.session);
        await loadBoardsAndSelect();
        return;
      }
    } catch {
      // Not authenticated yet
    }
    resetWorkspace('');
  }

  async function login({ email, password }) {
    store.setState({ authLoading: true, authError: '', authNotice: '' });
    try {
      const res = await authService.login({ email, password });
      store.setState({ user: res.user, authLoading: false, authError: '' });
      if (res.session) sessionGuard.syncFromServer(res.session);
      toastManager.success(`Bienvenido, ${res.user.email}`);
      await loadBoardsAndSelect();
    } catch (err) {
      const e = normalizeError(err);
      store.setState({ authLoading: false, authError: e.message });
      toastManager.error(e.message);
    }
  }

  async function register({ email, password, name }) {
    store.setState({ authLoading: true, authError: '', authNotice: '' });
    try {
      const res = await authService.register({ email, password, name });
      store.setState({ user: res.user, authLoading: false, authError: '' });
      if (res.session) sessionGuard.syncFromServer(res.session);
      toastManager.success('Cuenta creada e iniciada correctamente');
      await loadBoardsAndSelect();
    } catch (err) {
      const e = normalizeError(err);
      store.setState({ authLoading: false, authError: e.message });
      toastManager.error(e.message);
    }
  }

  async function logout({ reason = '', silent = false } = {}) {
    try {
      await authService.logout();
    } catch {
      // Ignore if session already expired
    }
    resetWorkspace(reason);
    if (!silent) {
      toastManager.info(reason || 'Sesión cerrada');
    }
  }

  async function extendSession() {
    try {
      const res = await authService.extend();
      if (res?.session) {
        sessionGuard.syncFromServer(res.session);
      }
      toastManager.success('Sesión extendida');
    } catch (err) {
      handleError(err);
      resetWorkspace('Tu sesión ha expirado por inactividad.');
    }
  }

  async function expireSession() {
    await logout({
      reason: 'Tu sesión se cerró automáticamente tras 6 minutos de inactividad.',
      silent: true,
    });
    toastManager.warning('Sesión cerrada automáticamente por inactividad');
  }

  async function keepalive() {
    if (!store.getState().user) return;
    try {
      const res = await authService.me({ peek: false });
      if (res?.session) {
        sessionGuard.syncFromServer(res.session);
      }
    } catch {
      // Handled by httpClient if session expired
    }
  }

  // --- Boards & Columns ---

  async function submitFormModal({ title, description }) {
    const modal = store.getState().formModal;
    if (!modal) return;
    try {
      if (modal.mode === 'create-board') {
        const res = await boardService.createBoard({ title, description: description || '', default_columns: true });
        store.setState({ formModal: null });
        toastManager.success('Tablero creado');
        await loadBoardsAndSelect(res.board.id);
      } else if (modal.mode === 'edit-board') {
        const boardId = store.getState().activeBoardId;
        await boardService.updateBoard(boardId, { title, description: description || '' });
        store.setState({ formModal: null });
        toastManager.success('Tablero actualizado');
        await loadBoardsAndSelect(boardId);
      } else if (modal.mode === 'rename-column' && modal.columnId) {
        await boardService.updateColumn(modal.columnId, { title });
        store.setState({ formModal: null });
        toastManager.success('Columna renombrada');
        await loadBoard(store.getState().activeBoardId);
      }
    } catch (err) {
      handleError(err);
    }
  }

  async function deleteActiveBoard() {
    const snap = store.getState().boardSnapshot;
    if (!snap?.board) return;
    const ok = await dialogManager.confirm({
      title: 'Eliminar tablero',
      message: `¿Seguro que deseas eliminar el tablero "${snap.board.title}" y todas sus columnas, tarjetas, imágenes y relaciones? Esta acción no se puede deshacer.`,
      confirmLabel: 'Eliminar tablero',
      cancelLabel: 'Cancelar',
      danger: true,
    });
    if (!ok) return;
    try {
      await boardService.deleteBoard(snap.board.id);
      toastManager.success('Tablero eliminado');
      await loadBoardsAndSelect('');
    } catch (err) {
      handleError(err);
    }
  }

  async function createColumn(title) {
    const boardId = store.getState().activeBoardId;
    if (!boardId) return;
    try {
      await boardService.createColumn(boardId, { title });
      toastManager.success('Columna creada');
      await loadBoard(boardId);
    } catch (err) {
      handleError(err);
    }
  }

  async function moveColumn(columnId, position) {
    try {
      await boardService.moveColumn(columnId, position);
      await loadBoard(store.getState().activeBoardId);
    } catch (err) {
      handleError(err);
    }
  }

  async function deleteColumn(column) {
    const ok = await dialogManager.confirm({
      title: 'Eliminar columna',
      message: `¿Eliminar la columna "${column.title}" y todas las tarjetas que contiene?`,
      confirmLabel: 'Eliminar columna',
      cancelLabel: 'Cancelar',
      danger: true,
    });
    if (!ok) return;
    try {
      await boardService.deleteColumn(column.id);
      toastManager.success('Columna eliminada');
      await loadBoard(store.getState().activeBoardId);
    } catch (err) {
      handleError(err);
    }
  }

  // --- Cards ---

  async function createCard(columnId, title) {
    try {
      await boardService.createCard(columnId, { title });
      toastManager.success('Tarjeta creada');
      await loadBoard(store.getState().activeBoardId);
    } catch (err) {
      handleError(err);
    }
  }

  async function openCard(cardId) {
    try {
      const detail = await boardService.getCard(cardId);
      store.setState({
        cardDetail: detail,
        markdownTab: 'edit',
        draftDescription: detail.card?.description || '',
        emojiPickerOpen: false,
        emojiSearch: '',
        addingSubtaskParentId: null,
        lightboxAttachment: null,
      });
    } catch (err) {
      handleError(err);
    }
  }

  function closeCard() {
    store.setState({
      cardDetail: null,
      emojiPickerOpen: false,
      addingSubtaskParentId: null,
      lightboxAttachment: null,
    });
  }

  async function updateActiveCard(patch, successMsg = '') {
    const cardId = store.getState().cardDetail?.card?.id;
    if (!cardId) return;
    try {
      await boardService.updateCard(cardId, patch);
      if (successMsg) toastManager.success(successMsg);
      await Promise.all([refreshActiveCard(cardId), loadBoard(store.getState().activeBoardId)]);
    } catch (err) {
      handleError(err);
    }
  }

  async function moveCard(cardId, targetColumnId, position) {
    try {
      await boardService.moveCard(cardId, targetColumnId, position);
      await loadBoard(store.getState().activeBoardId);
      if (store.getState().cardDetail?.card?.id === cardId) {
        await refreshActiveCard(cardId);
      }
    } catch (err) {
      handleError(err);
    }
  }

  async function deleteCard(card) {
    const ok = await dialogManager.confirm({
      title: 'Eliminar tarjeta',
      message: `¿Eliminar la tarjeta "${card.title}" junto con sus tareas, imágenes y relaciones?`,
      confirmLabel: 'Eliminar tarjeta',
      cancelLabel: 'Cancelar',
      danger: true,
    });
    if (!ok) return;
    try {
      await boardService.deleteCard(card.id);
      closeCard();
      toastManager.success('Tarjeta eliminada');
      await loadBoard(store.getState().activeBoardId);
    } catch (err) {
      handleError(err);
    }
  }

  // --- Emojis ---

  async function pickEmoji(emoji) {
    const card = store.getState().cardDetail?.card;
    if (!card) return;
    const currentTags = Array.isArray(card.emojis) ? card.emojis : [];
    const nextTags = currentTags.includes(emoji) ? currentTags : [...currentTags, emoji].slice(0, 10);
    await updateActiveCard({ emoji: card.emoji || emoji, emojis: nextTags }, 'Emoji actualizado');
  }

  async function removeEmojiTag(emoji) {
    const card = store.getState().cardDetail?.card;
    if (!card) return;
    const nextTags = (card.emojis || []).filter((e) => e !== emoji);
    const nextPrimary = card.emoji === emoji ? (nextTags[0] || '') : card.emoji;
    await updateActiveCard({ emoji: nextPrimary, emojis: nextTags });
  }

  // --- Links ---

  async function addLink({ title, url }) {
    const cardId = store.getState().cardDetail?.card?.id;
    if (!cardId) return;
    try {
      await boardService.addLink(cardId, { title, url });
      toastManager.success('Enlace agregado');
      await Promise.all([refreshActiveCard(cardId), loadBoard(store.getState().activeBoardId)]);
    } catch (err) {
      handleError(err);
    }
  }

  async function deleteLink(linkId) {
    const cardId = store.getState().cardDetail?.card?.id;
    if (!cardId) return;
    try {
      await boardService.deleteLink(cardId, linkId);
      toastManager.success('Enlace eliminado');
      await Promise.all([refreshActiveCard(cardId), loadBoard(store.getState().activeBoardId)]);
    } catch (err) {
      handleError(err);
    }
  }

  // --- Images ---

  async function uploadImage(file) {
    const cardId = store.getState().cardDetail?.card?.id;
    if (!cardId) return;
    const check = validateImageFile(file);
    if (!check.ok) {
      toastManager.error(check.message);
      return;
    }
    store.setState({ uploadingImage: true });
    try {
      const fd = new FormData();
      fd.append('file', file);
      await boardService.uploadAttachment(cardId, fd);
      toastManager.success('Imagen subida');
      await Promise.all([refreshActiveCard(cardId), loadBoard(store.getState().activeBoardId)]);
    } catch (err) {
      handleError(err);
    } finally {
      store.setState({ uploadingImage: false });
    }
  }

  async function deleteAttachment(att) {
    const cardId = store.getState().cardDetail?.card?.id;
    if (!cardId) return;
    const ok = await dialogManager.confirm({
      title: 'Eliminar imagen',
      message: `¿Eliminar la imagen "${att.filename}" de esta tarjeta?`,
      confirmLabel: 'Eliminar',
      cancelLabel: 'Cancelar',
      danger: true,
    });
    if (!ok) return;
    try {
      await boardService.deleteAttachment(cardId, att.id);
      if (store.getState().lightboxAttachment?.id === att.id) {
        store.setState({ lightboxAttachment: null });
      }
      toastManager.success('Imagen eliminada');
      await Promise.all([refreshActiveCard(cardId), loadBoard(store.getState().activeBoardId)]);
    } catch (err) {
      handleError(err);
    }
  }

  // --- Task Trees ---

  async function createTask(parentId, title) {
    const cardId = store.getState().cardDetail?.card?.id;
    if (!cardId) return;
    try {
      await boardService.createTask(cardId, { parent_id: parentId, title });
      store.setState({ addingSubtaskParentId: null });
      await Promise.all([refreshActiveCard(cardId), loadBoard(store.getState().activeBoardId)]);
    } catch (err) {
      handleError(err);
    }
  }

  async function toggleTask(taskId, completed, hasChildren) {
    const cardId = store.getState().cardDetail?.card?.id;
    if (!cardId) return;
    try {
      await boardService.updateTask(cardId, taskId, { completed, cascade_children: Boolean(hasChildren) });
      await Promise.all([refreshActiveCard(cardId), loadBoard(store.getState().activeBoardId)]);
    } catch (err) {
      handleError(err);
    }
  }

  async function deleteTask(taskNode) {
    const cardId = store.getState().cardDetail?.card?.id;
    if (!cardId) return;
    const hasChildren = Array.isArray(taskNode.children) && taskNode.children.length > 0;
    const ok = await dialogManager.confirm({
      title: 'Eliminar tarea',
      message: hasChildren
        ? `¿Eliminar "${taskNode.title}" y todas sus subtareas anidadas?`
        : `¿Eliminar la tarea "${taskNode.title}"?`,
      confirmLabel: 'Eliminar',
      cancelLabel: 'Cancelar',
      danger: true,
    });
    if (!ok) return;
    try {
      await boardService.deleteTask(cardId, taskNode.id);
      await Promise.all([refreshActiveCard(cardId), loadBoard(store.getState().activeBoardId)]);
    } catch (err) {
      handleError(err);
    }
  }

  // --- Relations ---

  async function createRelation({ target_card_id, type }) {
    const cardId = store.getState().cardDetail?.card?.id;
    if (!cardId) return;
    try {
      await boardService.createRelation(cardId, { target_card_id, type });
      toastManager.success('Relación creada');
      await Promise.all([refreshActiveCard(cardId), loadBoard(store.getState().activeBoardId)]);
    } catch (err) {
      handleError(err);
    }
  }

  async function deleteRelation(relationId) {
    const cardId = store.getState().cardDetail?.card?.id;
    if (!cardId) return;
    try {
      await boardService.deleteRelation(cardId, relationId);
      toastManager.success('Relación eliminada');
      await Promise.all([refreshActiveCard(cardId), loadBoard(store.getState().activeBoardId)]);
    } catch (err) {
      handleError(err);
    }
  }

  // --- Filters ---

  async function setFilters(nextFilters) {
    store.setState({ filters: nextFilters });
    await loadBoard(store.getState().activeBoardId, nextFilters);
  }

  async function clearFilters() {
    const empty = createEmptyFilters();
    store.setState({ filters: empty });
    await loadBoard(store.getState().activeBoardId, empty);
  }

  return {
    bootstrap,
    login,
    register,
    logout,
    extendSession,
    expireSession,
    keepalive,
    loadBoard,
    submitFormModal,
    deleteActiveBoard,
    createColumn,
    moveColumn,
    deleteColumn,
    createCard,
    openCard,
    closeCard,
    updateActiveCard,
    moveCard,
    deleteCard,
    pickEmoji,
    removeEmojiTag,
    addLink,
    deleteLink,
    uploadImage,
    deleteAttachment,
    createTask,
    toggleTask,
    deleteTask,
    createRelation,
    deleteRelation,
    setFilters,
    clearFilters,
  };
}
