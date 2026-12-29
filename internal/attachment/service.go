package attachment

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

const defaultMaxBytes int64 = 5 << 20 // 5 MiB

// Service handles validated image upload, retrieval, and deletion for cards.
type Service struct {
	store    store.Store
	files    store.FileStore
	maxBytes int64
	clock    func() time.Time
}

// NewService creates an attachment Service.
func NewService(st store.Store, files store.FileStore, maxBytes int64, clock func() time.Time) *Service {
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		store:    st,
		files:    files,
		maxBytes: maxBytes,
		clock:    clock,
	}
}

// DetectAndValidateImage verifies magic bytes and decodes image config, allowing ONLY PNG, JPEG, GIF, WEBP.
func DetectAndValidateImage(data []byte) (mimeType string, ext string, err error) {
	if len(data) < 12 {
		return "", "", domain.ErrUnsupportedImageType("")
	}

	// PNG magic bytes: 89 50 4E 47 0D 0A 1A 0A
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
		cfg, format, decErr := image.DecodeConfig(bytes.NewReader(data))
		if decErr != nil || format != "png" || cfg.Width <= 0 || cfg.Height <= 0 {
			return "", "", domain.ErrUnsupportedImageType("Archivo PNG inválido o corrupto")
		}
		return "image/png", ".png", nil
	}

	// JPEG magic bytes: FF D8 FF
	if bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		cfg, format, decErr := image.DecodeConfig(bytes.NewReader(data))
		if decErr != nil || format != "jpeg" || cfg.Width <= 0 || cfg.Height <= 0 {
			return "", "", domain.ErrUnsupportedImageType("Archivo JPEG inválido o corrupto")
		}
		return "image/jpeg", ".jpg", nil
	}

	// GIF magic bytes: GIF87a or GIF89a
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		cfg, format, decErr := image.DecodeConfig(bytes.NewReader(data))
		if decErr != nil || format != "gif" || cfg.Width <= 0 || cfg.Height <= 0 {
			return "", "", domain.ErrUnsupportedImageType("Archivo GIF inválido o corrupto")
		}
		return "image/gif", ".gif", nil
	}

	// WEBP container: RIFF <4-byte size> WEBP followed by VP8 / VP8L / VP8X chunk
	if len(data) >= 16 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		chunk := string(data[12:16])
		if chunk == "VP8 " || chunk == "VP8L" || chunk == "VP8X" {
			return "image/webp", ".webp", nil
		}
		return "", "", domain.ErrUnsupportedImageType("Archivo WEBP inválido o corrupto")
	}

	return "", "", domain.ErrUnsupportedImageType("")
}

// Upload validates, stores, and attaches an image file to an owned card.
func (s *Service) Upload(userID, cardID, originalFilename string, data []byte) (domain.Attachment, domain.Card, error) {
	if len(data) == 0 {
		return domain.Attachment{}, domain.Card{}, domain.ErrValidation("El archivo está vacío", map[string]string{"file": "required"})
	}
	if int64(len(data)) > s.maxBytes {
		return domain.Attachment{}, domain.Card{}, domain.ErrPayloadTooLarge("La imagen excede el tamaño máximo permitido")
	}

	mimeType, ext, err := DetectAndValidateImage(data)
	if err != nil {
		return domain.Attachment{}, domain.Card{}, err
	}

	// Pre-verify card ownership before writing to disk.
	var boardID string
	err = s.store.Read(func(st *store.State) error {
		c, b, ownErr := ownedCard(st, userID, cardID)
		if ownErr != nil {
			return ownErr
		}
		boardID = b.ID
		_ = c
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Attachment{}, domain.Card{}, err
		}
		return domain.Attachment{}, domain.Card{}, domain.ErrInternal(err)
	}

	attID := domain.NewAttachmentID()
	storageName := attID + ext
	displayName := sanitizeFilename(originalFilename, ext)

	if err := s.files.Save(storageName, data); err != nil {
		return domain.Attachment{}, domain.Card{}, domain.ErrInternal(err)
	}

	var created domain.Attachment
	var updatedCard domain.Card
	err = s.store.Update(func(st *store.State) error {
		c, b, ownErr := ownedCard(st, userID, cardID)
		if ownErr != nil {
			return ownErr
		}
		now := s.clock().UTC()
		att := domain.Attachment{
			ID:          attID,
			BoardID:     boardID,
			CardID:      c.ID,
			UserID:      userID,
			Filename:    displayName,
			MimeType:    mimeType,
			SizeBytes:   int64(len(data)),
			StorageName: storageName,
			URL:         "/api/attachments/" + attID,
			CreatedAt:   now,
		}
		attCopy := att
		st.Attachments[att.ID] = &attCopy
		c.Attachments = append(c.Attachments, att)
		c.UpdatedAt = now
		b.UpdatedAt = now

		created = att
		cp := *c
		cp.Normalize(countCardRelations(st, c.ID))
		updatedCard = cp
		return nil
	})
	if err != nil {
		_ = s.files.Delete(storageName)
		if _, ok := domain.AsAppError(err); ok {
			return domain.Attachment{}, domain.Card{}, err
		}
		return domain.Attachment{}, domain.Card{}, domain.ErrInternal(err)
	}

	return created, updatedCard, nil
}

// GetFile verifies ownership and returns the attachment metadata and binary image data.
func (s *Service) GetFile(userID, attachmentID string) (domain.Attachment, []byte, error) {
	var att domain.Attachment
	err := s.store.Read(func(st *store.State) error {
		a, ok := st.Attachments[attachmentID]
		if !ok || a == nil {
			return domain.ErrNotFound("Adjunto no encontrado")
		}
		b, ok := st.Boards[a.BoardID]
		if !ok || b == nil || b.UserID != userID {
			return domain.ErrNotFound("Adjunto no encontrado")
		}
		att = *a
		att.URL = "/api/attachments/" + att.ID
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Attachment{}, nil, err
		}
		return domain.Attachment{}, nil, domain.ErrInternal(err)
	}

	data, err := s.files.Read(att.StorageName)
	if err != nil {
		return domain.Attachment{}, nil, domain.ErrNotFound("Archivo adjunto no encontrado")
	}
	return att, data, nil
}

// Delete removes an attachment from an owned card and unlinks its file from disk.
func (s *Service) Delete(userID, cardID, attachmentID string) (domain.Card, error) {
	var storageName string
	var updatedCard domain.Card

	err := s.store.Update(func(st *store.State) error {
		c, b, ownErr := ownedCard(st, userID, cardID)
		if ownErr != nil {
			return ownErr
		}
		idx := -1
		for i, a := range c.Attachments {
			if a.ID == attachmentID {
				idx = i
				storageName = a.StorageName
				break
			}
		}
		if idx < 0 {
			return domain.ErrNotFound("Adjunto no encontrado")
		}
		c.Attachments = slices.Delete(c.Attachments, idx, idx+1)
		if c.CoverAttachmentID == attachmentID {
			c.CoverAttachmentID = ""
		}
		if a, ok := st.Attachments[attachmentID]; ok && a != nil && storageName == "" {
			storageName = a.StorageName
		}
		delete(st.Attachments, attachmentID)

		now := s.clock().UTC()
		c.UpdatedAt = now
		b.UpdatedAt = now

		cp := *c
		for i := range cp.Attachments {
			if cp.Attachments[i].URL == "" {
				cp.Attachments[i].URL = "/api/attachments/" + cp.Attachments[i].ID
			}
		}
		cp.Normalize(countCardRelations(st, c.ID))
		updatedCard = cp
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return domain.Card{}, err
		}
		return domain.Card{}, domain.ErrInternal(err)
	}

	if storageName != "" && s.files != nil {
		_ = s.files.Delete(storageName)
	}
	return updatedCard, nil
}

func ownedCard(st *store.State, userID, cardID string) (*domain.Card, *domain.Board, error) {
	c, ok := st.Cards[cardID]
	if !ok || c == nil {
		return nil, nil, domain.ErrNotFound("Tarjeta no encontrada")
	}
	b, ok := st.Boards[c.BoardID]
	if !ok || b == nil || b.UserID != userID {
		return nil, nil, domain.ErrNotFound("Tarjeta no encontrada")
	}
	return c, b, nil
}

func countCardRelations(st *store.State, cardID string) int {
	n := 0
	for _, rel := range st.Relations {
		if rel != nil && (rel.SourceCardID == cardID || rel.TargetCardID == cardID) {
			n++
		}
	}
	return n
}

func sanitizeFilename(raw, fallbackExt string) string {
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"))
	var b strings.Builder
	for _, r := range base {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.TrimSpace(b.String())
	if clean == "" || clean == "." || clean == ".." {
		return "imagen" + fallbackExt
	}
	if len(clean) > 120 {
		clean = clean[:120]
	}
	return clean
}
