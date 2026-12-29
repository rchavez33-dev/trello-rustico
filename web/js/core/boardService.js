import { buildFilterQueryString } from './filters.js';

/**
 * DOM-free Kanban REST API service.
 */
export function createBoardService(http) {
  return {
    listBoards: () => http.get('/api/boards'),

    createBoard: ({ title, description = '', default_columns = true }) =>
      http.post('/api/boards', { title, description, default_columns }),

    getBoard: (boardId, filters = null) => {
      const qs = filters ? buildFilterQueryString(filters) : '';
      return http.get(`/api/boards/${encodeURIComponent(boardId)}${qs ? `?${qs}` : ''}`);
    },

    updateBoard: (boardId, patch) =>
      http.patch(`/api/boards/${encodeURIComponent(boardId)}`, patch),

    deleteBoard: (boardId) =>
      http.del(`/api/boards/${encodeURIComponent(boardId)}`),

    createColumn: (boardId, { title, position }) =>
      http.post(`/api/boards/${encodeURIComponent(boardId)}/columns`, { title, position }),

    updateColumn: (columnId, { title }) =>
      http.patch(`/api/columns/${encodeURIComponent(columnId)}`, { title }),

    moveColumn: (columnId, position) =>
      http.post(`/api/columns/${encodeURIComponent(columnId)}/move`, { position }),

    deleteColumn: (columnId) =>
      http.del(`/api/columns/${encodeURIComponent(columnId)}`),

    createCard: (columnId, payload) =>
      http.post(`/api/columns/${encodeURIComponent(columnId)}/cards`, payload),

    getCard: (cardId) =>
      http.get(`/api/cards/${encodeURIComponent(cardId)}`),

    updateCard: (cardId, patch) =>
      http.patch(`/api/cards/${encodeURIComponent(cardId)}`, patch),

    moveCard: (cardId, targetColumnId, position) =>
      http.post(`/api/cards/${encodeURIComponent(cardId)}/move`, {
        target_column_id: targetColumnId,
        position,
      }),

    deleteCard: (cardId) =>
      http.del(`/api/cards/${encodeURIComponent(cardId)}`),

    addLink: (cardId, { title, url }) =>
      http.post(`/api/cards/${encodeURIComponent(cardId)}/links`, { title, url }),

    deleteLink: (cardId, linkId) =>
      http.del(`/api/cards/${encodeURIComponent(cardId)}/links/${encodeURIComponent(linkId)}`),

    uploadAttachment: (cardId, formData) =>
      http.upload(`/api/cards/${encodeURIComponent(cardId)}/attachments`, formData),

    deleteAttachment: (cardId, attachmentId) =>
      http.del(`/api/cards/${encodeURIComponent(cardId)}/attachments/${encodeURIComponent(attachmentId)}`),

    listTasks: (cardId) =>
      http.get(`/api/cards/${encodeURIComponent(cardId)}/tasks`),

    createTask: (cardId, { parent_id = null, title, position }) =>
      http.post(`/api/cards/${encodeURIComponent(cardId)}/tasks`, { parent_id, title, position }),

    updateTask: (cardId, taskId, patch) =>
      http.patch(`/api/cards/${encodeURIComponent(cardId)}/tasks/${encodeURIComponent(taskId)}`, patch),

    moveTask: (cardId, taskId, { new_parent_id = null, position = 0 }) =>
      http.post(`/api/cards/${encodeURIComponent(cardId)}/tasks/${encodeURIComponent(taskId)}/move`, {
        new_parent_id,
        position,
      }),

    deleteTask: (cardId, taskId) =>
      http.del(`/api/cards/${encodeURIComponent(cardId)}/tasks/${encodeURIComponent(taskId)}`),

    listRelations: (cardId) =>
      http.get(`/api/cards/${encodeURIComponent(cardId)}/relations`),

    createRelation: (cardId, { target_card_id, type }) =>
      http.post(`/api/cards/${encodeURIComponent(cardId)}/relations`, { target_card_id, type }),

    deleteRelation: (cardId, relationId) =>
      http.del(`/api/cards/${encodeURIComponent(cardId)}/relations/${encodeURIComponent(relationId)}`),
  };
}
