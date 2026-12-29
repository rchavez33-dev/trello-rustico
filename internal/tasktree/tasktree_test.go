package tasktree_test

import (
	"testing"

	"trello-rustico/internal/board"
	"trello-rustico/internal/card"
	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
	"trello-rustico/internal/tasktree"
)

func TestTaskTreeCRUDDepthAndCycleGuards(t *testing.T) {
	dir := t.TempDir()
	js, err := store.NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	t.Cleanup(func() { _ = js.Close() })

	bSvc := board.NewService(js, nil, nil)
	cSvc := card.NewService(js, nil, nil)
	tSvc := tasktree.NewService(js, nil)

	userID := "usr_t"
	_, cols, _ := bSvc.CreateBoard(userID, "Board", "", nil)
	c, _ := cSvc.CreateCard(userID, cols[0].ID, card.CreateInput{Title: "Card"})

	// Build chain of depth 10 (root = depth 1 ... leaf = depth 10)
	var parentID *string
	var rootID string
	var secondID string
	for depth := 1; depth <= domain.MaxTaskDepth; depth++ {
		node, _, _, err := tSvc.Create(userID, c.ID, parentID, "Task", nil)
		if err != nil {
			t.Fatalf("Create depth %d: %v", depth, err)
		}
		if depth == 1 {
			rootID = node.ID
		}
		if depth == 2 {
			secondID = node.ID
		}
		id := node.ID
		parentID = &id
	}

	// Depth 11 must fail with 422 TASK_CYCLE
	if _, _, _, err := tSvc.Create(userID, c.ID, parentID, "Too deep", nil); err == nil {
		t.Fatalf("expected depth 11 to fail")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.CodeTaskCycle {
		t.Fatalf("expected TASK_CYCLE, got %v", err)
	}

	// Moving root under its own child must fail with 422 TASK_CYCLE
	if _, _, _, err := tSvc.Move(userID, c.ID, rootID, &secondID, 0); err == nil {
		t.Fatalf("expected cycle move to fail")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.CodeTaskCycle {
		t.Fatalf("expected TASK_CYCLE, got %v", err)
	}

	// Cascade complete root marks all 10 tasks complete
	done := true
	_, _, summary, err := tSvc.Update(userID, c.ID, rootID, nil, &done, true)
	if err != nil {
		t.Fatalf("Update cascade: %v", err)
	}
	if summary.Total != 10 || summary.Completed != 10 || summary.Percent != 100 {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	// Delete secondID deletes subtree of 9 nodes, leaving only root
	deletedIDs, _, summaryAfter, err := tSvc.Delete(userID, c.ID, secondID)
	if err != nil {
		t.Fatalf("Delete subtree: %v", err)
	}
	if len(deletedIDs) != 9 || summaryAfter.Total != 1 {
		t.Fatalf("expected 9 deleted and 1 remaining, got del=%d rem=%d", len(deletedIDs), summaryAfter.Total)
	}
}
