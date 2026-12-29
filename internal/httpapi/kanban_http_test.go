package httpapi_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"trello-rustico/internal/attachment"
	"trello-rustico/internal/auth"
	"trello-rustico/internal/board"
	"trello-rustico/internal/card"
	"trello-rustico/internal/httpapi"
	"trello-rustico/internal/relation"
	"trello-rustico/internal/store"
	"trello-rustico/internal/tasktree"
)

func newFullTestServer(t *testing.T) (*httpapi.Server, string) {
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

	hasher, err := auth.NewHasher(1000)
	if err != nil {
		t.Fatalf("NewHasher: %v", err)
	}
	if _, err := store.SeedDemo(js, hasher.Hash, time.Now); err != nil {
		t.Fatalf("SeedDemo: %v", err)
	}

	clock := func() time.Time { return time.Now().UTC() }
	authSvc := auth.NewService(js, hasher, auth.Config{
		IdleWarning: 300 * time.Second,
		IdleGrace:   60 * time.Second,
		Clock:       clock,
	})
	kanban := &httpapi.KanbanRegistrar{
		Boards:      board.NewService(js, fs, clock),
		Cards:       card.NewService(js, fs, clock),
		Attachments: attachment.NewService(js, fs, 5<<20, clock),
		Tasks:       tasktree.NewService(js, clock),
		Relations:   relation.NewService(js, clock),
	}
	srv := httpapi.NewServer(httpapi.Options{
		AuthService:    authSvc,
		Clock:          clock,
		MaxUploadBytes: 5 << 20,
		Registrars:     []httpapi.RouteRegistrar{kanban},
	})

	// Login as seeded demo user via alias "examine"
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"email":"examine","password":"password"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("demo login failed: %d %s", rec.Code, rec.Body.String())
	}
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	return srv, loginResp.Token
}

func doJSON(t *testing.T, srv http.Handler, token, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var buf *bytes.Buffer
	if body != "" {
		buf = bytes.NewBufferString(body)
	} else {
		buf = bytes.NewBuffer(nil)
	}
	req := httptest.NewRequest(method, path, buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestKanbanFullAPIIntegration(t *testing.T) {
	srv, token := newFullTestServer(t)

	// 1. Create Board
	rec := doJSON(t, srv, token, http.MethodPost, "/api/boards", `{"title":"Sprint 1","description":"Demo"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create board: %d %s", rec.Code, rec.Body.String())
	}
	var createdBoard struct {
		Board   struct{ ID string }   `json:"board"`
		Columns []struct{ ID string } `json:"columns"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createdBoard)
	boardID := createdBoard.Board.ID
	col0 := createdBoard.Columns[0].ID
	col1 := createdBoard.Columns[1].ID

	// 2. Create two cards
	rec = doJSON(t, srv, token, http.MethodPost, "/api/columns/"+col0+"/cards", `{"title":"Card Alpha","color":"navy","emoji":"🚀"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create card 1: %d %s", rec.Code, rec.Body.String())
	}
	var c1Resp struct {
		Card struct{ ID string } `json:"card"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &c1Resp)
	card1 := c1Resp.Card.ID

	rec = doJSON(t, srv, token, http.MethodPost, "/api/columns/"+col1+"/cards", `{"title":"Card Beta","color":"sage"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create card 2: %d %s", rec.Code, rec.Body.String())
	}
	var c2Resp struct {
		Card struct{ ID string } `json:"card"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &c2Resp)
	card2 := c2Resp.Card.ID

	// 3. Add link
	rec = doJSON(t, srv, token, http.MethodPost, "/api/cards/"+card1+"/links", `{"title":"Go","url":"https://go.dev"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add link: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Add nested task tree
	rec = doJSON(t, srv, token, http.MethodPost, "/api/cards/"+card1+"/tasks", `{"title":"Root Task"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create root task: %d %s", rec.Code, rec.Body.String())
	}
	var t1Resp struct {
		Task struct{ ID string } `json:"task"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &t1Resp)
	rec = doJSON(t, srv, token, http.MethodPost, "/api/cards/"+card1+"/tasks", `{"parent_id":"`+t1Resp.Task.ID+`","title":"Child Task"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create child task: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Add relation
	rec = doJSON(t, srv, token, http.MethodPost, "/api/cards/"+card1+"/relations", `{"target_card_id":"`+card2+`","type":"blocks"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create relation: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Upload valid PNG attachment and fetch it with strict security headers
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 36, G: 63, B: 99, A: 255})
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "sample.png")
	_, _ = fw.Write(pngBuf.Bytes())
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/cards/"+card1+"/attachments", &mpBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("Authorization", "Bearer "+token)
	upRec := httptest.NewRecorder()
	srv.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("upload attachment: %d %s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		Attachment struct{ ID string } `json:"attachment"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upResp)

	getAttReq := httptest.NewRequest(http.MethodGet, "/api/attachments/"+upResp.Attachment.ID, nil)
	getAttReq.Header.Set("Authorization", "Bearer "+token)
	getAttRec := httptest.NewRecorder()
	srv.ServeHTTP(getAttRec, getAttReq)
	if getAttRec.Code != http.StatusOK {
		t.Fatalf("get attachment: %d", getAttRec.Code)
	}
	if getAttRec.Header().Get("Content-Security-Policy") != "default-src 'none'" {
		t.Fatalf("expected strict CSP on attachment, got %q", getAttRec.Header().Get("Content-Security-Policy"))
	}

	// 7. Filter board cards
	rec = doJSON(t, srv, token, http.MethodGet, "/api/boards/"+boardID+"/cards?color=navy&has_images=true&has_links=true&has_relations=true", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("filter cards: %d %s", rec.Code, rec.Body.String())
	}
	var fResp struct {
		Cards    []struct{ ID string } `json:"cards"`
		Total    int                   `json:"total"`
		Filtered int                   `json:"filtered"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &fResp)
	if fResp.Total != 2 || fResp.Filtered != 1 || fResp.Cards[0].ID != card1 {
		t.Fatalf("unexpected filter response: %+v", fResp)
	}
}
