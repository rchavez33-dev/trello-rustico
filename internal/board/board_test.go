package board_test

import (
	"testing"
	"time"

	"trello-rustico/internal/board"
	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

func newTestBoardService(t *testing.T) (*board.Service, *store.JSONStore, *store.RootFileStore) {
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
	svc := board.NewService(js, fs, func() time.Time {
		now = now.Add(time.Second)
		return now
	})
	return svc, js, fs
}

func TestBoardAndColumnLifecycle(t *testing.T) {
	svc, _, _ := newTestBoardService(t)
	userA := "usr_a"
	userB := "usr_b"

	b, cols, err := svc.CreateBoard(userA, "Proyecto Alfa", "Descripción inicial", nil)
	if err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}
	if len(cols) != 3 {
		t.Fatalf("expected 3 default columns, got %d", len(cols))
	}

	// Ownership isolation: userB gets 404
	if _, err := svc.GetBoard(userB, b.ID); err == nil {
		t.Fatalf("expected 404 for cross-user GetBoard")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Status != 404 {
		t.Fatalf("expected 404 AppError, got %v", err)
	}

	// Update board
	newTitle := "Proyecto Beta"
	updated, err := svc.UpdateBoard(userA, b.ID, &newTitle, nil)
	if err != nil {
		t.Fatalf("UpdateBoard: %v", err)
	}
	if updated.Title != newTitle {
		t.Fatalf("expected %q, got %q", newTitle, updated.Title)
	}

	// Add column at position 1
	pos := 1
	colNew, err := svc.CreateColumn(userA, b.ID, "Revisión", &pos)
	if err != nil {
		t.Fatalf("CreateColumn: %v", err)
	}
	if colNew.Position != 1 {
		t.Fatalf("expected position 1, got %d", colNew.Position)
	}

	// Move column to end
	moved, allCols, err := svc.MoveColumn(userA, colNew.ID, 99)
	if err != nil {
		t.Fatalf("MoveColumn: %v", err)
	}
	if moved.Position != 3 || len(allCols) != 4 {
		t.Fatalf("expected moved pos 3 of 4, got pos %d of %d", moved.Position, len(allCols))
	}
	for i, c := range allCols {
		if c.Position != i {
			t.Fatalf("column %d has non-normalized position %d", i, c.Position)
		}
	}

	// Delete column normalizes remaining positions
	if err := svc.DeleteColumn(userA, cols[0].ID); err != nil {
		t.Fatalf("DeleteColumn: %v", err)
	}
	snap, err := svc.GetBoard(userA, b.ID)
	if err != nil {
		t.Fatalf("GetBoard: %v", err)
	}
	if len(snap.Columns) != 3 {
		t.Fatalf("expected 3 remaining columns, got %d", len(snap.Columns))
	}
	for i, c := range snap.Columns {
		if c.Position != i {
			t.Fatalf("remaining column %d has position %d", i, c.Position)
		}
	}
}

func TestDeleteBoardCascadesEverythingAndUnlinksFiles(t *testing.T) {
	svc, js, fs := newTestBoardService(t)
	userID := "usr_owner"

	b, cols, err := svc.CreateBoard(userID, "Tablero Cascada", "", nil)
	if err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}

	if err := fs.Save("img1.png", []byte("fake")); err != nil {
		t.Fatalf("fs.Save: %v", err)
	}

	// Seed card, attachment, and relation directly in state
	err = js.Update(func(st *store.State) error {
		c1 := &domain.Card{
			ID:       "crd_1",
			BoardID:  b.ID,
			ColumnID: cols[0].ID,
			Title:    "Card 1",
			Attachments: []domain.Attachment{
				{ID: "att_1", BoardID: b.ID, CardID: "crd_1", UserID: userID, StorageName: "img1.png"},
			},
		}
		c2 := &domain.Card{
			ID:       "crd_2",
			BoardID:  b.ID,
			ColumnID: cols[1].ID,
			Title:    "Card 2",
		}
		st.Cards[c1.ID] = c1
		st.Cards[c2.ID] = c2
		st.Attachments["att_1"] = &domain.Attachment{ID: "att_1", BoardID: b.ID, CardID: "crd_1", UserID: userID, StorageName: "img1.png"}
		st.Relations["rel_1"] = &domain.CardRelation{ID: "rel_1", BoardID: b.ID, SourceCardID: "crd_1", TargetCardID: "crd_2", Type: domain.RelationBlocks}
		return nil
	})
	if err != nil {
		t.Fatalf("seed update: %v", err)
	}

	if err := svc.DeleteBoard(userID, b.ID); err != nil {
		t.Fatalf("DeleteBoard: %v", err)
	}

	_ = js.Read(func(st *store.State) error {
		if len(st.Boards) != 0 || len(st.Columns) != 0 || len(st.Cards) != 0 || len(st.Attachments) != 0 || len(st.Relations) != 0 {
			t.Fatalf("expected all cascaded entities deleted, got b=%d c=%d k=%d a=%d r=%d",
				len(st.Boards), len(st.Columns), len(st.Cards), len(st.Attachments), len(st.Relations))
		}
		return nil
	})

	if _, err := fs.Read("img1.png"); err == nil {
		t.Fatalf("expected attachment file to be unlinked")
	}
}
