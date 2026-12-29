package board

import (
	"slices"
	"sort"
	"time"

	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

// DefaultColumnTitles are created when a new board requests default columns.
var DefaultColumnTitles = []string{"Por hacer", "En progreso", "Hecho"}

// Snapshot holds a board with its ordered columns, cards, and relations.
type Snapshot struct {
	Board     domain.Board          `json:"board"`
	Columns   []domain.Column       `json:"columns"`
	Cards     []domain.Card         `json:"cards"`
	Relations []domain.CardRelation `json:"relations"`
}

// Service manages user-owned Kanban boards and columns.
type Service struct {
	store store.Store
	files store.FileStore
	clock func() time.Time
}

// NewService creates a board Service.
func NewService(st store.Store, files store.FileStore, clock func() time.Time) *Service {
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		store: st,
		files: files,
		clock: clock,
	}
}

// ListBoards returns all boards owned by userID ordered deterministically.
func (s *Service) ListBoards(userID string) ([]domain.Board, error) {
	var out []domain.Board
	err := s.store.Read(func(st *store.State) error {
		out = make([]domain.Board, 0)
		for _, b := range st.Boards {
			if b != nil && b.UserID == userID {
				out = append(out, *b)
			}
		}
		sort.Slice(out, func(i, j int) bool {
			if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
				return out[i].CreatedAt.Before(out[j].CreatedAt)
			}
			return out[i].ID < out[j].ID
		})
		return nil
	})
	if err != nil {
		return nil, domain.ErrInternal(err)
	}
	return out, nil
}

// CreateBoard creates a new board owned by userID and optionally seeds default columns.
func (s *Service) CreateBoard(userID, rawTitle, rawDesc string, defaultColumns *bool) (domain.Board, []domain.Column, error) {
	title, err := domain.ValidateTitle(rawTitle, "title")
	if err != nil {
		return domain.Board{}, nil, err
	}
	desc, err := domain.ValidateDescription(rawDesc)
	if err != nil {
		return domain.Board{}, nil, err
	}

	seedCols := true
	if defaultColumns != nil {
		seedCols = *defaultColumns
	}

	var createdBoard domain.Board
	createdCols := make([]domain.Column, 0)

	err = s.store.Update(func(st *store.State) error {
		now := s.clock().UTC()
		b := &domain.Board{
			ID:          domain.NewBoardID(),
			UserID:      userID,
			Title:       title,
			Description: desc,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		st.Boards[b.ID] = b
		createdBoard = *b

		if seedCols {
			for i, colTitle := range DefaultColumnTitles {
				col := &domain.Column{
					ID:        domain.NewColumnID(),
					BoardID:   b.ID,
					Title:     colTitle,
					Position:  i,
					CreatedAt: now,
					UpdatedAt: now,
				}
				st.Columns[col.ID] = col
				createdCols = append(createdCols, *col)
			}
		}
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Board{}, nil, err
		}
		return domain.Board{}, nil, domain.ErrInternal(err)
	}
	return createdBoard, createdCols, nil
}

// GetBoard returns a complete snapshot of an owned board.
func (s *Service) GetBoard(userID, boardID string) (Snapshot, error) {
	var snap Snapshot
	err := s.store.Read(func(st *store.State) error {
		b, ok := st.Boards[boardID]
		if !ok || b == nil || b.UserID != userID {
			return domain.ErrNotFound("Tablero no encontrado")
		}

		cols := make([]domain.Column, 0)
		for _, c := range st.Columns {
			if c != nil && c.BoardID == boardID {
				cols = append(cols, *c)
			}
		}
		sortColumns(cols)

		relCounts := make(map[string]int)
		rels := make([]domain.CardRelation, 0)
		for _, rel := range st.Relations {
			if rel != nil && rel.BoardID == boardID {
				rels = append(rels, *rel)
				relCounts[rel.SourceCardID]++
				relCounts[rel.TargetCardID]++
			}
		}
		sort.Slice(rels, func(i, j int) bool {
			if !rels[i].CreatedAt.Equal(rels[j].CreatedAt) {
				return rels[i].CreatedAt.Before(rels[j].CreatedAt)
			}
			return rels[i].ID < rels[j].ID
		})

		cards := make([]domain.Card, 0)
		for _, card := range st.Cards {
			if card != nil && card.BoardID == boardID {
				cp := *card
				hydrateAttachmentURLs(&cp)
				cp.Normalize(relCounts[cp.ID])
				cards = append(cards, cp)
			}
		}
		sort.Slice(cards, func(i, j int) bool {
			if cards[i].ColumnID != cards[j].ColumnID {
				return cards[i].ColumnID < cards[j].ColumnID
			}
			if cards[i].Position != cards[j].Position {
				return cards[i].Position < cards[j].Position
			}
			return cards[i].ID < cards[j].ID
		})

		snap = Snapshot{
			Board:     *b,
			Columns:   cols,
			Cards:     cards,
			Relations: rels,
		}
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return Snapshot{}, err
		}
		return Snapshot{}, domain.ErrInternal(err)
	}
	return snap, nil
}

// UpdateBoard updates title and/or description of an owned board.
func (s *Service) UpdateBoard(userID, boardID string, rawTitle, rawDesc *string) (domain.Board, error) {
	var title string
	if rawTitle != nil {
		var err error
		title, err = domain.ValidateTitle(*rawTitle, "title")
		if err != nil {
			return domain.Board{}, err
		}
	}
	var desc string
	if rawDesc != nil {
		var err error
		desc, err = domain.ValidateDescription(*rawDesc)
		if err != nil {
			return domain.Board{}, err
		}
	}

	var updated domain.Board
	err := s.store.Update(func(st *store.State) error {
		b, ok := st.Boards[boardID]
		if !ok || b == nil || b.UserID != userID {
			return domain.ErrNotFound("Tablero no encontrado")
		}
		if rawTitle != nil {
			b.Title = title
		}
		if rawDesc != nil {
			b.Description = desc
		}
		b.UpdatedAt = s.clock().UTC()
		updated = *b
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Board{}, err
		}
		return domain.Board{}, domain.ErrInternal(err)
	}
	return updated, nil
}

// DeleteBoard atomically deletes an owned board and cascades all columns, cards, attachments, and relations.
func (s *Service) DeleteBoard(userID, boardID string) error {
	var filesToDelete []string
	err := s.store.Update(func(st *store.State) error {
		b, ok := st.Boards[boardID]
		if !ok || b == nil || b.UserID != userID {
			return domain.ErrNotFound("Tablero no encontrado")
		}
		delete(st.Boards, boardID)

		for colID, col := range st.Columns {
			if col != nil && col.BoardID == boardID {
				delete(st.Columns, colID)
			}
		}

		deletedCards := make(map[string]struct{})
		for cardID, c := range st.Cards {
			if c != nil && c.BoardID == boardID {
				deletedCards[cardID] = struct{}{}
				for _, att := range c.Attachments {
					if att.StorageName != "" {
						filesToDelete = append(filesToDelete, att.StorageName)
					}
				}
				delete(st.Cards, cardID)
			}
		}

		for attID, att := range st.Attachments {
			if att != nil && (att.BoardID == boardID || hasCard(deletedCards, att.CardID)) {
				if att.StorageName != "" {
					filesToDelete = append(filesToDelete, att.StorageName)
				}
				delete(st.Attachments, attID)
			}
		}

		for relID, rel := range st.Relations {
			if rel != nil && (rel.BoardID == boardID || hasCard(deletedCards, rel.SourceCardID) || hasCard(deletedCards, rel.TargetCardID)) {
				delete(st.Relations, relID)
			}
		}
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return err
		}
		return domain.ErrInternal(err)
	}

	s.unlinkFiles(filesToDelete)
	return nil
}

// CreateColumn adds a new column to an owned board and normalizes column positions.
func (s *Service) CreateColumn(userID, boardID, rawTitle string, position *int) (domain.Column, error) {
	title, err := domain.ValidateTitle(rawTitle, "title")
	if err != nil {
		return domain.Column{}, err
	}

	var created domain.Column
	err = s.store.Update(func(st *store.State) error {
		b, ok := st.Boards[boardID]
		if !ok || b == nil || b.UserID != userID {
			return domain.ErrNotFound("Tablero no encontrado")
		}

		cols := boardColumnsPtr(st, boardID)
		pos := len(cols)
		if position != nil {
			pos = clampPosition(*position, len(cols))
		}

		now := s.clock().UTC()
		col := &domain.Column{
			ID:        domain.NewColumnID(),
			BoardID:   boardID,
			Title:     title,
			Position:  pos,
			CreatedAt: now,
			UpdatedAt: now,
		}
		cols = slices.Insert(cols, pos, col)
		for i, c := range cols {
			c.Position = i
		}
		st.Columns[col.ID] = col
		b.UpdatedAt = now
		created = *col
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Column{}, err
		}
		return domain.Column{}, domain.ErrInternal(err)
	}
	return created, nil
}

// UpdateColumn updates an owned column's title.
func (s *Service) UpdateColumn(userID, columnID string, rawTitle *string) (domain.Column, error) {
	var title string
	if rawTitle != nil {
		var err error
		title, err = domain.ValidateTitle(*rawTitle, "title")
		if err != nil {
			return domain.Column{}, err
		}
	}

	var updated domain.Column
	err := s.store.Update(func(st *store.State) error {
		col, b, err := ownedColumn(st, userID, columnID)
		if err != nil {
			return err
		}
		now := s.clock().UTC()
		if rawTitle != nil {
			col.Title = title
		}
		col.UpdatedAt = now
		b.UpdatedAt = now
		updated = *col
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Column{}, err
		}
		return domain.Column{}, domain.ErrInternal(err)
	}
	return updated, nil
}

// MoveColumn reorders an owned column to position within its board and normalizes 0..N-1.
func (s *Service) MoveColumn(userID, columnID string, position int) (domain.Column, []domain.Column, error) {
	var moved domain.Column
	var all []domain.Column

	err := s.store.Update(func(st *store.State) error {
		col, b, err := ownedColumn(st, userID, columnID)
		if err != nil {
			return err
		}

		cols := boardColumnsPtr(st, col.BoardID)
		idx := -1
		for i, c := range cols {
			if c.ID == columnID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound("Columna no encontrada")
		}

		cols = slices.Delete(cols, idx, idx+1)
		target := clampPosition(position, len(cols))
		cols = slices.Insert(cols, target, col)

		now := s.clock().UTC()
		all = make([]domain.Column, 0, len(cols))
		for i, c := range cols {
			if c.Position != i || c.ID == columnID {
				c.Position = i
				c.UpdatedAt = now
			}
			all = append(all, *c)
		}
		b.UpdatedAt = now
		moved = *col
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Column{}, nil, err
		}
		return domain.Column{}, nil, domain.ErrInternal(err)
	}
	return moved, all, nil
}

// DeleteColumn atomically deletes an owned column, cascades its cards/attachments/relations,
// and re-normalizes remaining column positions.
func (s *Service) DeleteColumn(userID, columnID string) error {
	var filesToDelete []string
	err := s.store.Update(func(st *store.State) error {
		col, b, err := ownedColumn(st, userID, columnID)
		if err != nil {
			return err
		}
		boardID := col.BoardID
		delete(st.Columns, columnID)

		deletedCards := make(map[string]struct{})
		for cardID, c := range st.Cards {
			if c != nil && c.ColumnID == columnID {
				deletedCards[cardID] = struct{}{}
				for _, att := range c.Attachments {
					if att.StorageName != "" {
						filesToDelete = append(filesToDelete, att.StorageName)
					}
				}
				delete(st.Cards, cardID)
			}
		}

		for attID, att := range st.Attachments {
			if att != nil && hasCard(deletedCards, att.CardID) {
				if att.StorageName != "" {
					filesToDelete = append(filesToDelete, att.StorageName)
				}
				delete(st.Attachments, attID)
			}
		}

		for relID, rel := range st.Relations {
			if rel != nil && (hasCard(deletedCards, rel.SourceCardID) || hasCard(deletedCards, rel.TargetCardID)) {
				delete(st.Relations, relID)
			}
		}

		remaining := boardColumnsPtr(st, boardID)
		now := s.clock().UTC()
		for i, c := range remaining {
			c.Position = i
		}
		b.UpdatedAt = now
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return err
		}
		return domain.ErrInternal(err)
	}

	s.unlinkFiles(filesToDelete)
	return nil
}

func (s *Service) unlinkFiles(names []string) {
	if s.files == nil || len(names) == 0 {
		return
	}
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		_ = s.files.Delete(name)
	}
}

func ownedColumn(st *store.State, userID, columnID string) (*domain.Column, *domain.Board, error) {
	col, ok := st.Columns[columnID]
	if !ok || col == nil {
		return nil, nil, domain.ErrNotFound("Columna no encontrada")
	}
	b, ok := st.Boards[col.BoardID]
	if !ok || b == nil || b.UserID != userID {
		return nil, nil, domain.ErrNotFound("Columna no encontrada")
	}
	return col, b, nil
}

func boardColumnsPtr(st *store.State, boardID string) []*domain.Column {
	cols := make([]*domain.Column, 0)
	for _, c := range st.Columns {
		if c != nil && c.BoardID == boardID {
			cols = append(cols, c)
		}
	}
	sort.Slice(cols, func(i, j int) bool {
		if cols[i].Position != cols[j].Position {
			return cols[i].Position < cols[j].Position
		}
		if !cols[i].CreatedAt.Equal(cols[j].CreatedAt) {
			return cols[i].CreatedAt.Before(cols[j].CreatedAt)
		}
		return cols[i].ID < cols[j].ID
	})
	return cols
}

func sortColumns(cols []domain.Column) {
	sort.Slice(cols, func(i, j int) bool {
		if cols[i].Position != cols[j].Position {
			return cols[i].Position < cols[j].Position
		}
		if !cols[i].CreatedAt.Equal(cols[j].CreatedAt) {
			return cols[i].CreatedAt.Before(cols[j].CreatedAt)
		}
		return cols[i].ID < cols[j].ID
	})
}

func clampPosition(pos, max int) int {
	if pos < 0 {
		return 0
	}
	if pos > max {
		return max
	}
	return pos
}

func hasCard(set map[string]struct{}, id string) bool {
	_, ok := set[id]
	return ok
}

func hydrateAttachmentURLs(c *domain.Card) {
	if c == nil || len(c.Attachments) == 0 {
		return
	}
	for i := range c.Attachments {
		if c.Attachments[i].URL == "" && c.Attachments[i].ID != "" {
			c.Attachments[i].URL = "/api/attachments/" + c.Attachments[i].ID
		}
	}
}
