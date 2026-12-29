package attachment_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"trello-rustico/internal/attachment"
	"trello-rustico/internal/board"
	"trello-rustico/internal/card"
	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 22, G: 42, B: 69, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestAttachmentUploadValidateServeDelete(t *testing.T) {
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

	bSvc := board.NewService(js, fs, nil)
	cSvc := card.NewService(js, fs, nil)
	aSvc := attachment.NewService(js, fs, 1024*1024, nil)

	userID := "usr_att"
	_, cols, err := bSvc.CreateBoard(userID, "Board", "", nil)
	if err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}
	c, err := cSvc.CreateCard(userID, cols[0].ID, card.CreateInput{Title: "Card"})
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}

	// Reject SVG with 415
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	if _, _, err := aSvc.Upload(userID, c.ID, "xss.svg", svg); err == nil {
		t.Fatalf("expected SVG to be rejected")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Status != 415 {
		t.Fatalf("expected 415, got %v", err)
	}

	// Upload valid PNG
	pngBytes := makeTinyPNG(t)
	att, updatedCard, err := aSvc.Upload(userID, c.ID, "../evil/photo.png", pngBytes)
	if err != nil {
		t.Fatalf("Upload PNG: %v", err)
	}
	if att.MimeType != "image/png" || att.Filename != "photo.png" || len(updatedCard.Attachments) != 1 {
		t.Fatalf("unexpected attachment: %+v", att)
	}

	// Cross-user GetFile returns 404
	if _, _, err := aSvc.GetFile("usr_other", att.ID); err == nil {
		t.Fatalf("expected 404 for cross-user GetFile")
	}

	// Owner GetFile succeeds
	gotAtt, gotData, err := aSvc.GetFile(userID, att.ID)
	if err != nil || gotAtt.ID != att.ID || !bytes.Equal(gotData, pngBytes) {
		t.Fatalf("GetFile failed: err=%v len=%d", err, len(gotData))
	}

	// Delete removes metadata and unlinks file
	afterDel, err := aSvc.Delete(userID, c.ID, att.ID)
	if err != nil || len(afterDel.Attachments) != 0 {
		t.Fatalf("Delete failed: err=%v len=%d", err, len(afterDel.Attachments))
	}
	if _, _, err := aSvc.GetFile(userID, att.ID); err == nil {
		t.Fatalf("expected 404 after delete")
	}
}
