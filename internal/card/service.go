package card

import (
	"slices"
	"sort"
	"time"

	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

// CreateInput holds parameters for creating a card.
type CreateInput struct {
	Title       string
	Description string
	Color       string
	Emoji       string
	Emojis      []string
	Links       []LinkInput
	Position    *int
}

// LinkInput holds a hyperlink title and URL.
type LinkInput struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// UpdateInput holds optional fields for updating a card.
type UpdateInput struct {
	Title             *string
	Description       *string
	Color             *string
	Emoji             *string
	Emojis            *[]string
	CoverAttachmentID *string
}

// Detail holds the full card payload returned by GET /api/cards/{id}.
type Detail struct {
	Card        domain.Card                `json:"card"`
	Attachments []domain.Attachment        `json:"attachments"`
	Tasks       []*domain.TaskNode         `json:"tasks"`
	TaskSummary domain.TaskSummary         `json:"task_summary"`
	Relations   []domain.ProjectedRelation `json:"relations"`
}

// Service manages cards, cross-column moves, and structured hyperlinks.
type Service struct {
	store store.Store
	files store.FileStore
	clock func() time.Time
}

// NewService creates a card Service.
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

// CreateCard creates a new card inside an owned column.
func (s *Service) CreateCard(userID, columnID string, in CreateInput) (domain.Card, error) {
	title, err := domain.ValidateTitle(in.Title, "title")
	if err != nil {
		return domain.Card{}, err
	}
	desc, err := domain.ValidateDescription(in.Description)
	if err != nil {
		return domain.Card{}, err
	}
	color, err := domain.ValidateCardColor(in.Color)
	if err != nil {
		return domain.Card{}, err
	}
	emoji, err := domain.ValidateEmoji(in.Emoji)
	if err != nil {
		return domain.Card{}, err
	}
	emojis, err := domain.ValidateEmojis(in.Emojis)
	if err != nil {
		return domain.Card{}, err
	}

	now := s.clock().UTC()
	links := make([]domain.CardLink, 0, len(in.Links))
	for _, l := range in.Links {
		lt, err := domain.ValidateTitle(l.Title, "title")
		if err != nil {
			return domain.Card{}, err
		}
		lu, err := domain.ValidateLinkURL(l.URL)
		if err != nil {
			return domain.Card{}, err
		}
		links = append(links, domain.CardLink{
			ID:        domain.NewLinkID(),
			Title:     lt,
			URL:       lu,
			CreatedAt: now,
		})
	}

	var created domain.Card
	err = s.store.Update(func(st *store.State) error {
		col, b, err := ownedColumn(st, userID, columnID)
		if err != nil {
			return err
		}

		cards := columnCardsPtr(st, columnID)
		pos := len(cards)
		if in.Position != nil {
			pos = clampPosition(*in.Position, len(cards))
		}

		c := &domain.Card{
			ID:          domain.NewCardID(),
			BoardID:     col.BoardID,
			ColumnID:    col.ID,
			Title:       title,
			Description: desc,
			Position:    pos,
			Color:       color,
			Emoji:       emoji,
			Emojis:      emojis,
			Links:       links,
			Attachments: []domain.Attachment{},
			Tasks:       []*domain.TaskNode{},
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		cards = slices.Insert(cards, pos, c)
		for i, item := range cards {
			item.Position = i
		}
		st.Cards[c.ID] = c
		b.UpdatedAt = now

		cp := *c
		cp.Normalize(0)
		created = cp
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Card{}, err
		}
		return domain.Card{}, domain.ErrInternal(err)
	}
	return created, nil
}

// GetCard returns full card details including attachments, task tree, summary, and projected relations.
func (s *Service) GetCard(userID, cardID string) (Detail, error) {
	var detail Detail
	err := s.store.Read(func(st *store.State) error {
		c, _, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}

		projected := projectCardRelations(st, cardID)
		cp := *c
		hydrateAttachmentURLs(&cp)
		cp.Normalize(len(projected))

		detail = Detail{
			Card:        cp,
			Attachments: cp.Attachments,
			Tasks:       cp.Tasks,
			TaskSummary: cp.TaskSummary,
			Relations:   projected,
		}
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return Detail{}, err
		}
		return Detail{}, domain.ErrInternal(err)
	}
	return detail, nil
}

// UpdateCard partially updates an owned card's metadata.
func (s *Service) UpdateCard(userID, cardID string, in UpdateInput) (domain.Card, error) {
	var title string
	if in.Title != nil {
		var err error
		title, err = domain.ValidateTitle(*in.Title, "title")
		if err != nil {
			return domain.Card{}, err
		}
	}
	var desc string
	if in.Description != nil {
		var err error
		desc, err = domain.ValidateDescription(*in.Description)
		if err != nil {
			return domain.Card{}, err
		}
	}
	var color domain.CardColor
	if in.Color != nil {
		var err error
		color, err = domain.ValidateCardColor(*in.Color)
		if err != nil {
			return domain.Card{}, err
		}
	}
	var emoji string
	if in.Emoji != nil {
		var err error
		emoji, err = domain.ValidateEmoji(*in.Emoji)
		if err != nil {
			return domain.Card{}, err
		}
	}
	var emojis []string
	if in.Emojis != nil {
		var err error
		emojis, err = domain.ValidateEmojis(*in.Emojis)
		if err != nil {
			return domain.Card{}, err
		}
	}

	var updated domain.Card
	err := s.store.Update(func(st *store.State) error {
		c, b, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}

		if in.CoverAttachmentID != nil {
			coverID := *in.CoverAttachmentID
			if coverID != "" {
				found := false
				for _, att := range c.Attachments {
					if att.ID == coverID {
						found = true
						break
					}
				}
				if !found {
					return domain.ErrValidation("El adjunto de portada no pertenece a esta tarjeta", map[string]string{"cover_attachment_id": "not_found"})
				}
			}
			c.CoverAttachmentID = coverID
		}
		if in.Title != nil {
			c.Title = title
		}
		if in.Description != nil {
			c.Description = desc
		}
		if in.Color != nil {
			c.Color = color
		}
		if in.Emoji != nil {
			c.Emoji = emoji
		}
		if in.Emojis != nil {
			c.Emojis = emojis
		}

		now := s.clock().UTC()
		c.UpdatedAt = now
		b.UpdatedAt = now

		cp := *c
		hydrateAttachmentURLs(&cp)
		cp.Normalize(countCardRelations(st, c.ID))
		updated = cp
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Card{}, err
		}
		return domain.Card{}, domain.ErrInternal(err)
	}
	return updated, nil
}

// MoveCard moves or reorders an owned card within its board and normalizes 0..N-1 positions.
func (s *Service) MoveCard(userID, cardID, targetColumnID string, position int) (domain.Card, error) {
	if targetColumnID == "" {
		return domain.Card{}, domain.ErrValidation("La columna destino es obligatoria", map[string]string{"target_column_id": "required"})
	}

	var moved domain.Card
	err := s.store.Update(func(st *store.State) error {
		c, b, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}
		targetCol, ok := st.Columns[targetColumnID]
		if !ok || targetCol == nil || targetCol.BoardID != c.BoardID {
			return domain.ErrNotFound("Columna destino no encontrada")
		}

		now := s.clock().UTC()
		sourceColID := c.ColumnID

		if sourceColID == targetColumnID {
			cards := columnCardsPtr(st, sourceColID)
			idx := -1
			for i, item := range cards {
				if item.ID == cardID {
					idx = i
					break
				}
			}
			if idx < 0 {
				return domain.ErrNotFound("Tarjeta no encontrada")
			}
			cards = slices.Delete(cards, idx, idx+1)
			pos := clampPosition(position, len(cards))
			cards = slices.Insert(cards, pos, c)
			for i, item := range cards {
				item.Position = i
			}
		} else {
			srcCards := columnCardsPtr(st, sourceColID)
			for i, item := range srcCards {
				if item.ID == cardID {
					srcCards = slices.Delete(srcCards, i, i+1)
					break
				}
			}
			for i, item := range srcCards {
				item.Position = i
			}

			dstCards := columnCardsPtr(st, targetColumnID)
			pos := clampPosition(position, len(dstCards))
			c.ColumnID = targetColumnID
			dstCards = slices.Insert(dstCards, pos, c)
			for i, item := range dstCards {
				item.Position = i
			}
		}

		c.UpdatedAt = now
		b.UpdatedAt = now

		cp := *c
		hydrateAttachmentURLs(&cp)
		cp.Normalize(countCardRelations(st, c.ID))
		moved = cp
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Card{}, err
		}
		return domain.Card{}, domain.ErrInternal(err)
	}
	return moved, nil
}

// DeleteCard atomically deletes an owned card, its attachments, and all relations referencing it.
func (s *Service) DeleteCard(userID, cardID string) error {
	var filesToDelete []string
	err := s.store.Update(func(st *store.State) error {
		c, b, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}
		colID := c.ColumnID

		for _, att := range c.Attachments {
			if att.StorageName != "" {
				filesToDelete = append(filesToDelete, att.StorageName)
			}
		}
		delete(st.Cards, cardID)

		for attID, att := range st.Attachments {
			if att != nil && att.CardID == cardID {
				if att.StorageName != "" {
					filesToDelete = append(filesToDelete, att.StorageName)
				}
				delete(st.Attachments, attID)
			}
		}

		for relID, rel := range st.Relations {
			if rel != nil && (rel.SourceCardID == cardID || rel.TargetCardID == cardID) {
				delete(st.Relations, relID)
			}
		}

		remaining := columnCardsPtr(st, colID)
		for i, item := range remaining {
			item.Position = i
		}
		b.UpdatedAt = s.clock().UTC()
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return err
		}
		return domain.ErrInternal(err)
	}

	if s.files != nil {
		seen := make(map[string]struct{}, len(filesToDelete))
		for _, name := range filesToDelete {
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
	return nil
}

// AddLink validates and appends a structured hyperlink to an owned card.
func (s *Service) AddLink(userID, cardID, rawTitle, rawURL string) (domain.CardLink, domain.Card, error) {
	title, err := domain.ValidateTitle(rawTitle, "title")
	if err != nil {
		return domain.CardLink{}, domain.Card{}, err
	}
	validURL, err := domain.ValidateLinkURL(rawURL)
	if err != nil {
		return domain.CardLink{}, domain.Card{}, err
	}

	var createdLink domain.CardLink
	var updatedCard domain.Card
	err = s.store.Update(func(st *store.State) error {
		c, b, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}
		now := s.clock().UTC()
		lnk := domain.CardLink{
			ID:        domain.NewLinkID(),
			Title:     title,
			URL:       validURL,
			CreatedAt: now,
		}
		c.Links = append(c.Links, lnk)
		c.UpdatedAt = now
		b.UpdatedAt = now

		createdLink = lnk
		cp := *c
		hydrateAttachmentURLs(&cp)
		cp.Normalize(countCardRelations(st, c.ID))
		updatedCard = cp
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.CardLink{}, domain.Card{}, err
		}
		return domain.CardLink{}, domain.Card{}, domain.ErrInternal(err)
	}
	return createdLink, updatedCard, nil
}

// DeleteLink removes a structured hyperlink from an owned card.
func (s *Service) DeleteLink(userID, cardID, linkID string) (domain.Card, error) {
	var updatedCard domain.Card
	err := s.store.Update(func(st *store.State) error {
		c, b, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}
		idx := -1
		for i, l := range c.Links {
			if l.ID == linkID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound("Enlace no encontrado")
		}
		c.Links = slices.Delete(c.Links, idx, idx+1)
		now := s.clock().UTC()
		c.UpdatedAt = now
		b.UpdatedAt = now

		cp := *c
		hydrateAttachmentURLs(&cp)
		cp.Normalize(countCardRelations(st, c.ID))
		updatedCard = cp
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Card{}, err
		}
		return domain.Card{}, domain.ErrInternal(err)
	}
	return updatedCard, nil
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

func ownedCard(st *store.State, userID, cardID string) (*domain.Card, *domain.Board, error) {
	c, ok := st.Cards[cardID]
	if !ok || c == nil {
		return nil, nil, domain.ErrNotFound("Tarjeta no encontrada")
	}
	b, ok := st.Boards[c.BoardID]
	if !ok || b == nil || b.UserID != userID {
		return nil, nil, domain.ErrNotFound("Tarjeta no encontrada")
	}
	return c, b, nil
}

func columnCardsPtr(st *store.State, columnID string) []*domain.Card {
	cards := make([]*domain.Card, 0)
	for _, c := range st.Cards {
		if c != nil && c.ColumnID == columnID {
			cards = append(cards, c)
		}
	}
	sort.Slice(cards, func(i, j int) bool {
		if cards[i].Position != cards[j].Position {
			return cards[i].Position < cards[j].Position
		}
		if !cards[i].CreatedAt.Equal(cards[j].CreatedAt) {
			return cards[i].CreatedAt.Before(cards[j].CreatedAt)
		}
		return cards[i].ID < cards[j].ID
	})
	return cards
}

func countCardRelations(st *store.State, cardID string) int {
	n := 0
	for _, rel := range st.Relations {
		if rel != nil && (rel.SourceCardID == cardID || rel.TargetCardID == cardID) {
			n++
		}
	}
	return n
}

func projectCardRelations(st *store.State, cardID string) []domain.ProjectedRelation {
	out := make([]domain.ProjectedRelation, 0)
	for _, rel := range st.Relations {
		if rel == nil {
			continue
		}
		var dir string
		var otherID string
		if rel.SourceCardID == cardID {
			dir = "outgoing"
			otherID = rel.TargetCardID
		} else if rel.TargetCardID == cardID {
			dir = "incoming"
			otherID = rel.SourceCardID
		} else {
			continue
		}
		other, ok := st.Cards[otherID]
		if !ok || other == nil {
			continue
		}
		out = append(out, domain.ProjectedRelation{
			ID:           rel.ID,
			BoardID:      rel.BoardID,
			SourceCardID: rel.SourceCardID,
			TargetCardID: rel.TargetCardID,
			Type:         rel.Type,
			Direction:    dir,
			DisplayType:  rel.Type.DisplayType(dir),
			RelatedCard: domain.RelatedCardSummary{
				ID:       other.ID,
				BoardID:  other.BoardID,
				ColumnID: other.ColumnID,
				Title:    other.Title,
				Color:    other.Color,
				Emoji:    other.Emoji,
			},
			CreatedAt: rel.CreatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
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
