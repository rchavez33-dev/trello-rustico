package store

import (
	"errors"
	"slices"

	"trello-rustico/internal/domain"
)

// CurrentSchemaVersion is the persisted state.json schema version.
const CurrentSchemaVersion = 1

var (
	// ErrStoreClosed is returned when operations are attempted on a closed store.
	ErrStoreClosed = errors.New("store: store is closed")
	// ErrInvalidFileName is returned when a file name fails strict flat-basename validation.
	ErrInvalidFileName = errors.New("store: invalid file name")
	// ErrFileNotFound is returned when a requested upload file does not exist.
	ErrFileNotFound = errors.New("store: file not found")
)

// Store provides thread-safe, transactional access to workspace state.
type Store interface {
	// Read executes fn with a deep-cloned point-in-time snapshot of State.
	// Mutations to the snapshot inside fn never affect live state.
	Read(fn func(state *State) error) error

	// Update executes fn against an isolated deep clone (draft) of State.
	// If fn returns a non-nil error, the transaction rolls back completely
	// (neither memory nor disk is modified). On nil error, draft is persisted
	// atomically to disk before committing to live memory.
	Update(fn func(state *State) error) error

	// Close marks the store closed. Idempotent.
	Close() error
}

// State holds the complete workspace entity graph in memory.
type State struct {
	Version     int                             // Always CurrentSchemaVersion (1)
	Users       map[string]*domain.User         // keyed by User.ID
	Sessions    map[string]*domain.Session      // keyed by Session.TokenHash (SHA-256 hex)
	Boards      map[string]*domain.Board        // keyed by Board.ID
	Columns     map[string]*domain.Column       // keyed by Column.ID
	Cards       map[string]*domain.Card         // keyed by Card.ID
	Attachments map[string]*domain.Attachment   // keyed by Attachment.ID
	Relations   map[string]*domain.CardRelation // keyed by CardRelation.ID
}

// NewState constructs an initialized empty State at CurrentSchemaVersion.
func NewState() *State {
	return &State{
		Version:     CurrentSchemaVersion,
		Users:       make(map[string]*domain.User),
		Sessions:    make(map[string]*domain.Session),
		Boards:      make(map[string]*domain.Board),
		Columns:     make(map[string]*domain.Column),
		Cards:       make(map[string]*domain.Card),
		Attachments: make(map[string]*domain.Attachment),
		Relations:   make(map[string]*domain.CardRelation),
	}
}

// Clone performs an explicit deep copy of State with zero shared mutable pointers or slices.
func (s *State) Clone() *State {
	if s == nil {
		return NewState()
	}

	version := s.Version
	if version == 0 {
		version = CurrentSchemaVersion
	}

	cp := &State{
		Version:     version,
		Users:       make(map[string]*domain.User, len(s.Users)),
		Sessions:    make(map[string]*domain.Session, len(s.Sessions)),
		Boards:      make(map[string]*domain.Board, len(s.Boards)),
		Columns:     make(map[string]*domain.Column, len(s.Columns)),
		Cards:       make(map[string]*domain.Card, len(s.Cards)),
		Attachments: make(map[string]*domain.Attachment, len(s.Attachments)),
		Relations:   make(map[string]*domain.CardRelation, len(s.Relations)),
	}

	for k, v := range s.Users {
		if v == nil {
			continue
		}
		item := *v
		cp.Users[k] = &item
	}
	for k, v := range s.Sessions {
		if v == nil {
			continue
		}
		item := *v
		cp.Sessions[k] = &item
	}
	for k, v := range s.Boards {
		if v == nil {
			continue
		}
		item := *v
		cp.Boards[k] = &item
	}
	for k, v := range s.Columns {
		if v == nil {
			continue
		}
		item := *v
		cp.Columns[k] = &item
	}
	for k, v := range s.Cards {
		if v == nil {
			continue
		}
		cp.Cards[k] = cloneCard(v)
	}
	for k, v := range s.Attachments {
		if v == nil {
			continue
		}
		item := *v
		cp.Attachments[k] = &item
	}
	for k, v := range s.Relations {
		if v == nil {
			continue
		}
		item := *v
		cp.Relations[k] = &item
	}

	return cp
}

func cloneCard(c *domain.Card) *domain.Card {
	cp := *c
	cp.Emojis = slices.Clone(c.Emojis)
	cp.Links = slices.Clone(c.Links)
	cp.Attachments = slices.Clone(c.Attachments)
	cp.Tasks = cloneTaskNodes(c.Tasks)
	return &cp
}

func cloneTaskNodes(nodes []*domain.TaskNode) []*domain.TaskNode {
	if nodes == nil {
		return nil
	}
	out := make([]*domain.TaskNode, 0, len(nodes))
	for _, n := range nodes {
		if n == nil {
			continue
		}
		cp := *n
		if n.ParentID != nil {
			pid := *n.ParentID
			cp.ParentID = &pid
		}
		cp.Children = cloneTaskNodes(n.Children)
		out = append(out, &cp)
	}
	return out
}
