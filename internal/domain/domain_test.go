package domain

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCardColor_Validation(t *testing.T) {
	if len(ValidCardColors) != 8 {
		t.Fatalf("len(ValidCardColors) = %d, want 8", len(ValidCardColors))
	}
	for _, c := range ValidCardColors {
		if !c.IsValid() {
			t.Errorf("expected %q to be valid", c)
		}
	}
	for _, bad := range []CardColor{"", "red", "#ffffff", "NAVY", "rgb(0,0,0)"} {
		if bad.IsValid() {
			t.Errorf("expected %q to be invalid", bad)
		}
	}
}

func TestRelationType_Methods(t *testing.T) {
	if len(ValidRelationTypes) != 5 {
		t.Fatalf("len(ValidRelationTypes) = %d, want 5", len(ValidRelationTypes))
	}
	cases := []struct {
		rt          RelationType
		inverse     string
		cycleCheck  bool
	}{
		{RelationRelatesTo, "relates_to", false},
		{RelationBlocks, "blocked_by", true},
		{RelationDependsOn, "required_by", true},
		{RelationDuplicates, "duplicated_by", false},
		{RelationParentOf, "child_of", true},
	}
	for _, tc := range cases {
		if !tc.rt.IsValid() {
			t.Errorf("expected %q valid", tc.rt)
		}
		if got := tc.rt.InverseDisplayType(); got != tc.inverse {
			t.Errorf("%q.InverseDisplayType() = %q, want %q", tc.rt, got, tc.inverse)
		}
		if got := tc.rt.DisplayType("outgoing"); got != string(tc.rt) {
			t.Errorf("%q.DisplayType(outgoing) = %q, want %q", tc.rt, got, string(tc.rt))
		}
		if got := tc.rt.DisplayType("incoming"); got != tc.inverse {
			t.Errorf("%q.DisplayType(incoming) = %q, want %q", tc.rt, got, tc.inverse)
		}
		if got := tc.rt.IsDirectedCycleChecked(); got != tc.cycleCheck {
			t.Errorf("%q.IsDirectedCycleChecked() = %v, want %v", tc.rt, got, tc.cycleCheck)
		}
	}
	if RelationType("unknown").IsValid() {
		t.Errorf("expected unknown relation type to be invalid")
	}
}

func TestJSONLeakageRegression(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC)

	userBytes, err := json.Marshal(User{
		ID:           "usr_1",
		Email:        "alice@example.com",
		Name:         "Alice",
		PasswordHash: "pbkdf2_sha256$210000$SUPERSECRET_SALT$SUPERSECRET_HASH",
		CreatedAt:    now,
	})
	if err != nil {
		t.Fatalf("marshal user: %v", err)
	}
	if strings.Contains(string(userBytes), "SUPERSECRET") || strings.Contains(string(userBytes), "password_hash") {
		t.Fatalf("User JSON leaked PasswordHash: %s", string(userBytes))
	}

	sessBytes, err := json.Marshal(Session{
		TokenHash:      "deadbeef_secret_token_hash",
		UserID:         "usr_1",
		CreatedAt:      now,
		LastActivityAt: now,
	})
	if err != nil {
		t.Fatalf("marshal session: %v", err)
	}
	if strings.Contains(string(sessBytes), "deadbeef_secret_token_hash") || strings.Contains(string(sessBytes), "token_hash") {
		t.Fatalf("Session JSON leaked TokenHash: %s", string(sessBytes))
	}

	attBytes, err := json.Marshal(Attachment{
		ID:          "att_1",
		BoardID:     "brd_1",
		CardID:      "crd_1",
		UserID:      "usr_1",
		Filename:    "photo.png",
		MimeType:    "image/png",
		SizeBytes:   1234,
		StorageName: "internal_uuid_secret_name.png",
		URL:         "/api/attachments/att_1",
		CreatedAt:   now,
	})
	if err != nil {
		t.Fatalf("marshal attachment: %v", err)
	}
	if strings.Contains(string(attBytes), "internal_uuid_secret_name") || strings.Contains(string(attBytes), "storage_name") {
		t.Fatalf("Attachment JSON leaked StorageName: %s", string(attBytes))
	}
}

func TestNewSessionInfo(t *testing.T) {
	loc := time.FixedZone("UTC-5", -5*3600)
	t0 := time.Date(2026, 12, 24, 19, 20, 0, 0, loc) // 2026-12-25T00:20:00Z

	info := NewSessionInfo(t0, t0, 300, 60)
	if info.ServerNow.Location() != time.UTC || info.LastActivityAt.Location() != time.UTC {
		t.Errorf("expected UTC timestamps, got %v / %v", info.ServerNow.Location(), info.LastActivityAt.Location())
	}
	if info.RemainingSeconds != 360 {
		t.Errorf("RemainingSeconds = %d, want 360", info.RemainingSeconds)
	}
	if !info.WarnAt.Equal(t0.UTC().Add(300 * time.Second)) {
		t.Errorf("WarnAt = %v, want %v", info.WarnAt, t0.UTC().Add(300*time.Second))
	}
	if !info.ExpiresAt.Equal(t0.UTC().Add(360 * time.Second)) {
		t.Errorf("ExpiresAt = %v, want %v", info.ExpiresAt, t0.UTC().Add(360*time.Second))
	}
	if info.IdleWarningSeconds != 300 || info.IdleGraceSeconds != 60 {
		t.Errorf("idle seconds = (%d,%d), want (300,60)", info.IdleWarningSeconds, info.IdleGraceSeconds)
	}

	// Fractional remaining second rounds up via Ceil
	nearExpiry := NewSessionInfo(t0.Add(359*time.Second+500*time.Millisecond), t0, 300, 60)
	if nearExpiry.RemainingSeconds != 1 {
		t.Errorf("nearExpiry.RemainingSeconds = %d, want 1", nearExpiry.RemainingSeconds)
	}

	// Past expiration clamps to 0
	expired := NewSessionInfo(t0.Add(400*time.Second), t0, 300, 60)
	if expired.RemainingSeconds != 0 {
		t.Errorf("expired.RemainingSeconds = %d, want 0", expired.RemainingSeconds)
	}
}

func TestComputeTaskSummaryAndCardNormalize(t *testing.T) {
	if got := ComputeTaskSummary(nil); got != (TaskSummary{Total: 0, Completed: 0, Percent: 0}) {
		t.Errorf("empty ComputeTaskSummary = %+v", got)
	}

	p1 := "tsk_1"
	p2 := "tsk_2"
	nodes := []*TaskNode{
		{
			ID:        "tsk_1",
			Completed: true,
			Children: []*TaskNode{
				{ID: "tsk_2", ParentID: &p1, Completed: false, Children: []*TaskNode{
					{ID: "tsk_3", ParentID: &p2, Completed: true},
				}},
			},
		},
	}
	summary := ComputeTaskSummary(nodes)
	if summary.Total != 3 || summary.Completed != 2 || summary.Percent != 67 {
		t.Errorf("ComputeTaskSummary = %+v, want {3, 2, 67}", summary)
	}

	card := &Card{ID: "crd_1", Tasks: nodes}
	card.Normalize(4)
	if card.Color != ColorNone {
		t.Errorf("Color = %q, want %q", card.Color, ColorNone)
	}
	if card.Emojis == nil || card.Links == nil || card.Attachments == nil || card.Tasks == nil {
		t.Errorf("expected all card slices to be non-nil after Normalize")
	}
	if card.Tasks[0].Children[0].Children[0].Children == nil {
		t.Errorf("expected deep TaskNode.Children to be non-nil after Normalize")
	}
	if card.TaskSummary != summary || card.AttachmentCount != 0 || card.RelationCount != 4 {
		t.Errorf("unexpected card summary fields: %+v", card)
	}
}

func TestAppErrorConstructors(t *testing.T) {
	cause := errors.New("disk full")
	cases := []struct {
		name   string
		err    *AppError
		status int
		code   string
	}{
		{"InvalidJSON", ErrInvalidJSON(""), 400, CodeInvalidJSON},
		{"BadRequest", ErrBadRequest("", map[string]string{"x": "bad"}), 400, CodeBadRequest},
		{"Unauthorized", ErrUnauthorized(""), 401, CodeUnauthorized},
		{"InvalidCredentials", ErrInvalidCredentials(), 401, CodeInvalidCredentials},
		{"SessionExpired", ErrSessionExpired(), 401, CodeSessionExpired},
		{"Forbidden", ErrForbidden(""), 403, CodeForbidden},
		{"NotFound", ErrNotFound(""), 404, CodeNotFound},
		{"EmailAlreadyExists", ErrEmailAlreadyExists(), 409, CodeEmailAlreadyExists},
		{"DuplicateRelation", ErrDuplicateRelation(), 409, CodeDuplicateRelation},
		{"PayloadTooLarge", ErrPayloadTooLarge(""), 413, CodePayloadTooLarge},
		{"UnsupportedImageType", ErrUnsupportedImageType(""), 415, CodeUnsupportedImageType},
		{"Validation", ErrValidation("", map[string]string{"title": "required"}), 422, CodeValidationError},
		{"InvalidURL", ErrInvalidURL("", nil), 422, CodeInvalidURL},
		{"RelationCycle", ErrRelationCycle(""), 422, CodeRelationCycle},
		{"TaskCycle", ErrTaskCycle(""), 422, CodeTaskCycle},
		{"RateLimited", ErrRateLimited(""), 429, CodeRateLimited},
		{"Internal", ErrInternal(cause), 500, CodeInternalError},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err.Status != tc.status || tc.err.Code != tc.code {
				t.Errorf("got (%d, %q), want (%d, %q)", tc.err.Status, tc.err.Code, tc.status, tc.code)
			}
			if tc.err.Message == "" {
				t.Errorf("expected non-empty default message")
			}
			extracted, ok := AsAppError(tc.err)
			if !ok || extracted.Code != tc.code {
				t.Errorf("AsAppError failed for %s", tc.name)
			}
		})
	}

	internalErr := ErrInternal(cause)
	if !errors.Is(internalErr, cause) {
		t.Errorf("expected Unwrap to match cause")
	}
	withDetail := ErrValidation("err", nil).WithDetail("f", "r").WithCause(cause)
	if withDetail.Details["f"] != "r" || !errors.Is(withDetail, cause) {
		t.Errorf("WithDetail/WithCause did not apply properly")
	}
}

func TestValidators(t *testing.T) {
	t.Run("Email", func(t *testing.T) {
		valid := map[string]string{
			"User@Example.COM":       "user@example.com",
			"  a.b+tag@sub.dom.org ": "a.b+tag@sub.dom.org",
			"examine@example.com":    "examine@example.com",
		}
		for in, want := range valid {
			got, err := NormalizeAndValidateEmail(in)
			if err != nil || got != want {
				t.Errorf("NormalizeAndValidateEmail(%q) = (%q, %v), want (%q, nil)", in, got, err, want)
			}
		}

		invalid := []string{
			"",
			"examine",
			"user@localhost",
			"user@.com",
			".user@example.com",
			"user.@example.com",
			"us..er@example.com",
			"user@-bad.com",
			"user@bad-.com",
			"user@domain.c",
			"user@domain.12",
			"user name@example.com",
			"user\n@example.com",
			"a@b.com\n",
			"a@b.com\r\n",
			"\ta@b.com",
			"\va@b.com",
			"a@b.com\f",
			"a@b@c.com",
			strings.Repeat("a", 65) + "@example.com",
		}
		for _, in := range invalid {
			if _, err := NormalizeAndValidateEmail(in); err == nil {
				t.Errorf("expected email %q to be invalid", in)
			}
		}
	})

	t.Run("Name", func(t *testing.T) {
		got, err := ValidateName("  Alice Smith  ")
		if err != nil || got != "Alice Smith" {
			t.Errorf("ValidateName valid = (%q, %v), want (Alice Smith, nil)", got, err)
		}
		got, err = ValidateName("   ")
		if err != nil || got != "" {
			t.Errorf("ValidateName spaces = (%q, %v), want (\"\", nil)", got, err)
		}
		for _, bad := range []string{"Alice\n", "Alice\r\n", "\tAlice", "Al\x00ice", "\n"} {
			if _, err := ValidateName(bad); err == nil {
				t.Errorf("expected ValidateName(%q) to fail", bad)
			}
		}
	})

	t.Run("Password", func(t *testing.T) {
		if err := ValidatePassword("123456"); err != nil {
			t.Errorf("unexpected error for 6-char password: %v", err)
		}
		if err := ValidatePassword("      "); err != nil {
			t.Errorf("password should not be trimmed: %v", err)
		}
		if err := ValidatePassword("12345"); err == nil {
			t.Errorf("expected 5-char password to fail")
		}
		if err := ValidatePassword(strings.Repeat("x", 257)); err == nil {
			t.Errorf("expected 257-char password to fail")
		}
	})

	t.Run("TitleAndDescription", func(t *testing.T) {
		got, err := ValidateTitle("  Hola 🌍  ", "")
		if err != nil || got != "Hola 🌍" {
			t.Errorf("ValidateTitle valid failed: (%q, %v)", got, err)
		}
		if _, err := ValidateTitle("   ", "title"); err == nil {
			t.Errorf("expected blank title error")
		}
		if _, err := ValidateTitle(strings.Repeat("á", 201), "title"); err == nil {
			t.Errorf("expected 201-rune title error")
		}
		if _, err := ValidateTitle("bad\x00title", "title"); err == nil {
			t.Errorf("expected NUL title error")
		}
		desc, err := ValidateDescription("  line1\nline2  ")
		if err != nil || desc != "  line1\nline2  " {
			t.Errorf("ValidateDescription should preserve whitespace")
		}
		if _, err := ValidateDescription(strings.Repeat("a", MaxDescriptionLength+1)); err == nil {
			t.Errorf("expected >50000 rune description error")
		}
	})

	t.Run("LinkURL", func(t *testing.T) {
		validURLs := []string{
			"https://go.dev/doc/",
			"http://example.com:8080/path?q=1#frag",
			"HTTPS://EXAMPLE.COM/UPPER",
			"mailto:team@example.com",
		}
		for _, u := range validURLs {
			if _, err := ValidateLinkURL(u); err != nil {
				t.Errorf("ValidateLinkURL(%q) unexpected error: %v", u, err)
			}
		}

		invalidURLs := []string{
			"",
			"javascript:alert(1)",
			"JAVASCRIPT:alert(1)",
			"java\nscript:alert(1)",
			"java\tscript:alert(1)",
			"data:text/html,<script>alert(1)</script>",
			"vbscript:msgbox(1)",
			"file:///etc/passwd",
			"ftp://example.com/file",
			"http:///missing-host",
			"https://",
			"mailto:",
			"mailto:notanemail",
			"mailto:a b@c.com",
			"mailto:a@b@c",
			"mailto:@domain.com",
			"mailto:user@",
			"mailto: team@example.com",
			"https://example.com\n",
			"https://example.com\r\n",
			"\thttps://example.com",
			"https://example.com/" + strings.Repeat("a", MaxLinkURLLength),
		}
		for _, u := range invalidURLs {
			_, err := ValidateLinkURL(u)
			if err == nil {
				t.Errorf("expected invalid URL %q to fail", u)
				continue
			}
			appErr, ok := AsAppError(err)
			if !ok || appErr.Status != 422 || appErr.Code != CodeInvalidURL {
				t.Errorf("URL %q error = %v, want 422 INVALID_URL", u, err)
			}
		}
	})

	t.Run("CardColorAndRelationType", func(t *testing.T) {
		c, err := ValidateCardColor("")
		if err != nil || c != ColorNone {
			t.Errorf("empty color = (%q, %v), want (none, nil)", c, err)
		}
		c, err = ValidateCardColor("  NAVY ")
		if err != nil || c != ColorNavy {
			t.Errorf("navy color = (%q, %v)", c, err)
		}
		if _, err := ValidateCardColor("pink"); err == nil {
			t.Errorf("expected invalid color error")
		}

		rt, err := ValidateRelationType(" BLOCKS ")
		if err != nil || rt != RelationBlocks {
			t.Errorf("relation type = (%q, %v)", rt, err)
		}
		if _, err := ValidateRelationType("invalid_rel"); err == nil {
			t.Errorf("expected invalid relation type error")
		}
	})

	t.Run("Emojis", func(t *testing.T) {
		// ZWJ family emoji sequence
		zwj := "👨‍👩‍👧‍👦"
		got, err := ValidateEmoji(" " + zwj + " ")
		if err != nil || got != zwj {
			t.Errorf("ZWJ emoji failed: (%q, %v)", got, err)
		}
		if _, err := ValidateEmoji("a\nb"); err == nil {
			t.Errorf("expected control char emoji error")
		}
		for _, bad := range []string{"🔥\n", "\n", "\r\n", "\t🔥"} {
			if _, err := ValidateEmoji(bad); err == nil {
				t.Errorf("expected ValidateEmoji(%q) to fail", bad)
			}
			if _, err := ValidateEmojis([]string{bad}); err == nil {
				t.Errorf("expected ValidateEmojis(%q) to fail", bad)
			}
		}

		list, err := ValidateEmojis([]string{"🚀", " ", "🚀", "✅"})
		if err != nil || len(list) != 2 || list[0] != "🚀" || list[1] != "✅" {
			t.Errorf("ValidateEmojis dedup = (%v, %v)", list, err)
		}

		tooMany := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}
		if _, err := ValidateEmojis(tooMany); err == nil {
			t.Errorf("expected >10 emojis error")
		}
	})
}

func TestIDGeneration(t *testing.T) {
	seen := make(map[string]struct{}, 1000)
	for range 1000 {
		id := NewCardID()
		if !strings.HasPrefix(id, PrefixCard+"_") {
			t.Fatalf("unexpected prefix: %q", id)
		}
		if len(id) != len(PrefixCard)+1+24 {
			t.Fatalf("unexpected length for %q", id)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate ID generated: %q", id)
		}
		seen[id] = struct{}{}
	}
}
