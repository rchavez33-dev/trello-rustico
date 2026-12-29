package card_test

import (
	"testing"
	"time"

	"trello-rustico/internal/board"
	"trello-rustico/internal/card"
	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

func setupCardTest(t *testing.T) (*board.Service, *card.Service, *store.JSONStore, string, []domain.Column) {
	t.Helper()
	dir := t.TempDir()
	js, err := store.NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	t.Cleanup(func() { _ = js.Close() })

	fs, err := store.NewFileStore(dir + "/uploads")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	t.Cleanup(func() { _ = fs.Close() })

	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		now = now.Add(time.Second)
		return now
	}
	bSvc := board.NewService(js, fs, clock)
	cSvc := card.NewService(js, fs, clock)

	userID := "usr_1"
	_, cols, err := bSvc.CreateBoard(userID, "Kanban", "", nil)
	if err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}
	return bSvc, cSvc, js, userID, cols
}

func TestCardCRUDMoveAndLinks(t *testing.T) {
	_, cSvc, _, userID, cols := setupCardTest(t)

	c1, err := cSvc.CreateCard(userID, cols[0].ID, card.CreateInput{
		Title:       "Diseñar API",
		Description: "**Markdown** inicial",
		Color:       "navy",
		Emoji:       "🚀",
		Emojis:      []string{"🚀", "📌"},
	})
	if err != nil {
		t.Fatalf("CreateCard c1: %v", err)
	}
	c2, err := cSvc.CreateCard(userID, cols[0].ID, card.CreateInput{
		Title: "Escribir tests",
		Color: "steel",
	})
	if err != nil {
		t.Fatalf("CreateCard c2: %v", err)
	}
	if c1.Position != 0 || c2.Position != 1 {
		t.Fatalf("unexpected initial positions: %d, %d", c1.Position, c2.Position)
	}

	// Move c2 to column 1 position 0
	moved, err := cSvc.MoveCard(userID, c2.ID, cols[1].ID, 0)
	if err != nil {
		t.Fatalf("MoveCard: %v", err)
	}
	if moved.ColumnID != cols[1].ID || moved.Position != 0 {
		t.Fatalf("unexpected moved card state: col=%s pos=%d", moved.ColumnID, moved.Position)
	}

	// Add valid link
	lnk, updatedCard, err := cSvc.AddLink(userID, c1.ID, "Go Docs", "https://go.dev/doc/")
	if err != nil {
		t.Fatalf("AddLink: %v", err)
	}
	if len(updatedCard.Links) != 1 || updatedCard.Links[0].ID != lnk.ID {
		t.Fatalf("expected 1 link on card")
	}

	// Reject javascript: link with 422 INVALID_URL
	if _, _, err := cSvc.AddLink(userID, c1.ID, "XSS", "javascript:alert(1)"); err == nil {
		t.Fatalf("expected javascript: URL to be rejected")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.CodeInvalidURL {
		t.Fatalf("expected INVALID_URL, got %v", err)
	}

	// Delete link
	afterDel, err := cSvc.DeleteLink(userID, c1.ID, lnk.ID)
	if err != nil {
		t.Fatalf("DeleteLink: %v", err)
	}
	if len(afterDel.Links) != 0 {
		t.Fatalf("expected 0 links after delete")
	}

	// Cross-user isolation
	if _, err := cSvc.GetCard("usr_other", c1.ID); err == nil {
		t.Fatalf("expected 404 for cross-user GetCard")
	}
}

func TestDeleteCardPrunesRelations(t *testing.T) {
	_, cSvc, js, userID, cols := setupCardTest(t)

	c1, err := cSvc.CreateCard(userID, cols[0].ID, card.CreateInput{Title: "A"})
	if err != nil {
		t.Fatalf("CreateCard A: %v", err)
	}
	c2, err := cSvc.CreateCard(userID, cols[0].ID, card.CreateInput{Title: "B"})
	if err != nil {
		t.Fatalf("CreateCard B: %v", err)
	}

	_ = js.Update(func(st *store.State) error {
		st.Relations["rel_ab"] = &domain.CardRelation{
			ID:           "rel_ab",
			BoardID:      c1.BoardID,
			SourceCardID: c1.ID,
			TargetCardID: c2.ID,
			Type:         domain.RelationBlocks,
		}
		return nil
	})

	if err := cSvc.DeleteCard(userID, c1.ID); err != nil {
		t.Fatalf("DeleteCard: %v", err)
	}

	detail, err := cSvc.GetCard(userID, c2.ID)
	if err != nil {
		t.Fatalf("GetCard c2: %v", err)
	}
	if len(detail.Relations) != 0 || detail.Card.Position != 0 {
		t.Fatalf("expected 0 relations and position 0 on remaining card, got rels=%d pos=%d", len(detail.Relations), detail.Card.Position)
	}
}
