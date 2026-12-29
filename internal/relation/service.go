package relation

import (
	"sort"
	"time"

	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

// Service manages typed card relations with cycle/duplicate/ownership checks and bidirectional projection.
type Service struct {
	store store.Store
	clock func() time.Time
}

// NewService creates a relation Service.
func NewService(st store.Store, clock func() time.Time) *Service {
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	return &Service{store: st, clock: clock}
}

// List returns all outgoing and incoming relations projected from cardID's perspective.
func (s *Service) List(userID, cardID string) ([]domain.ProjectedRelation, error) {
	var out []domain.ProjectedRelation
	err := s.store.Read(func(st *store.State) error {
		if _, _, err := ownedCard(st, userID, cardID); err != nil {
			return err
		}
		out = ProjectForCard(st, cardID)
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return nil, err
		}
		return nil, domain.ErrInternal(err)
	}
	return out, nil
}

// Create validates and creates a typed relation between two cards owned by userID in the same board.
func (s *Service) Create(userID, sourceCardID, targetCardID, rawType string) (domain.CardRelation, error) {
	relType, err := domain.ValidateRelationType(rawType)
	if err != nil {
		return domain.CardRelation{}, err
	}
	if targetCardID == "" {
		return domain.CardRelation{}, domain.ErrValidation("La tarjeta destino es obligatoria", map[string]string{"target_card_id": "required"})
	}
	if sourceCardID == targetCardID {
		return domain.CardRelation{}, domain.ErrValidation("Una tarjeta no puede relacionarse consigo misma", map[string]string{"target_card_id": "self_relation"})
	}

	var created domain.CardRelation
	err = s.store.Update(func(st *store.State) error {
		src, srcBoard, err := ownedCard(st, userID, sourceCardID)
		if err != nil {
			return err
		}
		dst, _, err := ownedCard(st, userID, targetCardID)
		if err != nil {
			return err
		}
		if src.BoardID != dst.BoardID {
			return domain.ErrValidation("Las tarjetas relacionadas deben pertenecer al mismo tablero", map[string]string{"target_card_id": "different_board"})
		}

		// Duplicate check
		for _, rel := range st.Relations {
			if rel == nil || rel.Type != relType {
				continue
			}
			if rel.SourceCardID == sourceCardID && rel.TargetCardID == targetCardID {
				return domain.ErrDuplicateRelation()
			}
			if relType == domain.RelationRelatesTo && rel.SourceCardID == targetCardID && rel.TargetCardID == sourceCardID {
				return domain.ErrDuplicateRelation()
			}
		}

		// Directed cycle check via DFS for blocks / depends_on / parent_of
		if relType.IsDirectedCycleChecked() && createsCycle(st, src.BoardID, relType, sourceCardID, targetCardID) {
			return domain.ErrRelationCycle("La relación crearía un ciclo dirigido no permitido")
		}

		now := s.clock().UTC()
		rel := &domain.CardRelation{
			ID:           domain.NewRelationID(),
			BoardID:      src.BoardID,
			SourceCardID: sourceCardID,
			TargetCardID: targetCardID,
			Type:         relType,
			CreatedAt:    now,
		}
		st.Relations[rel.ID] = rel
		srcBoard.UpdatedAt = now
		created = *rel
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.CardRelation{}, err
		}
		return domain.CardRelation{}, domain.ErrInternal(err)
	}
	return created, nil
}

// Delete removes a relation attached to an owned card.
func (s *Service) Delete(userID, cardID, relationID string) error {
	err := s.store.Update(func(st *store.State) error {
		_, b, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}
		rel, ok := st.Relations[relationID]
		if !ok || rel == nil || (rel.SourceCardID != cardID && rel.TargetCardID != cardID) {
			return domain.ErrNotFound("Relación no encontrada")
		}
		delete(st.Relations, relationID)
		b.UpdatedAt = s.clock().UTC()
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return err
		}
		return domain.ErrInternal(err)
	}
	return nil
}

// ProjectForCard projects all outgoing and incoming relations for cardID.
func ProjectForCard(st *store.State, cardID string) []domain.ProjectedRelation {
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

func createsCycle(st *store.State, boardID string, relType domain.RelationType, sourceID, targetID string) bool {
	adj := make(map[string][]string)
	for _, rel := range st.Relations {
		if rel != nil && rel.BoardID == boardID && rel.Type == relType {
			adj[rel.SourceCardID] = append(adj[rel.SourceCardID], rel.TargetCardID)
		}
	}
	visited := make(map[string]bool)
	stack := []string{targetID}
	for len(stack) > 0 {
		curr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if curr == sourceID {
			return true
		}
		if visited[curr] {
			continue
		}
		visited[curr] = true
		stack = append(stack, adj[curr]...)
	}
	return false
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
