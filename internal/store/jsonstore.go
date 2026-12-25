package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"trello-rustico/internal/domain"
)

// Unexported persistence DTOs preserve secret/internal fields (password_hash,
// token_hash, storage_name) in state.json while domain structs keep json:"-".
type persistedUser struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	Name         string    `json:"name"`
	PasswordHash string    `json:"password_hash"`
	CreatedAt    time.Time `json:"created_at"`
}

type persistedSession struct {
	TokenHash      string    `json:"token_hash"`
	UserID         string    `json:"user_id"`
	CreatedAt      time.Time `json:"created_at"`
	LastActivityAt time.Time `json:"last_activity_at"`
}

type persistedAttachment struct {
	ID          string    `json:"id"`
	BoardID     string    `json:"board_id"`
	CardID      string    `json:"card_id"`
	UserID      string    `json:"user_id"`
	Filename    string    `json:"filename"`
	MimeType    string    `json:"mime_type"`
	SizeBytes   int64     `json:"size_bytes"`
	StorageName string    `json:"storage_name"`
	URL         string    `json:"url,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type persistedCard struct {
	ID                string                `json:"id"`
	BoardID           string                `json:"board_id"`
	ColumnID          string                `json:"column_id"`
	Title             string                `json:"title"`
	Description       string                `json:"description"`
	Position          int                   `json:"position"`
	Color             domain.CardColor      `json:"color"`
	Emoji             string                `json:"emoji"`
	Emojis            []string              `json:"emojis"`
	Links             []domain.CardLink     `json:"links"`
	Attachments       []persistedAttachment `json:"attachments"`
	CoverAttachmentID string                `json:"cover_attachment_id"`
	Tasks             []*domain.TaskNode    `json:"tasks"`
	TaskSummary       domain.TaskSummary    `json:"task_summary"`
	AttachmentCount   int                   `json:"attachment_count"`
	RelationCount     int                   `json:"relation_count"`
	CreatedAt         time.Time             `json:"created_at"`
	UpdatedAt         time.Time             `json:"updated_at"`
}

func toPersistedAttachment(att domain.Attachment) persistedAttachment {
	return persistedAttachment{
		ID:          att.ID,
		BoardID:     att.BoardID,
		CardID:      att.CardID,
		UserID:      att.UserID,
		Filename:    att.Filename,
		MimeType:    att.MimeType,
		SizeBytes:   att.SizeBytes,
		StorageName: att.StorageName,
		URL:         att.URL,
		CreatedAt:   att.CreatedAt,
	}
}

func fromPersistedAttachment(att persistedAttachment) domain.Attachment {
	return domain.Attachment{
		ID:          att.ID,
		BoardID:     att.BoardID,
		CardID:      att.CardID,
		UserID:      att.UserID,
		Filename:    att.Filename,
		MimeType:    att.MimeType,
		SizeBytes:   att.SizeBytes,
		StorageName: att.StorageName,
		URL:         att.URL,
		CreatedAt:   att.CreatedAt,
	}
}

func toPersistedCard(card *domain.Card) *persistedCard {
	var atts []persistedAttachment
	if card.Attachments != nil {
		atts = make([]persistedAttachment, len(card.Attachments))
		for i, att := range card.Attachments {
			atts[i] = toPersistedAttachment(att)
		}
	}
	return &persistedCard{
		ID:                card.ID,
		BoardID:           card.BoardID,
		ColumnID:          card.ColumnID,
		Title:             card.Title,
		Description:       card.Description,
		Position:          card.Position,
		Color:             card.Color,
		Emoji:             card.Emoji,
		Emojis:            slices.Clone(card.Emojis),
		Links:             slices.Clone(card.Links),
		Attachments:       atts,
		CoverAttachmentID: card.CoverAttachmentID,
		Tasks:             cloneTaskNodes(card.Tasks),
		TaskSummary:       card.TaskSummary,
		AttachmentCount:   card.AttachmentCount,
		RelationCount:     card.RelationCount,
		CreatedAt:         card.CreatedAt,
		UpdatedAt:         card.UpdatedAt,
	}
}

func fromPersistedCard(pc *persistedCard) *domain.Card {
	var atts []domain.Attachment
	if pc.Attachments != nil {
		atts = make([]domain.Attachment, len(pc.Attachments))
		for i, att := range pc.Attachments {
			atts[i] = fromPersistedAttachment(att)
		}
	}
	return &domain.Card{
		ID:                pc.ID,
		BoardID:           pc.BoardID,
		ColumnID:          pc.ColumnID,
		Title:             pc.Title,
		Description:       pc.Description,
		Position:          pc.Position,
		Color:             pc.Color,
		Emoji:             pc.Emoji,
		Emojis:            slices.Clone(pc.Emojis),
		Links:             slices.Clone(pc.Links),
		Attachments:       atts,
		CoverAttachmentID: pc.CoverAttachmentID,
		Tasks:             cloneTaskNodes(pc.Tasks),
		TaskSummary:       pc.TaskSummary,
		AttachmentCount:   pc.AttachmentCount,
		RelationCount:     pc.RelationCount,
		CreatedAt:         pc.CreatedAt,
		UpdatedAt:         pc.UpdatedAt,
	}
}

type persistedState struct {
	Version     int                             `json:"version"`
	Users       map[string]*persistedUser       `json:"users"`
	Sessions    map[string]*persistedSession    `json:"sessions"`
	Boards      map[string]*domain.Board        `json:"boards"`
	Columns     map[string]*domain.Column       `json:"columns"`
	Cards       map[string]*persistedCard       `json:"cards"`
	Attachments map[string]*persistedAttachment `json:"attachments"`
	Relations   map[string]*domain.CardRelation `json:"relations"`
}

func toPersistedState(st *State) *persistedState {
	ps := &persistedState{
		Version:     CurrentSchemaVersion,
		Users:       make(map[string]*persistedUser, len(st.Users)),
		Sessions:    make(map[string]*persistedSession, len(st.Sessions)),
		Boards:      make(map[string]*domain.Board, len(st.Boards)),
		Columns:     make(map[string]*domain.Column, len(st.Columns)),
		Cards:       make(map[string]*persistedCard, len(st.Cards)),
		Attachments: make(map[string]*persistedAttachment, len(st.Attachments)),
		Relations:   make(map[string]*domain.CardRelation, len(st.Relations)),
	}

	for k, u := range st.Users {
		if u == nil {
			continue
		}
		ps.Users[k] = &persistedUser{
			ID:           u.ID,
			Email:        u.Email,
			Name:         u.Name,
			PasswordHash: u.PasswordHash,
			CreatedAt:    u.CreatedAt,
		}
	}
	for k, s := range st.Sessions {
		if s == nil {
			continue
		}
		ps.Sessions[k] = &persistedSession{
			TokenHash:      s.TokenHash,
			UserID:         s.UserID,
			CreatedAt:      s.CreatedAt,
			LastActivityAt: s.LastActivityAt,
		}
	}
	for k, b := range st.Boards {
		if b == nil {
			continue
		}
		cp := *b
		ps.Boards[k] = &cp
	}
	for k, col := range st.Columns {
		if col == nil {
			continue
		}
		cp := *col
		ps.Columns[k] = &cp
	}
	for k, card := range st.Cards {
		if card == nil {
			continue
		}
		ps.Cards[k] = toPersistedCard(card)
	}
	for k, att := range st.Attachments {
		if att == nil {
			continue
		}
		pa := toPersistedAttachment(*att)
		ps.Attachments[k] = &pa
	}
	for k, rel := range st.Relations {
		if rel == nil {
			continue
		}
		cp := *rel
		ps.Relations[k] = &cp
	}

	return ps
}

func fromPersistedState(ps *persistedState) (*State, error) {
	if ps == nil {
		return nil, errors.New("store: corrupted state file: nil root")
	}
	if ps.Version != CurrentSchemaVersion {
		return nil, fmt.Errorf("store: unsupported state version %d (expected %d)", ps.Version, CurrentSchemaVersion)
	}

	st := NewState()
	st.Version = ps.Version

	for k, u := range ps.Users {
		if u == nil {
			return nil, fmt.Errorf("store: corrupted state file: nil user entry %q", k)
		}
		st.Users[k] = &domain.User{
			ID:           u.ID,
			Email:        u.Email,
			Name:         u.Name,
			PasswordHash: u.PasswordHash,
			CreatedAt:    u.CreatedAt,
		}
	}
	for k, s := range ps.Sessions {
		if s == nil {
			return nil, fmt.Errorf("store: corrupted state file: nil session entry %q", k)
		}
		st.Sessions[k] = &domain.Session{
			TokenHash:      s.TokenHash,
			UserID:         s.UserID,
			CreatedAt:      s.CreatedAt,
			LastActivityAt: s.LastActivityAt,
		}
	}
	for k, b := range ps.Boards {
		if b == nil {
			return nil, fmt.Errorf("store: corrupted state file: nil board entry %q", k)
		}
		cp := *b
		st.Boards[k] = &cp
	}
	for k, col := range ps.Columns {
		if col == nil {
			return nil, fmt.Errorf("store: corrupted state file: nil column entry %q", k)
		}
		cp := *col
		st.Columns[k] = &cp
	}
	for k, att := range ps.Attachments {
		if att == nil {
			return nil, fmt.Errorf("store: corrupted state file: nil attachment entry %q", k)
		}
		domAtt := fromPersistedAttachment(*att)
		st.Attachments[k] = &domAtt
	}
	for k, card := range ps.Cards {
		if card == nil {
			return nil, fmt.Errorf("store: corrupted state file: nil card entry %q", k)
		}
		domCard := fromPersistedCard(card)
		for i := range domCard.Attachments {
			if domCard.Attachments[i].StorageName == "" {
				if top, ok := st.Attachments[domCard.Attachments[i].ID]; ok && top != nil {
					domCard.Attachments[i].StorageName = top.StorageName
				}
			}
		}
		st.Cards[k] = domCard
	}
	for k, rel := range ps.Relations {
		if rel == nil {
			return nil, fmt.Errorf("store: corrupted state file: nil relation entry %q", k)
		}
		cp := *rel
		st.Relations[k] = &cp
	}

	return st, nil
}

// JSONStore implements Store backed by an atomically-replaced state.json file.
type JSONStore struct {
	mu        sync.RWMutex
	dataDir   string
	statePath string
	state     *State
	closed    bool
}

// NewJSONStore opens or initializes a JSONStore inside dataDir.
func NewJSONStore(dataDir string) (*JSONStore, error) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return nil, errors.New("store: dataDir must not be empty")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("store: create dataDir %q: %w", dir, err)
	}

	statePath := filepath.Join(dir, "state.json")
	raw, err := os.ReadFile(statePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &JSONStore{
				dataDir:   dir,
				statePath: statePath,
				state:     NewState(),
			}, nil
		}
		return nil, fmt.Errorf("store: read state file: %w", err)
	}

	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("store: corrupted state file: empty")
	}

	var ps persistedState
	if err := json.Unmarshal(raw, &ps); err != nil {
		return nil, fmt.Errorf("store: corrupted state file: %w", err)
	}

	st, err := fromPersistedState(&ps)
	if err != nil {
		return nil, err
	}

	return &JSONStore{
		dataDir:   dir,
		statePath: statePath,
		state:     st,
	}, nil
}

// Read clones state under RLock, releases the lock, and runs fn on the isolated snapshot.
func (s *JSONStore) Read(fn func(state *State) error) error {
	if fn == nil {
		return errors.New("store: Read callback must not be nil")
	}

	s.mu.RLock()
	if s.closed {
		s.mu.RUnlock()
		return ErrStoreClosed
	}
	snap := s.state.Clone()
	s.mu.RUnlock()

	return fn(snap)
}

// Update clones state into a draft under Lock, executes fn, rolls back on error,
// and otherwise atomically persists draft to disk before committing to memory.
func (s *JSONStore) Update(fn func(state *State) error) error {
	if fn == nil {
		return errors.New("store: Update callback must not be nil")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrStoreClosed
	}

	draft := s.state.Clone()
	if err := fn(draft); err != nil {
		return err
	}
	draft.Version = CurrentSchemaVersion

	renamed, err := s.persistAtomic(draft)
	if renamed {
		// Once os.Rename has succeeded, disk holds draft; keep memory consistent.
		s.state = draft
	}
	if err != nil {
		return err
	}
	return nil
}

// Close marks the store closed. Subsequent Read/Update calls return ErrStoreClosed.
func (s *JSONStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

func (s *JSONStore) persistAtomic(draft *State) (renamed bool, err error) {
	ps := toPersistedState(draft)
	encoded, err := json.MarshalIndent(ps, "", "  ")
	if err != nil {
		return false, fmt.Errorf("store: marshal state: %w", err)
	}
	encoded = append(encoded, '\n')

	tmp, err := os.CreateTemp(s.dataDir, ".state-*.tmp")
	if err != nil {
		return false, fmt.Errorf("store: create temp state file: %w", err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(encoded); err != nil {
		return false, fmt.Errorf("store: write temp state file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return false, fmt.Errorf("store: sync temp state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return false, fmt.Errorf("store: close temp state file: %w", err)
	}
	if err := os.Rename(tmpPath, s.statePath); err != nil {
		return false, fmt.Errorf("store: rename state file: %w", err)
	}
	committed = true

	if err := syncDir(s.dataDir); err != nil {
		return true, fmt.Errorf("store: sync data directory: %w", err)
	}
	return true, nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}
