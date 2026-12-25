package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

const (
	DefaultPBKDF2Iterations = 210000
	MinPBKDF2Iterations     = 1000
	MaxPBKDF2Iterations     = 5000000

	pbkdf2SaltLen = 16
	pbkdf2KeyLen  = 32
	pbkdf2Scheme  = "pbkdf2_sha256"
)

// Hasher hashes and verifies passwords using salted PBKDF2-HMAC-SHA256.
type Hasher struct {
	iterations int
	dummySalt  []byte
	dummyHash  []byte
}

// NewHasher constructs a Hasher with the given iteration count.
// If iterations == 0, DefaultPBKDF2Iterations (210000) is used.
func NewHasher(iterations int) (*Hasher, error) {
	if iterations == 0 {
		iterations = DefaultPBKDF2Iterations
	}
	if iterations < MinPBKDF2Iterations || iterations > MaxPBKDF2Iterations {
		return nil, fmt.Errorf("auth: pbkdf2 iterations must be between %d and %d, got %d", MinPBKDF2Iterations, MaxPBKDF2Iterations, iterations)
	}
	return &Hasher{
		iterations: iterations,
		dummySalt:  []byte("trello_dummy_slt"), // exact 16 bytes
		dummyHash:  make([]byte, pbkdf2KeyLen),
	}, nil
}

// Iterations returns the configured PBKDF2 iteration count.
func (h *Hasher) Iterations() int {
	return h.iterations
}

// Hash derives a salted PBKDF2-HMAC-SHA256 encoded string:
// pbkdf2_sha256$<iter>$<salt_b64>$<hash_b64>
func (h *Hasher) Hash(password string) (string, error) {
	salt := make([]byte, pbkdf2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: generate salt: %w", err)
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, h.iterations, pbkdf2KeyLen)
	if err != nil {
		return "", fmt.Errorf("auth: derive pbkdf2 key: %w", err)
	}
	return fmt.Sprintf(
		"%s$%d$%s$%s",
		pbkdf2Scheme,
		h.iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

// Verify checks password against an encoded PBKDF2 hash in constant time.
func (h *Hasher) Verify(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != pbkdf2Scheme {
		return false
	}

	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < MinPBKDF2Iterations || iter > MaxPBKDF2Iterations {
		return false
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return false
	}

	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(expected) != pbkdf2KeyLen {
		return false
	}

	actual, err := pbkdf2.Key(sha256.New, password, salt, iter, len(expected))
	if err != nil {
		return false
	}

	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// DummyVerify performs equivalent PBKDF2 work for non-existent accounts to mitigate
// user-enumeration timing side channels.
func (h *Hasher) DummyVerify(password string) {
	dk, err := pbkdf2.Key(sha256.New, password, h.dummySalt, h.iterations, pbkdf2KeyLen)
	if err != nil {
		return
	}
	_ = subtle.ConstantTimeCompare(dk, h.dummyHash)
}
