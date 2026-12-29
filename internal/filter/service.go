package filter

import (
	"net/url"
	"slices"
	"strings"

	"trello-rustico/internal/domain"
)

// Criteria holds combinable AND filter parameters for querying board cards.
type Criteria struct {
	Query        string
	Colors       []domain.CardColor
	ColumnID     string
	Emoji        string
	HasImages    *bool
	HasLinks     *bool
	HasTasks     *bool
	TaskStatus   string // "pending" | "completed" | "has_tasks" | "no_tasks"
	HasRelations *bool
	RelationType domain.RelationType
	RelatedTo    string
}

// IsEmpty reports whether no filter criteria are active.
func (c Criteria) IsEmpty() bool {
	return c.Query == "" &&
		len(c.Colors) == 0 &&
		c.ColumnID == "" &&
		c.Emoji == "" &&
		c.HasImages == nil &&
		c.HasLinks == nil &&
		c.HasTasks == nil &&
		c.TaskStatus == "" &&
		c.HasRelations == nil &&
		c.RelationType == "" &&
		c.RelatedTo == ""
}

// Parse parses and validates filter query parameters from an HTTP URL query.
func Parse(values url.Values) (Criteria, error) {
	var c Criteria
	if values == nil {
		return c, nil
	}

	c.Query = strings.TrimSpace(values.Get("q"))
	c.ColumnID = strings.TrimSpace(values.Get("column_id"))
	c.Emoji = strings.TrimSpace(values.Get("emoji"))
	c.RelatedTo = strings.TrimSpace(values.Get("related_to"))

	if rawColor := strings.TrimSpace(values.Get("color")); rawColor != "" {
		parts := strings.Split(rawColor, ",")
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			col, err := domain.ValidateCardColor(p)
			if err != nil {
				return Criteria{}, err
			}
			c.Colors = append(c.Colors, col)
		}
	}

	var err error
	if c.HasImages, err = parseOptionalBool(values, "has_images"); err != nil {
		return Criteria{}, err
	}
	if c.HasLinks, err = parseOptionalBool(values, "has_links"); err != nil {
		return Criteria{}, err
	}
	if c.HasTasks, err = parseOptionalBool(values, "has_tasks"); err != nil {
		return Criteria{}, err
	}
	if c.HasRelations, err = parseOptionalBool(values, "has_relations"); err != nil {
		return Criteria{}, err
	}

	if ts := strings.ToLower(strings.TrimSpace(values.Get("task_status"))); ts != "" {
		switch ts {
		case "pending", "completed", "has_tasks", "no_tasks":
			c.TaskStatus = ts
		default:
			return Criteria{}, domain.ErrValidation("Estado de tareas inválido", map[string]string{"task_status": "invalid_value"})
		}
	}

	if rt := strings.TrimSpace(values.Get("relation_type")); rt != "" {
		validated, err := domain.ValidateRelationType(rt)
		if err != nil {
			return Criteria{}, domain.ErrValidation("Tipo de relación inválido", map[string]string{"relation_type": "invalid_relation_type"})
		}
		c.RelationType = validated
	}

	return c, nil
}

// Apply filters cards using AND-combination across all active criteria.
func Apply(cards []domain.Card, relations []domain.CardRelation, c Criteria) []domain.Card {
	if c.IsEmpty() {
		out := make([]domain.Card, len(cards))
		copy(out, cards)
		return out
	}

	relByCard := make(map[string][]domain.CardRelation)
	for _, rel := range relations {
		relByCard[rel.SourceCardID] = append(relByCard[rel.SourceCardID], rel)
		relByCard[rel.TargetCardID] = append(relByCard[rel.TargetCardID], rel)
	}

	queryLower := strings.ToLower(c.Query)
	out := make([]domain.Card, 0, len(cards))
	for _, card := range cards {
		if matches(card, relByCard[card.ID], c, queryLower) {
			out = append(out, card)
		}
	}
	return out
}

func matches(card domain.Card, cardRels []domain.CardRelation, c Criteria, queryLower string) bool {
	if c.ColumnID != "" && card.ColumnID != c.ColumnID {
		return false
	}

	if len(c.Colors) > 0 {
		cardColor := card.Color
		if cardColor == "" {
			cardColor = domain.ColorNone
		}
		if !slices.Contains(c.Colors, cardColor) {
			return false
		}
	}

	if c.Emoji != "" && !cardHasEmoji(card, c.Emoji) {
		return false
	}

	if c.HasImages != nil {
		has := len(card.Attachments) > 0
		if has != *c.HasImages {
			return false
		}
	}

	if c.HasLinks != nil {
		has := len(card.Links) > 0
		if has != *c.HasLinks {
			return false
		}
	}

	summary := domain.ComputeTaskSummary(card.Tasks)
	if c.HasTasks != nil {
		has := summary.Total > 0
		if has != *c.HasTasks {
			return false
		}
	}

	switch c.TaskStatus {
	case "pending":
		if summary.Total == 0 || summary.Completed >= summary.Total {
			return false
		}
	case "completed":
		if summary.Total == 0 || summary.Completed != summary.Total {
			return false
		}
	case "has_tasks":
		if summary.Total == 0 {
			return false
		}
	case "no_tasks":
		if summary.Total > 0 {
			return false
		}
	}

	if c.HasRelations != nil {
		has := len(cardRels) > 0
		if has != *c.HasRelations {
			return false
		}
	}

	if c.RelationType != "" {
		found := false
		for _, r := range cardRels {
			if r.Type == c.RelationType {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}

	if c.RelatedTo != "" {
		found := false
		for _, r := range cardRels {
			if (r.SourceCardID == card.ID && r.TargetCardID == c.RelatedTo) ||
				(r.TargetCardID == card.ID && r.SourceCardID == c.RelatedTo) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}

	if queryLower != "" && !cardMatchesQuery(card, queryLower) {
		return false
	}

	return true
}

func cardHasEmoji(card domain.Card, emoji string) bool {
	if card.Emoji == emoji {
		return true
	}
	if slices.Contains(card.Emojis, emoji) {
		return true
	}
	if strings.Contains(card.Title, emoji) || strings.Contains(card.Description, emoji) {
		return true
	}
	return false
}

func cardMatchesQuery(card domain.Card, q string) bool {
	if strings.Contains(strings.ToLower(card.Title), q) ||
		strings.Contains(strings.ToLower(card.Description), q) ||
		strings.Contains(strings.ToLower(card.Emoji), q) {
		return true
	}
	for _, e := range card.Emojis {
		if strings.Contains(strings.ToLower(e), q) {
			return true
		}
	}
	for _, l := range card.Links {
		if strings.Contains(strings.ToLower(l.Title), q) || strings.Contains(strings.ToLower(l.URL), q) {
			return true
		}
	}
	for _, a := range card.Attachments {
		if strings.Contains(strings.ToLower(a.Filename), q) {
			return true
		}
	}
	return tasksMatchQuery(card.Tasks, q)
}

func tasksMatchQuery(nodes []*domain.TaskNode, q string) bool {
	for _, n := range nodes {
		if n == nil {
			continue
		}
		if strings.Contains(strings.ToLower(n.Title), q) {
			return true
		}
		if tasksMatchQuery(n.Children, q) {
			return true
		}
	}
	return false
}

func parseOptionalBool(values url.Values, key string) (*bool, error) {
	raw := strings.ToLower(strings.TrimSpace(values.Get(key)))
	if raw == "" {
		return nil, nil
	}
	switch raw {
	case "true", "1":
		v := true
		return &v, nil
	case "false", "0":
		v := false
		return &v, nil
	default:
		return nil, domain.ErrValidation("Parámetro booleano inválido", map[string]string{key: "invalid_boolean"})
	}
}
