package relation_test

import (
	"testing"

	"trello-rustico/internal/board"
	"trello-rustico/internal/card"
	"trello-rustico/internal/domain"
	"trello-rustico/internal/relation"
	"trello-rustico/internal/store"
)

func TestRelationsProjectionDuplicateAndCycle(t *testing.T) {
	dir := t.TempDir()
	js, err := store.NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	t.Cleanup(func() { _ = js.Close() })

	bSvc := board.NewService(js, nil, nil)
	cSvc := card.NewService(js, nil, nil)
	rSvc := relation.NewService(js, nil)

	userID := "usr_r"
	_, cols, _ := bSvc.CreateBoard(userID, "Board", "", nil)
	cA, _ := cSvc.CreateCard(userID, cols[0].ID, card.CreateInput{Title: "A"})
	cB, _ := cSvc.CreateCard(userID, cols[0].ID, card.CreateInput{Title: "B"})
	cC, _ := cSvc.CreateCard(userID, cols[0].ID, card.CreateInput{Title: "C"})

	// Self-link rejected (422)
	if _, err := rSvc.Create(userID, cA.ID, cA.ID, "blocks"); err == nil {
		t.Fatalf("expected self-link rejection")
	}

	// A blocks B, B blocks C
	relAB, err := rSvc.Create(userID, cA.ID, cB.ID, "blocks")
	if err != nil {
		t.Fatalf("Create A->B: %v", err)
	}
	if _, err := rSvc.Create(userID, cB.ID, cC.ID, "blocks"); err != nil {
		t.Fatalf("Create B->C: %v", err)
	}

	// Duplicate A->B rejected (409)
	if _, err := rSvc.Create(userID, cA.ID, cB.ID, "blocks"); err == nil {
		t.Fatalf("expected duplicate rejection")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Status != 409 {
		t.Fatalf("expected 409, got %v", err)
	}

	// Cycle C blocks A rejected (422 RELATION_CYCLE)
	if _, err := rSvc.Create(userID, cC.ID, cA.ID, "blocks"); err == nil {
		t.Fatalf("expected cycle rejection")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.CodeRelationCycle {
		t.Fatalf("expected RELATION_CYCLE, got %v", err)
	}

	// Bidirectional projection on B: incoming blocked_by A + outgoing blocks C
	relsB, err := rSvc.List(userID, cB.ID)
	if err != nil || len(relsB) != 2 {
		t.Fatalf("expected 2 projected relations for B, got err=%v len=%d", err, len(relsB))
	}
	foundIncoming := false
	for _, pr := range relsB {
		if pr.Direction == "incoming" && pr.DisplayType == "blocked_by" && pr.RelatedCard.ID == cA.ID {
			foundIncoming = true
		}
	}
	if !foundIncoming {
		t.Fatalf("expected incoming blocked_by A in %+v", relsB)
	}

	// Delete relation
	if err := rSvc.Delete(userID, cA.ID, relAB.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
}
