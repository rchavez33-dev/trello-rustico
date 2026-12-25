package domain

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Domain field length and structural limits matching PROJECT.md §5.
const (
	MinPasswordLength    = 6
	MaxPasswordLength    = 256
	MinTitleLength       = 1
	MaxTitleLength       = 200
	MaxDescriptionLength = 50000
	MaxLinkURLLength     = 2048
	MaxEmojisPerCard     = 10
	MaxEmojiRuneLength   = 16
	MaxTaskDepth         = 10
	MaxJSONBodyBytes     = 1048576
	MaxUserNameLength    = 120
	MaxEmailLength       = 254
)

func hasASCIIControl(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 || b == 0x7f {
			return true
		}
	}
	return false
}

func hasWhitespace(s string) bool {
	for _, r := range s {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

// NormalizeAndValidateEmail trims ASCII spaces, lowercases, and strictly validates user@domain.tld format.
func NormalizeAndValidateEmail(raw string) (string, error) {
	if !utf8.ValidString(raw) || hasASCIIControl(raw) {
		return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
	}
	email := strings.ToLower(strings.Trim(raw, " "))
	if email == "" || len(email) > MaxEmailLength || hasWhitespace(email) {
		return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
	}

	at := strings.IndexByte(email, '@')
	if at <= 0 || at != strings.LastIndexByte(email, '@') {
		return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
	}

	local := email[:at]
	domainPart := email[at+1:]
	if len(local) < 1 || len(local) > 64 || len(domainPart) < 3 {
		return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
	}
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
	}
	for i := 0; i < len(local); i++ {
		b := local[i]
		if !isEmailLocalChar(b) {
			return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
		}
	}

	labels := strings.Split(domainPart, ".")
	if len(labels) < 2 {
		return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
	}
	for _, label := range labels {
		if len(label) < 1 || len(label) > 63 {
			return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
		}
		for i := 0; i < len(label); i++ {
			b := label[i]
			if !((b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-') {
				return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
			}
		}
	}

	tld := labels[len(labels)-1]
	if len(tld) < 2 {
		return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
	}
	for i := 0; i < len(tld); i++ {
		b := tld[i]
		if !(b >= 'a' && b <= 'z') {
			return "", ErrValidation("Correo electrónico inválido", map[string]string{"email": "invalid_format"})
		}
	}

	return email, nil
}

func isEmailLocalChar(b byte) bool {
	if (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') {
		return true
	}
	switch b {
	case '.', '_', '%', '+', '-', '!':
		return true
	default:
		return false
	}
}

// ValidatePassword validates password encoding and length bounds without trimming whitespace.
func ValidatePassword(password string) error {
	if !utf8.ValidString(password) {
		return ErrValidation("La contraseña contiene caracteres inválidos", map[string]string{"password": "invalid_utf8"})
	}
	n := utf8.RuneCountInString(password)
	if n < MinPasswordLength {
		return ErrValidation("La contraseña debe tener al menos 6 caracteres", map[string]string{"password": "min_length_6"})
	}
	if n > MaxPasswordLength {
		return ErrValidation("La contraseña excede el máximo de 256 caracteres", map[string]string{"password": "max_length_256"})
	}
	return nil
}

// ValidateName trims ASCII spaces and validates an optional user display name.
func ValidateName(raw string) (string, error) {
	if !utf8.ValidString(raw) || hasASCIIControl(raw) {
		return "", ErrValidation("Nombre inválido", map[string]string{"name": "invalid_characters"})
	}
	name := strings.Trim(raw, " ")
	if utf8.RuneCountInString(name) > MaxUserNameLength {
		return "", ErrValidation("El nombre excede el máximo de 120 caracteres", map[string]string{"name": "max_length_120"})
	}
	return name, nil
}

// ValidateTitle trims and validates a required title (1..200 runes).
func ValidateTitle(raw, field string) (string, error) {
	if field == "" {
		field = "title"
	}
	title := strings.TrimSpace(raw)
	if !utf8.ValidString(title) || strings.ContainsRune(title, '\x00') {
		return "", ErrValidation("El título contiene caracteres inválidos", map[string]string{field: "invalid_characters"})
	}
	n := utf8.RuneCountInString(title)
	if n < MinTitleLength {
		return "", ErrValidation("El título no puede estar vacío", map[string]string{field: "required"})
	}
	if n > MaxTitleLength {
		return "", ErrValidation("El título excede el máximo de 200 caracteres", map[string]string{field: "max_length_200"})
	}
	return title, nil
}

// ValidateDescription validates a markdown description while preserving whitespace/newlines.
func ValidateDescription(raw string) (string, error) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, '\x00') {
		return "", ErrValidation("La descripción contiene caracteres inválidos", map[string]string{"description": "invalid_characters"})
	}
	if utf8.RuneCountInString(raw) > MaxDescriptionLength {
		return "", ErrValidation("La descripción excede el máximo de 50000 caracteres", map[string]string{"description": "max_length_50000"})
	}
	return raw, nil
}

// ValidateLinkURL validates a card hyperlink, allowing only http://, https://, and mailto:.
func ValidateLinkURL(raw string) (string, error) {
	if !utf8.ValidString(raw) || hasASCIIControl(raw) {
		return "", ErrInvalidURL("La URL contiene caracteres de control no permitidos", map[string]string{"url": "invalid_characters"})
	}
	trimmed := strings.Trim(raw, " ")
	if trimmed == "" {
		return "", ErrInvalidURL("La URL no puede estar vacía", map[string]string{"url": "required"})
	}
	if len(trimmed) > MaxLinkURLLength {
		return "", ErrInvalidURL("La URL excede el máximo de 2048 caracteres", map[string]string{"url": "max_length_2048"})
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return "", ErrInvalidURL("La URL no tiene un formato válido", map[string]string{"url": "invalid_format"})
	}

	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https":
		if u.Host == "" || u.Hostname() == "" {
			return "", ErrInvalidURL("La URL debe incluir un host válido", map[string]string{"url": "missing_host"})
		}
		return trimmed, nil
	case "mailto":
		addr := u.Opaque
		if addr == "" || strings.ContainsAny(addr, " \t\r\n") || hasWhitespace(addr) || strings.Count(addr, "@") != 1 {
			return "", ErrInvalidURL("El enlace mailto debe incluir un correo válido", map[string]string{"url": "invalid_mailto"})
		}
		at := strings.IndexByte(addr, '@')
		if at <= 0 || at >= len(addr)-1 {
			return "", ErrInvalidURL("El enlace mailto debe incluir un correo válido", map[string]string{"url": "invalid_mailto"})
		}
		return trimmed, nil
	default:
		return "", ErrInvalidURL("Solo se permiten enlaces http://, https:// o mailto:", map[string]string{"url": "unsupported_scheme"})
	}
}

// ValidateCardColor trims, lowercases, and checks against the sober color allowlist.
func ValidateCardColor(raw string) (CardColor, error) {
	c := CardColor(strings.ToLower(strings.TrimSpace(raw)))
	if c == "" {
		return ColorNone, nil
	}
	if !c.IsValid() {
		return "", ErrValidation("Color de tarjeta no permitido", map[string]string{"color": "invalid_color"})
	}
	return c, nil
}

// ValidateEmoji validates a single optional UTF-8 emoji string (supports ZWJ sequences).
func ValidateEmoji(raw string) (string, error) {
	if !utf8.ValidString(raw) || hasASCIIControl(raw) {
		return "", ErrValidation("Emoji inválido", map[string]string{"emoji": "invalid_characters"})
	}
	e := strings.Trim(raw, " ")
	if e == "" {
		return "", nil
	}
	if utf8.RuneCountInString(e) > MaxEmojiRuneLength {
		return "", ErrValidation("El emoji excede la longitud máxima permitida", map[string]string{"emoji": "max_length_16"})
	}
	return e, nil
}

// ValidateEmojis trims, validates, deduplicates (preserving order), and enforces max 10 emojis.
func ValidateEmojis(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		e, err := ValidateEmoji(item)
		if err != nil {
			return nil, ErrValidation("Lista de emojis inválida", map[string]string{"emojis": "invalid_emoji"})
		}
		if e == "" {
			continue
		}
		if _, dup := seen[e]; dup {
			continue
		}
		seen[e] = struct{}{}
		out = append(out, e)
		if len(out) > MaxEmojisPerCard {
			return nil, ErrValidation("Una tarjeta puede tener como máximo 10 emojis", map[string]string{"emojis": "max_items_10"})
		}
	}
	return out, nil
}

// ValidateRelationType trims, lowercases, and validates an allowlisted relation type.
func ValidateRelationType(raw string) (RelationType, error) {
	rt := RelationType(strings.ToLower(strings.TrimSpace(raw)))
	if !rt.IsValid() {
		return "", ErrValidation("Tipo de relación no permitido", map[string]string{"type": "invalid_relation_type"})
	}
	return rt, nil
}
