package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"trello-rustico/internal/domain"
)

func assertNoTempFiles(t *testing.T, dir, prefix string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			t.Errorf("leftover temp file found in %q: %s", dir, e.Name())
		}
	}
}

func TestJSONStore_PersistenceReload(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}

	now := time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC)
	rootTaskID := "tsk_root"
	childTaskID := "tsk_child"

	err = st.Update(func(s *State) error {
		s.Users["usr_1"] = &domain.User{
			ID:           "usr_1",
			Email:        "alice@example.com",
			Name:         "Alice",
			PasswordHash: "pbkdf2_sha256$1000$SALT_SECRET$HASH_SECRET",
			CreatedAt:    now,
		}
		s.Sessions["tok_hash_1"] = &domain.Session{
			TokenHash:      "tok_hash_1",
			UserID:         "usr_1",
			CreatedAt:      now,
			LastActivityAt: now,
		}
		s.Boards["brd_1"] = &domain.Board{
			ID:          "brd_1",
			UserID:      "usr_1",
			Title:       "Board 1",
			Description: "Desc",
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		s.Columns["col_1"] = &domain.Column{
			ID:        "col_1",
			BoardID:   "brd_1",
			Title:     "Todo",
			Position:  0,
			CreatedAt: now,
			UpdatedAt: now,
		}
		s.Cards["crd_1"] = &domain.Card{
			ID:          "crd_1",
			BoardID:     "brd_1",
			ColumnID:    "col_1",
			Title:       "Card 1",
			Description: "Markdown **text**",
			Position:    0,
			Color:       domain.ColorNavy,
			Emoji:       "🚀",
			Emojis:      []string{"🚀", "✅"},
			Links: []domain.CardLink{
				{ID: "lnk_1", Title: "Go", URL: "https://go.dev", CreatedAt: now},
			},
			Attachments: []domain.Attachment{
				{
					ID:          "att_1",
					BoardID:     "brd_1",
					CardID:      "crd_1",
					UserID:      "usr_1",
					Filename:    "pic.png",
					MimeType:    "image/png",
					SizeBytes:   42,
					StorageName: "uuid_pic_internal.png",
					URL:         "/api/attachments/att_1",
					CreatedAt:   now,
				},
			},
			Tasks: []*domain.TaskNode{
				{
					ID:        rootTaskID,
					CardID:    "crd_1",
					ParentID:  nil,
					Title:     "Root",
					Completed: false,
					Position:  0,
					Children: []*domain.TaskNode{
						{
							ID:        childTaskID,
							CardID:    "crd_1",
							ParentID:  strPtr(rootTaskID),
							Title:     "Child",
							Completed: true,
							Position:  0,
							Children: []*domain.TaskNode{
								{
									ID:        "tsk_grandchild",
									CardID:    "crd_1",
									ParentID:  strPtr(childTaskID),
									Title:     "Grandchild",
									Completed: false,
									Position:  0,
									Children:  []*domain.TaskNode{},
									CreatedAt: now,
									UpdatedAt: now,
								},
							},
							CreatedAt: now,
							UpdatedAt: now,
						},
					},
					CreatedAt: now,
					UpdatedAt: now,
				},
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		s.Attachments["att_1"] = &domain.Attachment{
			ID:          "att_1",
			BoardID:     "brd_1",
			CardID:      "crd_1",
			UserID:      "usr_1",
			Filename:    "pic.png",
			MimeType:    "image/png",
			SizeBytes:   42,
			StorageName: "uuid_pic_internal.png",
			URL:         "/api/attachments/att_1",
			CreatedAt:   now,
		}
		s.Relations["rel_1"] = &domain.CardRelation{
			ID:           "rel_1",
			BoardID:      "brd_1",
			SourceCardID: "crd_1",
			TargetCardID: "crd_2",
			Type:         domain.RelationBlocks,
			CreatedAt:    now,
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	assertNoTempFiles(t, dir, ".state-")

	// Verify state.json contains persisted secret fields, while json.Marshal(domain.User) does NOT
	rawDisk, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("ReadFile state.json: %v", err)
	}
	if !strings.Contains(string(rawDisk), `"version": 1`) {
		t.Errorf("state.json missing version 1")
	}
	if !strings.Contains(string(rawDisk), "HASH_SECRET") {
		t.Errorf("state.json missing persisted password_hash")
	}
	if !strings.Contains(string(rawDisk), "tok_hash_1") {
		t.Errorf("state.json missing persisted token_hash")
	}
	if !strings.Contains(string(rawDisk), "uuid_pic_internal.png") {
		t.Errorf("state.json missing persisted storage_name")
	}

	var u domain.User
	_ = st.Read(func(s *State) error { u = *s.Users["usr_1"]; return nil })
	pubJSON, _ := json.Marshal(u)
	if strings.Contains(string(pubJSON), "HASH_SECRET") || strings.Contains(string(pubJSON), "password_hash") {
		t.Fatalf("domain.User marshaled PasswordHash: %s", string(pubJSON))
	}

	// Reopen brand-new JSONStore from disk and verify full fidelity reload
	reopened, err := NewJSONStore(dir)
	if err != nil {
		t.Fatalf("reopen NewJSONStore: %v", err)
	}
	defer reopened.Close()

	if err := reopened.Read(func(s *State) error {
		if s.Version != CurrentSchemaVersion {
			t.Errorf("Version = %d, want %d", s.Version, CurrentSchemaVersion)
		}
		if got := s.Users["usr_1"].PasswordHash; got != "pbkdf2_sha256$1000$SALT_SECRET$HASH_SECRET" {
			t.Errorf("reloaded PasswordHash = %q", got)
		}
		if got := s.Sessions["tok_hash_1"].TokenHash; got != "tok_hash_1" {
			t.Errorf("reloaded TokenHash = %q", got)
		}
		if got := s.Attachments["att_1"].StorageName; got != "uuid_pic_internal.png" {
			t.Errorf("reloaded StorageName = %q", got)
		}
		card := s.Cards["crd_1"]
		if card == nil || len(card.Links) != 1 || len(card.Emojis) != 2 || len(card.Attachments) != 1 {
			t.Fatalf("reloaded card slices corrupted: %+v", card)
		}
		if got := card.Attachments[0].StorageName; got != "uuid_pic_internal.png" {
			t.Errorf("reloaded Card.Attachments[0].StorageName = %q, want uuid_pic_internal.png", got)
		}
		cardJSON, err := json.Marshal(card)
		if err != nil {
			t.Fatalf("marshal reloaded card: %v", err)
		}
		if strings.Contains(string(cardJSON), "storage_name") || strings.Contains(string(cardJSON), "uuid_pic_internal.png") {
			t.Fatalf("domain.Card JSON leaked StorageName: %s", string(cardJSON))
		}
		grand := card.Tasks[0].Children[0].Children[0]
		if grand.ID != "tsk_grandchild" || grand.ParentID == nil || *grand.ParentID != childTaskID {
			t.Fatalf("reloaded 3-level task tree corrupted: %+v", grand)
		}
		if rel := s.Relations["rel_1"]; rel == nil || rel.Type != domain.RelationBlocks {
			t.Fatalf("reloaded relation corrupted: %+v", rel)
		}
		return nil
	}); err != nil {
		t.Fatalf("reopened Read: %v", err)
	}
}

func TestJSONStore_UpdateRollbackOnError(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	defer st.Close()

	parentID := "tsk_1"
	if err := st.Update(func(s *State) error {
		s.Cards["crd_1"] = &domain.Card{
			ID:     "crd_1",
			Title:  "Original",
			Emojis: []string{"🔥"},
			Links:  []domain.CardLink{{ID: "lnk_1", Title: "Orig", URL: "https://example.com"}},
			Tasks: []*domain.TaskNode{
				{
					ID:    "tsk_1",
					Title: "RootTask",
					Children: []*domain.TaskNode{
						{ID: "tsk_2", ParentID: strPtr(parentID), Title: "ChildTask"},
					},
				},
			},
		}
		return nil
	}); err != nil {
		t.Fatalf("initial Update: %v", err)
	}

	beforeDisk, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("ReadFile before: %v", err)
	}

	boom := errors.New("intentional rollback")
	err = st.Update(func(s *State) error {
		c := s.Cards["crd_1"]
		c.Title = "Mutated"
		c.Emojis[0] = "💥"
		c.Links[0].Title = "Hacked"
		c.Tasks[0].Title = "MutatedRoot"
		*c.Tasks[0].Children[0].ParentID = "mutated_parent"
		c.Tasks[0].Children[0].Title = "MutatedChild"
		s.Users["usr_bad"] = &domain.User{ID: "usr_bad", Email: "bad@example.com"}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}

	afterDisk, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("ReadFile after: %v", err)
	}
	if !bytes.Equal(beforeDisk, afterDisk) {
		t.Fatalf("state.json changed despite rollback")
	}
	assertNoTempFiles(t, dir, ".state-")

	_ = st.Read(func(s *State) error {
		if len(s.Users) != 0 {
			t.Errorf("rolled back user leaked into live state")
		}
		c := s.Cards["crd_1"]
		if c.Title != "Original" || c.Emojis[0] != "🔥" || c.Links[0].Title != "Orig" {
			t.Errorf("live card was mutated during rolled-back Update: %+v", c)
		}
		if c.Tasks[0].Title != "RootTask" || c.Tasks[0].Children[0].Title != "ChildTask" || *c.Tasks[0].Children[0].ParentID != "tsk_1" {
			t.Errorf("live task tree was mutated during rolled-back Update: %+v", c.Tasks[0])
		}
		return nil
	})
}

func TestJSONStore_ReadIsolation(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	defer st.Close()

	_ = st.Update(func(s *State) error {
		s.Cards["crd_1"] = &domain.Card{
			ID:     "crd_1",
			Title:  "Safe",
			Emojis: []string{"✅"},
			Tasks: []*domain.TaskNode{
				{ID: "tsk_1", Title: "Stay", Children: []*domain.TaskNode{{ID: "tsk_2", Title: "Inner"}}},
			},
		}
		return nil
	})

	_ = st.Read(func(s *State) error {
		s.Cards["crd_1"].Title = "Corrupted"
		s.Cards["crd_1"].Emojis[0] = "❌"
		s.Cards["crd_1"].Tasks[0].Children[0].Title = "CorruptedInner"
		delete(s.Cards, "crd_1")
		return nil
	})

	_ = st.Read(func(s *State) error {
		c := s.Cards["crd_1"]
		if c == nil || c.Title != "Safe" || c.Emojis[0] != "✅" || c.Tasks[0].Children[0].Title != "Inner" {
			t.Fatalf("Read snapshot mutation leaked into live state: %+v", c)
		}
		return nil
	})
}

func TestJSONStore_StartupEdgeCases(t *testing.T) {
	t.Run("missing state initializes empty v1", func(t *testing.T) {
		st, err := NewJSONStore(t.TempDir())
		if err != nil {
			t.Fatalf("NewJSONStore: %v", err)
		}
		defer st.Close()
		_ = st.Read(func(s *State) error {
			if s.Version != CurrentSchemaVersion || s.Users == nil || s.Sessions == nil || s.Boards == nil || s.Columns == nil || s.Cards == nil || s.Attachments == nil || s.Relations == nil {
				t.Fatalf("empty state not properly initialized: %+v", s)
			}
			return nil
		})
	})

	badFiles := []struct {
		name    string
		content string
	}{
		{"corrupted json", `{bad`},
		{"empty file", ``},
		{"whitespace only", "   \n\t "},
		{"unsupported version", `{"version": 99}`},
		{"null map entry", `{"version": 1, "users": {"u1": null}}`},
	}

	for _, tc := range badFiles {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "state.json")
			if err := os.WriteFile(p, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("write bad state: %v", err)
			}
			if _, err := NewJSONStore(dir); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			// Verify corrupted file was NOT silently wiped
			got, _ := os.ReadFile(p)
			if string(got) != tc.content {
				t.Fatalf("corrupted state.json was modified!")
			}
		})
	}
}

func TestJSONStore_Close(t *testing.T) {
	st, err := NewJSONStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("second Close (idempotent): %v", err)
	}
	if err := st.Read(func(*State) error { return nil }); !errors.Is(err, ErrStoreClosed) {
		t.Errorf("Read after Close = %v, want ErrStoreClosed", err)
	}
	if err := st.Update(func(*State) error { return nil }); !errors.Is(err, ErrStoreClosed) {
		t.Errorf("Update after Close = %v, want ErrStoreClosed", err)
	}
}

func TestJSONStore_ConcurrencyRace(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	defer st.Close()

	const writers = 20
	const readers = 20
	rollbackErr := errors.New("rollback")

	var wg sync.WaitGroup
	for i := range writers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			// Half commit, half intentionally rollback
			_ = st.Update(func(s *State) error {
				uid := fmt.Sprintf("usr_%d", id)
				s.Users[uid] = &domain.User{
					ID:    uid,
					Email: fmt.Sprintf("u%d@example.com", id),
				}
				if id%2 == 1 {
					return rollbackErr
				}
				return nil
			})
		}(i)
	}
	for range readers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				_ = st.Read(func(s *State) error {
					_ = len(s.Users)
					return nil
				})
			}
		}()
	}
	wg.Wait()

	var count int
	_ = st.Read(func(s *State) error {
		count = len(s.Users)
		return nil
	})
	if count != writers/2 {
		t.Fatalf("committed user count = %d, want %d", count, writers/2)
	}
	assertNoTempFiles(t, dir, ".state-")

	reopened, err := NewJSONStore(dir)
	if err != nil {
		t.Fatalf("reopen after concurrent updates: %v", err)
	}
	defer reopened.Close()
	_ = reopened.Read(func(s *State) error {
		if len(s.Users) != writers/2 {
			t.Fatalf("reloaded user count = %d, want %d", len(s.Users), writers/2)
		}
		return nil
	})
}

func TestFileStore_SaveReadOpenDelete(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "uploads")
	fs, err := NewFileStore(dir)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	defer fs.Close()

	payload1 := []byte("first-png-bytes")
	if err := fs.Save("img_001.png", payload1); err != nil {
		t.Fatalf("Save 1: %v", err)
	}
	assertNoTempFiles(t, dir, ".upload-")

	got, err := fs.Read("img_001.png")
	if err != nil || !bytes.Equal(got, payload1) {
		t.Fatalf("Read 1 = (%q, %v), want %q", got, err, payload1)
	}

	f, err := fs.Open("img_001.png")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	openedBytes, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil || !bytes.Equal(openedBytes, payload1) {
		t.Fatalf("Open ReadAll = (%q, %v)", openedBytes, err)
	}

	// Atomic overwrite
	payload2 := []byte("second-version-bytes")
	if err := fs.Save("img_001.png", payload2); err != nil {
		t.Fatalf("Save overwrite: %v", err)
	}
	assertNoTempFiles(t, dir, ".upload-")
	got2, err := fs.Read("img_001.png")
	if err != nil || !bytes.Equal(got2, payload2) {
		t.Fatalf("Read after overwrite = (%q, %v)", got2, err)
	}

	// Delete + missing read + idempotent delete
	if err := fs.Delete("img_001.png"); err != nil {
		t.Fatalf("Delete 1: %v", err)
	}
	if _, err := fs.Read("img_001.png"); !errors.Is(err, ErrFileNotFound) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Read after Delete = %v, want ErrFileNotFound/os.ErrNotExist", err)
	}
	if err := fs.Delete("img_001.png"); err != nil {
		t.Fatalf("Delete 2 (idempotent) = %v, want nil", err)
	}
}

func TestFileStore_PathTraversalAndSymlinkEscape(t *testing.T) {
	parent := t.TempDir()
	uploads := filepath.Join(parent, "uploads")
	fs, err := NewFileStore(uploads)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	defer fs.Close()

	badNames := []string{
		"",
		".",
		"..",
		"../evil.png",
		"../../etc/passwd",
		"/etc/passwd",
		"sub/file.png",
		`sub\file.png`,
		"a\x00b.png",
		".hidden",
		".upload-1.tmp",
		"a..b.png",
		strings.Repeat("a", 129) + ".png",
	}
	for _, name := range badNames {
		if err := fs.Save(name, []byte("x")); !errors.Is(err, ErrInvalidFileName) {
			t.Errorf("Save(%q) = %v, want ErrInvalidFileName", name, err)
		}
		if _, err := fs.Read(name); !errors.Is(err, ErrInvalidFileName) {
			t.Errorf("Read(%q) = %v, want ErrInvalidFileName", name, err)
		}
		if _, err := fs.Open(name); !errors.Is(err, ErrInvalidFileName) {
			t.Errorf("Open(%q) = %v, want ErrInvalidFileName", name, err)
		}
		if err := fs.Delete(name); !errors.Is(err, ErrInvalidFileName) {
			t.Errorf("Delete(%q) = %v, want ErrInvalidFileName", name, err)
		}
	}

	// Symlink escape test via os.Root
	secretOutside := filepath.Join(parent, "secret.txt")
	if err := os.WriteFile(secretOutside, []byte("top-secret"), 0o600); err != nil {
		t.Fatalf("write outside secret: %v", err)
	}
	symlinkPath := filepath.Join(uploads, "escape.png")
	if err := os.Symlink(secretOutside, symlinkPath); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	if _, err := fs.Read("escape.png"); err == nil {
		t.Fatalf("expected os.Root to block symlink escape outside uploads dir")
	}
}

func TestFileStore_ConcurrencyRace(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "uploads")
	fs, err := NewFileStore(dir)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	defer fs.Close()

	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			name := fmt.Sprintf("file_%d.png", id)
			data := []byte(fmt.Sprintf("payload-%d", id))
			if err := fs.Save(name, data); err != nil {
				t.Errorf("Save %s: %v", name, err)
				return
			}
			got, err := fs.Read(name)
			if err != nil || !bytes.Equal(got, data) {
				t.Errorf("Read %s: (%q, %v)", name, got, err)
			}
			if err := fs.Save(name, append(data, '!')); err != nil {
				t.Errorf("Overwrite %s: %v", name, err)
			}
			if err := fs.Delete(name); err != nil {
				t.Errorf("Delete %s: %v", name, err)
			}
		}(i)
	}
	wg.Wait()
	assertNoTempFiles(t, dir, ".upload-")
}

func TestSeedDemo_IdempotentAndSecure(t *testing.T) {
	dir := t.TempDir()
	st, err := NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}

	mockHasher := func(pw string) (string, error) {
		sum := sha256.Sum256([]byte("salt:" + pw))
		return "mock_hash$" + hex.EncodeToString(sum[:]), nil
	}
	fixedNow := func() time.Time { return time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC) }

	seeded, err := SeedDemo(st, mockHasher, fixedNow)
	if err != nil || !seeded {
		t.Fatalf("SeedDemo #1 = (%v, %v), want (true, nil)", seeded, err)
	}

	// Verify rich showcase graph
	_ = st.Read(func(s *State) error {
		if len(s.Users) != 1 {
			t.Errorf("Users = %d, want 1", len(s.Users))
		}
		if len(s.Boards) != 1 {
			t.Errorf("Boards = %d, want 1", len(s.Boards))
		}
		if len(s.Columns) != 3 {
			t.Errorf("Columns = %d, want 3", len(s.Columns))
		}
		if len(s.Cards) != 5 {
			t.Errorf("Cards = %d, want 5", len(s.Cards))
		}
		if len(s.Relations) != 3 {
			t.Errorf("Relations = %d, want 3", len(s.Relations))
		}

		var foundDemoUser bool
		for _, u := range s.Users {
			if u.Email == DemoUserEmail && strings.HasPrefix(u.PasswordHash, "mock_hash$") {
				foundDemoUser = true
			}
		}
		if !foundDemoUser {
			t.Errorf("demo user %q with hashed password not found", DemoUserEmail)
		}

		var has3LevelTree bool
		for _, c := range s.Cards {
			if !c.Color.IsValid() {
				t.Errorf("invalid seeded card color: %q", c.Color)
			}
			for _, lnk := range c.Links {
				if _, err := domain.ValidateLinkURL(lnk.URL); err != nil {
					t.Errorf("invalid seeded link URL %q: %v", lnk.URL, err)
				}
			}
			for _, root := range c.Tasks {
				for _, ch := range root.Children {
					if len(ch.Children) > 0 {
						has3LevelTree = true
					}
				}
			}
		}
		if !has3LevelTree {
			t.Errorf("expected at least one 3-level nested task tree in seeded cards")
		}
		return nil
	})

	// Verify literal plaintext "password" is NEVER written to state.json
	rawDisk, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("ReadFile state.json: %v", err)
	}
	if strings.Contains(string(rawDisk), `"password"`) {
		t.Fatalf("state.json contains plaintext password!")
	}
	if !strings.Contains(string(rawDisk), "mock_hash$") {
		t.Fatalf("state.json missing hashed demo password")
	}

	// Second call on same store must be idempotent
	seeded2, err := SeedDemo(st, mockHasher, fixedNow)
	if err != nil || seeded2 {
		t.Fatalf("SeedDemo #2 = (%v, %v), want (false, nil)", seeded2, err)
	}
	_ = st.Close()

	// Third call after fresh reopen must also be idempotent
	st2, err := NewJSONStore(dir)
	if err != nil {
		t.Fatalf("reopen JSONStore: %v", err)
	}
	defer st2.Close()

	seeded3, err := SeedDemo(st2, mockHasher, fixedNow)
	if err != nil || seeded3 {
		t.Fatalf("SeedDemo #3 = (%v, %v), want (false, nil)", seeded3, err)
	}
	_ = st2.Read(func(s *State) error {
		if len(s.Users) != 1 || len(s.Boards) != 1 || len(s.Cards) != 5 {
			t.Fatalf("idempotent seed created duplicates: users=%d boards=%d cards=%d", len(s.Users), len(s.Boards), len(s.Cards))
		}
		return nil
	})
}
