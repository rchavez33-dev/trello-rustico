package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"trello-rustico/internal/attachment"
	"trello-rustico/internal/board"
	"trello-rustico/internal/card"
	"trello-rustico/internal/domain"
	"trello-rustico/internal/filter"
	"trello-rustico/internal/relation"
	"trello-rustico/internal/tasktree"
)

// KanbanRegistrar mounts all board, column, card, link, attachment, tasktree, relation, and filter routes.
type KanbanRegistrar struct {
	Boards      *board.Service
	Cards       *card.Service
	Attachments *attachment.Service
	Tasks       *tasktree.Service
	Relations   *relation.Service
}

// RegisterRoutes mounts all Kanban REST API endpoints onto s.
func (k *KanbanRegistrar) RegisterRoutes(s *Server) {
	// Boards
	s.HandleProtected("GET /api/boards", k.handleListBoards(s))
	s.HandleProtected("POST /api/boards", k.handleCreateBoard(s))
	s.HandleProtected("GET /api/boards/{boardID}", k.handleGetBoard(s))
	s.HandleProtected("PATCH /api/boards/{boardID}", k.handleUpdateBoard(s))
	s.HandleProtected("DELETE /api/boards/{boardID}", k.handleDeleteBoard(s))

	// Columns
	s.HandleProtected("POST /api/boards/{boardID}/columns", k.handleCreateColumn(s))
	s.HandleProtected("PATCH /api/columns/{columnID}", k.handleUpdateColumn(s))
	s.HandleProtected("POST /api/columns/{columnID}/move", k.handleMoveColumn(s))
	s.HandleProtected("DELETE /api/columns/{columnID}", k.handleDeleteColumn(s))

	// Cards & Filter query
	s.HandleProtected("GET /api/boards/{boardID}/cards", k.handleListBoardCards(s))
	s.HandleProtected("POST /api/columns/{columnID}/cards", k.handleCreateCard(s))
	s.HandleProtected("GET /api/cards/{cardID}", k.handleGetCard(s))
	s.HandleProtected("PATCH /api/cards/{cardID}", k.handleUpdateCard(s))
	s.HandleProtected("POST /api/cards/{cardID}/move", k.handleMoveCard(s))
	s.HandleProtected("DELETE /api/cards/{cardID}", k.handleDeleteCard(s))

	// Links
	s.HandleProtected("POST /api/cards/{cardID}/links", k.handleAddLink(s))
	s.HandleProtected("DELETE /api/cards/{cardID}/links/{linkID}", k.handleDeleteLink(s))

	// Attachments
	s.HandleProtected("POST /api/cards/{cardID}/attachments", k.handleUploadAttachment(s))
	s.HandleProtected("GET /api/attachments/{attachmentID}", k.handleGetAttachment(s))
	s.HandleProtected("DELETE /api/cards/{cardID}/attachments/{attachmentID}", k.handleDeleteAttachment(s))

	// Task Trees
	s.HandleProtected("GET /api/cards/{cardID}/tasks", k.handleListTasks(s))
	s.HandleProtected("POST /api/cards/{cardID}/tasks", k.handleCreateTask(s))
	s.HandleProtected("PATCH /api/cards/{cardID}/tasks/{taskID}", k.handleUpdateTask(s))
	s.HandleProtected("POST /api/cards/{cardID}/tasks/{taskID}/move", k.handleMoveTask(s))
	s.HandleProtected("DELETE /api/cards/{cardID}/tasks/{taskID}", k.handleDeleteTask(s))

	// Relations
	s.HandleProtected("GET /api/cards/{cardID}/relations", k.handleListRelations(s))
	s.HandleProtected("POST /api/cards/{cardID}/relations", k.handleCreateRelation(s))
	s.HandleProtected("DELETE /api/cards/{cardID}/relations/{relationID}", k.handleDeleteRelation(s))
}

func currentUserID(r *http.Request) (string, error) {
	ac, ok := AuthFromContext(r.Context())
	if !ok || ac.User.ID == "" {
		return "", domain.ErrUnauthorized("")
	}
	return ac.User.ID, nil
}

// --- Boards ---

func (k *KanbanRegistrar) handleListBoards(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		boards, err := k.Boards.ListBoards(uid)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"boards": boards})
	}
}

func (k *KanbanRegistrar) handleCreateBoard(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			Title          string `json:"title"`
			Description    string `json:"description"`
			DefaultColumns *bool  `json:"default_columns"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		b, cols, err := k.Boards.CreateBoard(uid, req.Title, req.Description, req.DefaultColumns)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusCreated, map[string]any{
			"board":   b,
			"columns": cols,
		})
	}
}

func (k *KanbanRegistrar) handleGetBoard(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		criteria, err := filter.Parse(r.URL.Query())
		if err != nil {
			WriteError(w, r, err)
			return
		}
		snap, err := k.Boards.GetBoard(uid, r.PathValue("boardID"))
		if err != nil {
			WriteError(w, r, err)
			return
		}
		total := len(snap.Cards)
		filteredCards := filter.Apply(snap.Cards, snap.Relations, criteria)
		WriteJSON(w, http.StatusOK, map[string]any{
			"board":          snap.Board,
			"columns":        snap.Columns,
			"cards":          filteredCards,
			"relations":      snap.Relations,
			"total_cards":    total,
			"filtered_cards": len(filteredCards),
		})
	}
}

func (k *KanbanRegistrar) handleUpdateBoard(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			Title       *string `json:"title"`
			Description *string `json:"description"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		b, err := k.Boards.UpdateBoard(uid, r.PathValue("boardID"), req.Title, req.Description)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"board": b})
	}
}

func (k *KanbanRegistrar) handleDeleteBoard(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if err := k.Boards.DeleteBoard(uid, r.PathValue("boardID")); err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"deleted": true})
	}
}

// --- Columns ---

func (k *KanbanRegistrar) handleCreateColumn(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			Title    string `json:"title"`
			Position *int   `json:"position"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		col, err := k.Boards.CreateColumn(uid, r.PathValue("boardID"), req.Title, req.Position)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusCreated, map[string]any{"column": col})
	}
}

func (k *KanbanRegistrar) handleUpdateColumn(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			Title *string `json:"title"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		col, err := k.Boards.UpdateColumn(uid, r.PathValue("columnID"), req.Title)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"column": col})
	}
}

func (k *KanbanRegistrar) handleMoveColumn(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			Position int `json:"position"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		col, cols, err := k.Boards.MoveColumn(uid, r.PathValue("columnID"), req.Position)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{
			"column":  col,
			"columns": cols,
		})
	}
}

func (k *KanbanRegistrar) handleDeleteColumn(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if err := k.Boards.DeleteColumn(uid, r.PathValue("columnID")); err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"deleted": true})
	}
}

// --- Cards & Filters ---

func (k *KanbanRegistrar) handleListBoardCards(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		criteria, err := filter.Parse(r.URL.Query())
		if err != nil {
			WriteError(w, r, err)
			return
		}
		snap, err := k.Boards.GetBoard(uid, r.PathValue("boardID"))
		if err != nil {
			WriteError(w, r, err)
			return
		}
		filteredCards := filter.Apply(snap.Cards, snap.Relations, criteria)
		WriteJSON(w, http.StatusOK, map[string]any{
			"cards":    filteredCards,
			"total":    len(snap.Cards),
			"filtered": len(filteredCards),
		})
	}
}

func (k *KanbanRegistrar) handleCreateCard(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			Title       string           `json:"title"`
			Description string           `json:"description"`
			Color       string           `json:"color"`
			Emoji       string           `json:"emoji"`
			Emojis      []string         `json:"emojis"`
			Links       []card.LinkInput `json:"links"`
			Position    *int             `json:"position"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		c, err := k.Cards.CreateCard(uid, r.PathValue("columnID"), card.CreateInput{
			Title:       req.Title,
			Description: req.Description,
			Color:       req.Color,
			Emoji:       req.Emoji,
			Emojis:      req.Emojis,
			Links:       req.Links,
			Position:    req.Position,
		})
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusCreated, map[string]any{"card": c})
	}
}

func (k *KanbanRegistrar) handleGetCard(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		detail, err := k.Cards.GetCard(uid, r.PathValue("cardID"))
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, detail)
	}
}

func (k *KanbanRegistrar) handleUpdateCard(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			Title             *string   `json:"title"`
			Description       *string   `json:"description"`
			Color             *string   `json:"color"`
			Emoji             *string   `json:"emoji"`
			Emojis            *[]string `json:"emojis"`
			CoverAttachmentID *string   `json:"cover_attachment_id"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		c, err := k.Cards.UpdateCard(uid, r.PathValue("cardID"), card.UpdateInput{
			Title:             req.Title,
			Description:       req.Description,
			Color:             req.Color,
			Emoji:             req.Emoji,
			Emojis:            req.Emojis,
			CoverAttachmentID: req.CoverAttachmentID,
		})
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"card": c})
	}
}

func (k *KanbanRegistrar) handleMoveCard(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			TargetColumnID string `json:"target_column_id"`
			Position       int    `json:"position"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		c, err := k.Cards.MoveCard(uid, r.PathValue("cardID"), req.TargetColumnID, req.Position)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"card": c})
	}
}

func (k *KanbanRegistrar) handleDeleteCard(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if err := k.Cards.DeleteCard(uid, r.PathValue("cardID")); err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"deleted": true})
	}
}

// --- Links ---

func (k *KanbanRegistrar) handleAddLink(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			Title string `json:"title"`
			URL   string `json:"url"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		lnk, c, err := k.Cards.AddLink(uid, r.PathValue("cardID"), req.Title, req.URL)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusCreated, map[string]any{
			"link": lnk,
			"card": c,
		})
	}
}

func (k *KanbanRegistrar) handleDeleteLink(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		c, err := k.Cards.DeleteLink(uid, r.PathValue("cardID"), r.PathValue("linkID"))
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{
			"deleted": true,
			"card":    c,
		})
	}
}

// --- Attachments ---

func (k *KanbanRegistrar) handleUploadAttachment(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		maxUpload := s.MaxUploadBytes()
		// Allow 64 KiB multipart envelope overhead; exact file size is also checked in attachment.Service.
		r.Body = http.MaxBytesReader(w, r.Body, maxUpload+64*1024)
		if err := r.ParseMultipartForm(maxUpload); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				WriteError(w, r, domain.ErrPayloadTooLarge("La imagen excede el tamaño máximo permitido"))
				return
			}
			WriteError(w, r, domain.ErrBadRequest("Solicitud multipart inválida", map[string]string{"file": "invalid_multipart"}))
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()

		file, header, err := r.FormFile("file")
		if err != nil {
			WriteError(w, r, domain.ErrValidation("Debes adjuntar un archivo en el campo 'file'", map[string]string{"file": "required"}))
			return
		}
		defer file.Close()

		data, err := io.ReadAll(io.LimitReader(file, maxUpload+1))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				WriteError(w, r, domain.ErrPayloadTooLarge("La imagen excede el tamaño máximo permitido"))
				return
			}
			WriteError(w, r, domain.ErrInternal(err))
			return
		}
		if int64(len(data)) > maxUpload {
			WriteError(w, r, domain.ErrPayloadTooLarge("La imagen excede el tamaño máximo permitido"))
			return
		}

		att, c, err := k.Attachments.Upload(uid, r.PathValue("cardID"), header.Filename, data)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusCreated, map[string]any{
			"attachment": att,
			"card":       c,
		})
	}
}

func (k *KanbanRegistrar) handleGetAttachment(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		att, data, err := k.Attachments.GetFile(uid, r.PathValue("attachmentID"))
		if err != nil {
			WriteError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", att.MimeType)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}
}

func (k *KanbanRegistrar) handleDeleteAttachment(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		c, err := k.Attachments.Delete(uid, r.PathValue("cardID"), r.PathValue("attachmentID"))
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{
			"deleted": true,
			"card":    c,
		})
	}
}

// --- Task Trees ---

func (k *KanbanRegistrar) handleListTasks(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		tasks, summary, err := k.Tasks.List(uid, r.PathValue("cardID"))
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{
			"tasks":        tasks,
			"task_summary": summary,
		})
	}
}

func (k *KanbanRegistrar) handleCreateTask(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			ParentID *string `json:"parent_id"`
			Title    string  `json:"title"`
			Position *int    `json:"position"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		task, tasks, summary, err := k.Tasks.Create(uid, r.PathValue("cardID"), req.ParentID, req.Title, req.Position)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusCreated, map[string]any{
			"task":         task,
			"tasks":        tasks,
			"task_summary": summary,
		})
	}
}

func (k *KanbanRegistrar) handleUpdateTask(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			Title           *string `json:"title"`
			Completed       *bool   `json:"completed"`
			CascadeChildren bool    `json:"cascade_children"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		task, tasks, summary, err := k.Tasks.Update(uid, r.PathValue("cardID"), r.PathValue("taskID"), req.Title, req.Completed, req.CascadeChildren)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{
			"task":         task,
			"tasks":        tasks,
			"task_summary": summary,
		})
	}
}

func (k *KanbanRegistrar) handleMoveTask(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			NewParentID *string `json:"new_parent_id"`
			Position    int     `json:"position"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		task, tasks, summary, err := k.Tasks.Move(uid, r.PathValue("cardID"), r.PathValue("taskID"), req.NewParentID, req.Position)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{
			"task":         task,
			"tasks":        tasks,
			"task_summary": summary,
		})
	}
}

func (k *KanbanRegistrar) handleDeleteTask(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		deletedIDs, tasks, summary, err := k.Tasks.Delete(uid, r.PathValue("cardID"), r.PathValue("taskID"))
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{
			"deleted_ids":  deletedIDs,
			"tasks":        tasks,
			"task_summary": summary,
		})
	}
}

// --- Relations ---

func (k *KanbanRegistrar) handleListRelations(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		rels, err := k.Relations.List(uid, r.PathValue("cardID"))
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"relations": rels})
	}
}

func (k *KanbanRegistrar) handleCreateRelation(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		var req struct {
			TargetCardID string `json:"target_card_id"`
			Type         string `json:"type"`
		}
		if err := DecodeJSON(w, r, s.MaxJSONBytes(), &req); err != nil {
			WriteError(w, r, err)
			return
		}
		rel, err := k.Relations.Create(uid, r.PathValue("cardID"), req.TargetCardID, req.Type)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusCreated, map[string]any{"relation": rel})
	}
}

func (k *KanbanRegistrar) handleDeleteRelation(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := currentUserID(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if err := k.Relations.Delete(uid, r.PathValue("cardID"), r.PathValue("relationID")); err != nil {
			WriteError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"deleted": true})
	}
}
