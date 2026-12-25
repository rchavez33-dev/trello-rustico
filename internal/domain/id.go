package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync/atomic"
	"time"
)

// Entity ID prefixes.
const (
	PrefixUser       = "usr"
	PrefixBoard      = "brd"
	PrefixColumn     = "col"
	PrefixCard       = "crd"
	PrefixLink       = "lnk"
	PrefixAttachment = "att"
	PrefixTask       = "tsk"
	PrefixRelation   = "rel"
	PrefixRequest    = "req"
)

const idRandomBytes = 12

var fallbackSeq atomic.Uint64

// NewRandomHex generates numBytes cryptographically random bytes encoded as lowercase hex.
func NewRandomHex(numBytes int) (string, error) {
	if numBytes <= 0 {
		return "", fmt.Errorf("domain: numBytes must be > 0, got %d", numBytes)
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("domain: failed reading random bytes: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// NewID generates a prefixed cryptographic identifier in the format "<prefix>_<24-hex>".
func NewID(prefix string) string {
	h, err := NewRandomHex(idRandomBytes)
	if err != nil {
		// Defensive fallback if crypto/rand ever returns an error.
		seq := fallbackSeq.Add(1)
		return fmt.Sprintf("%s_%016x%08x", prefix, time.Now().UnixNano(), seq)
	}
	return prefix + "_" + h
}

func NewUserID() string       { return NewID(PrefixUser) }
func NewBoardID() string      { return NewID(PrefixBoard) }
func NewColumnID() string     { return NewID(PrefixColumn) }
func NewCardID() string       { return NewID(PrefixCard) }
func NewLinkID() string       { return NewID(PrefixLink) }
func NewAttachmentID() string { return NewID(PrefixAttachment) }
func NewTaskID() string       { return NewID(PrefixTask) }
func NewRelationID() string   { return NewID(PrefixRelation) }
func NewRequestID() string    { return NewID(PrefixRequest) }
