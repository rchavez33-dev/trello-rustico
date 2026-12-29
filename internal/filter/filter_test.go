package filter_test

import (
	"net/url"
	"testing"

	"trello-rustico/internal/domain"
	"trello-rustico/internal/filter"
)

func TestFilterParseAndApply(t *testing.T) {
	cards := []domain.Card{
		{
			ID:          "crd_1",
			ColumnID:    "col_1",
			Title:       "Backend Go API",
			Description: "Implementar endpoints REST",
			Color:       domain.ColorNavy,
			Emoji:       "🚀",
			Links:       []domain.CardLink{{ID: "lnk_1", Title: "Docs", URL: "https://go.dev"}},
			Attachments: []domain.Attachment{{ID: "att_1", Filename: "arch.png"}},
			Tasks: []*domain.TaskNode{
				{ID: "t1", Title: "Subtarea 1", Completed: true},
				{ID: "t2", Title: "Subtarea 2", Completed: false},
			},
		},
		{
			ID:       "crd_2",
			ColumnID: "col_2",
			Title:    "UI Minimalista",
			Color:    domain.ColorSage,
			Emoji:    "🎨",
			Tasks: []*domain.TaskNode{
				{ID: "t3", Title: "CSS Tokens", Completed: true},
			},
		},
	}
	rels := []domain.CardRelation{
		{ID: "rel_1", SourceCardID: "crd_1", TargetCardID: "crd_2", Type: domain.RelationBlocks},
	}

	q := url.Values{
		"q":             {"Subtarea 2"},
		"color":         {"navy,steel"},
		"has_images":    {"true"},
		"has_links":     {"true"},
		"task_status":   {"pending"},
		"relation_type": {"blocks"},
		"related_to":    {"crd_2"},
	}
	criteria, err := filter.Parse(q)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got := filter.Apply(cards, rels, criteria)
	if len(got) != 1 || got[0].ID != "crd_1" {
		t.Fatalf("expected only crd_1, got %+v", got)
	}

	// Completed task_status matches only crd_2
	c2, err := filter.Parse(url.Values{"task_status": {"completed"}})
	if err != nil {
		t.Fatalf("Parse completed: %v", err)
	}
	got2 := filter.Apply(cards, rels, c2)
	if len(got2) != 1 || got2[0].ID != "crd_2" {
		t.Fatalf("expected only crd_2, got %+v", got2)
	}

	// Invalid filter returns 422
	if _, err := filter.Parse(url.Values{"color": {"neon_pink"}}); err == nil {
		t.Fatalf("expected invalid color to fail")
	}
}
