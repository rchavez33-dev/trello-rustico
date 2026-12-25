package domain

import (
	"math"
	"time"
)

// CardColor represents an allowlisted sober card accent preset.
type CardColor string

const (
	ColorNone     CardColor = "none"
	ColorNavy     CardColor = "navy"
	ColorSteel    CardColor = "steel"
	ColorSlate    CardColor = "slate"
	ColorSage     CardColor = "sage"
	ColorAmber    CardColor = "amber"
	ColorBurgundy CardColor = "burgundy"
	ColorPlum     CardColor = "plum"
)

// ValidCardColors lists all allowlisted card color presets.
var ValidCardColors = []CardColor{
	ColorNone,
	ColorNavy,
	ColorSteel,
	ColorSlate,
	ColorSage,
	ColorAmber,
	ColorBurgundy,
	ColorPlum,
}

// IsValid reports whether c is an allowlisted card color preset.
func (c CardColor) IsValid() bool {
	switch c {
	case ColorNone, ColorNavy, ColorSteel, ColorSlate,
		ColorSage, ColorAmber, ColorBurgundy, ColorPlum:
		return true
	default:
		return false
	}
}

// RelationType represents an allowlisted typed relationship between two cards.
type RelationType string

const (
	RelationRelatesTo  RelationType = "relates_to"
	RelationBlocks     RelationType = "blocks"
	RelationDependsOn  RelationType = "depends_on"
	RelationDuplicates RelationType = "duplicates"
	RelationParentOf   RelationType = "parent_of"
)

// ValidRelationTypes lists all allowlisted card relation types.
var ValidRelationTypes = []RelationType{
	RelationRelatesTo,
	RelationBlocks,
	RelationDependsOn,
	RelationDuplicates,
	RelationParentOf,
}

// IsValid reports whether r is an allowlisted relation type.
func (r RelationType) IsValid() bool {
	switch r {
	case RelationRelatesTo, RelationBlocks, RelationDependsOn,
		RelationDuplicates, RelationParentOf:
		return true
	default:
		return false
	}
}

// InverseDisplayType returns the incoming projection label for r.
func (r RelationType) InverseDisplayType() string {
	switch r {
	case RelationBlocks:
		return "blocked_by"
	case RelationDependsOn:
		return "required_by"
	case RelationParentOf:
		return "child_of"
	case RelationDuplicates:
		return "duplicated_by"
	case RelationRelatesTo:
		return "relates_to"
	default:
		return string(r)
	}
}

// DisplayType returns the display label for r given direction ("outgoing" or "incoming").
func (r RelationType) DisplayType(direction string) string {
	if direction == "incoming" {
		return r.InverseDisplayType()
	}
	return string(r)
}

// IsDirectedCycleChecked reports whether directed cycles are forbidden for r.
func (r RelationType) IsDirectedCycleChecked() bool {
	switch r {
	case RelationBlocks, RelationDependsOn, RelationParentOf:
		return true
	default:
		return false
	}
}

// User represents an authenticated account holder.
type User struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	Name         string    `json:"name"`
	PasswordHash string    `json:"-"` // NEVER exposed in HTTP JSON
	CreatedAt    time.Time `json:"created_at"`
}

// Session represents an active server-side authentication session keyed by SHA-256(token).
type Session struct {
	TokenHash      string    `json:"-"` // NEVER exposed in HTTP JSON
	UserID         string    `json:"user_id"`
	CreatedAt      time.Time `json:"created_at"`
	LastActivityAt time.Time `json:"last_activity_at"`
}

// SessionInfo carries authoritative server-side idle/countdown metadata for clients.
type SessionInfo struct {
	ServerNow          time.Time `json:"server_now"`
	LastActivityAt     time.Time `json:"last_activity_at"`
	WarnAt             time.Time `json:"warn_at"`
	ExpiresAt          time.Time `json:"expires_at"`
	IdleWarningSeconds int       `json:"idle_warning_seconds"`
	IdleGraceSeconds   int       `json:"idle_grace_seconds"`
	RemainingSeconds   int       `json:"remaining_seconds"`
}

// NewSessionInfo computes deterministic UTC SessionInfo from timestamps and idle durations.
func NewSessionInfo(now, lastActivity time.Time, idleWarningSec, idleGraceSec int) SessionInfo {
	nowUTC := now.UTC()
	lastUTC := lastActivity.UTC()
	warnAt := lastUTC.Add(time.Duration(idleWarningSec) * time.Second)
	expiresAt := warnAt.Add(time.Duration(idleGraceSec) * time.Second)

	remaining := 0
	if rem := expiresAt.Sub(nowUTC); rem > 0 {
		remaining = int(math.Ceil(rem.Seconds()))
	}

	return SessionInfo{
		ServerNow:          nowUTC,
		LastActivityAt:     lastUTC,
		WarnAt:             warnAt,
		ExpiresAt:          expiresAt,
		IdleWarningSeconds: idleWarningSec,
		IdleGraceSeconds:   idleGraceSec,
		RemainingSeconds:   remaining,
	}
}

// Board represents a user-owned Kanban board.
type Board struct {
	ID          string    `json:"id"`
	UserID      string    `json:"user_id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Column represents an ordered vertical list within a board.
type Column struct {
	ID        string    `json:"id"`
	BoardID   string    `json:"board_id"`
	Title     string    `json:"title"`
	Position  int       `json:"position"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CardLink represents a validated hyperlink attached to a card.
type CardLink struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}

// Attachment represents a validated image file attached to a card.
type Attachment struct {
	ID          string    `json:"id"`
	BoardID     string    `json:"board_id"`
	CardID      string    `json:"card_id"`
	UserID      string    `json:"user_id"`
	Filename    string    `json:"filename"`
	MimeType    string    `json:"mime_type"`
	SizeBytes   int64     `json:"size_bytes"`
	StorageName string    `json:"-"` // NEVER exposed in HTTP JSON
	URL         string    `json:"url,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// TaskNode represents a hierarchical task item within a card's task tree.
type TaskNode struct {
	ID        string      `json:"id"`
	CardID    string      `json:"card_id"`
	ParentID  *string     `json:"parent_id"`
	Title     string      `json:"title"`
	Completed bool        `json:"completed"`
	Position  int         `json:"position"`
	Children  []*TaskNode `json:"children"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

// TaskSummary holds recursive completion counts for a card's task tree.
type TaskSummary struct {
	Total     int `json:"total"`
	Completed int `json:"completed"`
	Percent   int `json:"percent"`
}

// ComputeTaskSummary recursively counts all tasks and completed tasks across nodes.
func ComputeTaskSummary(nodes []*TaskNode) TaskSummary {
	var total, completed int
	var walk func(items []*TaskNode)
	walk = func(items []*TaskNode) {
		for _, n := range items {
			if n == nil {
				continue
			}
			total++
			if n.Completed {
				completed++
			}
			if len(n.Children) > 0 {
				walk(n.Children)
			}
		}
	}
	walk(nodes)

	percent := 0
	if total > 0 {
		percent = int(math.Round(float64(completed) * 100 / float64(total)))
	}
	return TaskSummary{
		Total:     total,
		Completed: completed,
		Percent:   percent,
	}
}

// Card represents a Kanban work item inside a column.
type Card struct {
	ID                string       `json:"id"`
	BoardID           string       `json:"board_id"`
	ColumnID          string       `json:"column_id"`
	Title             string       `json:"title"`
	Description       string       `json:"description"`
	Position          int          `json:"position"`
	Color             CardColor    `json:"color"`
	Emoji             string       `json:"emoji"`
	Emojis            []string     `json:"emojis"`
	Links             []CardLink   `json:"links"`
	Attachments       []Attachment `json:"attachments"`
	CoverAttachmentID string       `json:"cover_attachment_id"`
	Tasks             []*TaskNode  `json:"tasks"`
	TaskSummary       TaskSummary  `json:"task_summary"`
	AttachmentCount   int          `json:"attachment_count"`
	RelationCount     int          `json:"relation_count"`
	CreatedAt         time.Time    `json:"created_at"`
	UpdatedAt         time.Time    `json:"updated_at"`
}

// Normalize ensures non-nil JSON slices, default color, and up-to-date summary counters.
func (c *Card) Normalize(relationCount int) {
	if c == nil {
		return
	}
	if c.Color == "" {
		c.Color = ColorNone
	}
	if c.Emojis == nil {
		c.Emojis = []string{}
	}
	if c.Links == nil {
		c.Links = []CardLink{}
	}
	if c.Attachments == nil {
		c.Attachments = []Attachment{}
	}
	if c.Tasks == nil {
		c.Tasks = []*TaskNode{}
	}
	normalizeTaskChildren(c.Tasks)
	c.TaskSummary = ComputeTaskSummary(c.Tasks)
	c.AttachmentCount = len(c.Attachments)
	c.RelationCount = relationCount
}

func normalizeTaskChildren(nodes []*TaskNode) {
	for _, n := range nodes {
		if n == nil {
			continue
		}
		if n.Children == nil {
			n.Children = []*TaskNode{}
		} else {
			normalizeTaskChildren(n.Children)
		}
	}
}

// CardRelation represents a directed typed relation between two cards in a board.
type CardRelation struct {
	ID           string       `json:"id"`
	BoardID      string       `json:"board_id"`
	SourceCardID string       `json:"source_card_id"`
	TargetCardID string       `json:"target_card_id"`
	Type         RelationType `json:"type"`
	CreatedAt    time.Time    `json:"created_at"`
}

// RelatedCardSummary is the lightweight card projection embedded in ProjectedRelation.
type RelatedCardSummary struct {
	ID       string    `json:"id"`
	BoardID  string    `json:"board_id"`
	ColumnID string    `json:"column_id"`
	Title    string    `json:"title"`
	Color    CardColor `json:"color"`
	Emoji    string    `json:"emoji"`
}

// ProjectedRelation represents a card relation projected from a specific card's perspective.
type ProjectedRelation struct {
	ID           string             `json:"id"`
	BoardID      string             `json:"board_id"`
	SourceCardID string             `json:"source_card_id"`
	TargetCardID string             `json:"target_card_id"`
	Type         RelationType       `json:"type"`
	Direction    string             `json:"direction"`    // "outgoing" | "incoming"
	DisplayType  string             `json:"display_type"` // e.g., "blocks" | "blocked_by"
	RelatedCard  RelatedCardSummary `json:"related_card"`
	CreatedAt    time.Time          `json:"created_at"`
}
