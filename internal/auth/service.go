package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

const (
	DemoUserEmail    = store.DemoUserEmail
	DemoAliasUser    = "examine"
	DemoAliasExample = "example@example.com"

	RawTokenByteLen  = 32 // 64 lowercase hex characters
	DefaultIdleWarn  = 300 * time.Second
	DefaultIdleGrace = 60 * time.Second
)

var (
	errSessionNotFound = errors.New("auth: session not found")
	errNoExpired       = errors.New("auth: no expired sessions")
	errNoWrite         = errors.New("auth: no store write needed")
)

// PublicUser is the safe user projection returned by authentication endpoints.
type PublicUser struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

func toPublicUser(u *domain.User) PublicUser {
	return PublicUser{
		ID:        u.ID,
		Email:     u.Email,
		Name:      u.Name,
		CreatedAt: u.CreatedAt.UTC(),
	}
}

// AuthResult is returned by Register and Login.
type AuthResult struct {
	User     PublicUser         `json:"user"`
	Session  domain.SessionInfo `json:"session"`
	RawToken string             `json:"token"`
}

// Config configures idle timeout durations and clock injection for Service.
type Config struct {
	IdleWarning time.Duration
	IdleGrace   time.Duration
	Clock       func() time.Time
}

// Service implements user registration, login, logout, and sliding/peek session management.
type Service struct {
	store       store.Store
	hasher      *Hasher
	idleWarning time.Duration
	idleGrace   time.Duration
	clock       func() time.Time
}

// NewService constructs an authentication Service.
func NewService(st store.Store, hasher *Hasher, cfg Config) *Service {
	warn := cfg.IdleWarning
	if warn <= 0 {
		warn = DefaultIdleWarn
	}
	grace := cfg.IdleGrace
	if grace <= 0 {
		grace = DefaultIdleGrace
	}
	clk := cfg.Clock
	if clk == nil {
		clk = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		store:       st,
		hasher:      hasher,
		idleWarning: warn,
		idleGrace:   grace,
		clock:       clk,
	}
}

// GenerateRawToken generates a 32-byte cryptographically random lowercase hex token (64 chars).
func GenerateRawToken() (string, error) {
	buf := make([]byte, RawTokenByteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: generate session token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// HashToken returns the lowercase SHA-256 hex digest of rawToken.
// Only this digest is persisted in State.Sessions.
func HashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

// NormalizeLoginIdentifier normalizes the login email/identifier and maps demo
// login aliases ("examine", "example@example.com") to "examine@example.com".
// Used ONLY during Login, NEVER during Register.
func NormalizeLoginIdentifier(identifier string) string {
	norm := strings.ToLower(strings.TrimSpace(identifier))
	if norm == DemoAliasUser || norm == DemoAliasExample {
		return DemoUserEmail
	}
	return norm
}

func (s *Service) totalIdle() time.Duration {
	return s.idleWarning + s.idleGrace
}

func (s *Service) buildSessionInfo(now, lastActivityAt time.Time) domain.SessionInfo {
	return domain.NewSessionInfo(
		now,
		lastActivityAt,
		int(s.idleWarning/time.Second),
		int(s.idleGrace/time.Second),
	)
}

func (s *Service) purgeExpiredInState(st *store.State, now time.Time) int {
	totalIdle := s.totalIdle()
	removed := 0
	for k, sess := range st.Sessions {
		if sess == nil || now.After(sess.LastActivityAt.Add(totalIdle)) {
			delete(st.Sessions, k)
			removed++
		}
	}
	return removed
}

// Register validates email/password/name, creates a new user with PBKDF2-hashed
// password, opens a session, and returns the AuthResult.
func (s *Service) Register(email, password, name string) (*AuthResult, error) {
	normEmail, err := domain.NormalizeAndValidateEmail(email)
	if err != nil {
		return nil, err
	}
	if err := domain.ValidatePassword(password); err != nil {
		return nil, err
	}
	cleanName, err := domain.ValidateName(name)
	if err != nil {
		return nil, err
	}
	if cleanName == "" {
		if at := strings.IndexByte(normEmail, '@'); at > 0 {
			cleanName = normEmail[:at]
		}
	}

	// Run PBKDF2 hashing and token generation outside the store write lock.
	pwHash, err := s.hasher.Hash(password)
	if err != nil {
		return nil, domain.ErrInternal(err)
	}
	rawToken, err := GenerateRawToken()
	if err != nil {
		return nil, domain.ErrInternal(err)
	}
	tokenHash := HashToken(rawToken)

	var createdUser *domain.User
	var now time.Time

	err = s.store.Update(func(st *store.State) error {
		for _, u := range st.Users {
			if u == nil {
				continue
			}
			if strings.EqualFold(u.Email, normEmail) {
				return domain.ErrEmailAlreadyExists()
			}
			if normEmail == DemoAliasExample && strings.EqualFold(u.Email, DemoUserEmail) {
				return domain.ErrEmailAlreadyExists()
			}
		}

		now = s.clock().UTC()
		s.purgeExpiredInState(st, now)

		createdUser = &domain.User{
			ID:           domain.NewUserID(),
			Email:        normEmail,
			Name:         cleanName,
			PasswordHash: pwHash,
			CreatedAt:    now,
		}
		st.Users[createdUser.ID] = createdUser

		st.Sessions[tokenHash] = &domain.Session{
			TokenHash:      tokenHash,
			UserID:         createdUser.ID,
			CreatedAt:      now,
			LastActivityAt: now,
		}
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return nil, err
		}
		return nil, domain.ErrInternal(err)
	}

	return &AuthResult{
		User:     toPublicUser(createdUser),
		Session:  s.buildSessionInfo(now, now),
		RawToken: rawToken,
	}, nil
}

// Login verifies credentials in constant time (supporting demo aliases on login only)
// and creates a new session.
func (s *Service) Login(identifier, password string) (*AuthResult, error) {
	literal := strings.ToLower(strings.TrimSpace(identifier))
	if literal == "" || password == "" || utf8.RuneCountInString(password) > domain.MaxPasswordLength {
		s.hasher.DummyVerify("dummy")
		return nil, domain.ErrInvalidCredentials()
	}

	var matchedUser *domain.User
	if err := s.store.Read(func(st *store.State) error {
		for _, u := range st.Users {
			if u != nil && strings.EqualFold(u.Email, literal) {
				cp := *u
				matchedUser = &cp
				break
			}
		}
		if matchedUser == nil && (literal == DemoAliasUser || literal == DemoAliasExample) {
			for _, u := range st.Users {
				if u != nil && strings.EqualFold(u.Email, DemoUserEmail) {
					cp := *u
					matchedUser = &cp
					break
				}
			}
		}
		return nil
	}); err != nil {
		return nil, domain.ErrInternal(err)
	}

	if matchedUser == nil {
		s.hasher.DummyVerify(password)
		return nil, domain.ErrInvalidCredentials()
	}

	if !s.hasher.Verify(password, matchedUser.PasswordHash) {
		return nil, domain.ErrInvalidCredentials()
	}

	rawToken, err := GenerateRawToken()
	if err != nil {
		return nil, domain.ErrInternal(err)
	}
	tokenHash := HashToken(rawToken)

	var now time.Time
	var liveUser *domain.User
	err = s.store.Update(func(st *store.State) error {
		u, ok := st.Users[matchedUser.ID]
		if !ok || u == nil {
			return domain.ErrInvalidCredentials()
		}
		now = s.clock().UTC()
		s.purgeExpiredInState(st, now)

		st.Sessions[tokenHash] = &domain.Session{
			TokenHash:      tokenHash,
			UserID:         u.ID,
			CreatedAt:      now,
			LastActivityAt: now,
		}
		cp := *u
		liveUser = &cp
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return nil, err
		}
		return nil, domain.ErrInternal(err)
	}

	return &AuthResult{
		User:     toPublicUser(liveUser),
		Session:  s.buildSessionInfo(now, now),
		RawToken: rawToken,
	}, nil
}

// Logout revokes the session associated with rawToken. Idempotent.
func (s *Service) Logout(rawToken string) error {
	if strings.TrimSpace(rawToken) == "" {
		return nil
	}
	tokenHash := HashToken(rawToken)

	var exists bool
	if err := s.store.Read(func(st *store.State) error {
		_, exists = st.Sessions[tokenHash]
		return nil
	}); err != nil {
		return domain.ErrInternal(err)
	}
	if !exists {
		return nil
	}

	if err := s.store.Update(func(st *store.State) error {
		delete(st.Sessions, tokenHash)
		return nil
	}); err != nil {
		return domain.ErrInternal(err)
	}
	return nil
}

// Authenticate validates rawToken against the store and idle timeout.
// When touch is false (passive peek), last_activity_at is NOT modified and no
// disk write occurs for valid sessions. When touch is true, last_activity_at is
// atomically updated to now. Expired sessions are deleted and committed to disk
// before returning 401 SESSION_EXPIRED.
func (s *Service) Authenticate(rawToken string, touch bool) (*PublicUser, *domain.SessionInfo, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, nil, domain.ErrUnauthorized("Autenticación requerida")
	}

	tokenHash := HashToken(rawToken)
	totalIdle := s.totalIdle()

	if !touch {
		var (
			foundSess *domain.Session
			foundUser *domain.User
			readNow   time.Time
		)
		if err := s.store.Read(func(st *store.State) error {
			readNow = s.clock().UTC()
			sess, ok := st.Sessions[tokenHash]
			if !ok || sess == nil {
				return nil
			}
			scp := *sess
			foundSess = &scp
			if u, ok := st.Users[sess.UserID]; ok && u != nil {
				ucp := *u
				foundUser = &ucp
			}
			return nil
		}); err != nil {
			return nil, nil, domain.ErrInternal(err)
		}

		if foundSess == nil {
			return nil, nil, domain.ErrUnauthorized("Sesión inválida")
		}

		if readNow.After(foundSess.LastActivityAt.Add(totalIdle)) {
			// Re-verify expiration under the write lock before deleting so a concurrent
			// Extend or active touch that refreshed the session is never wiped out.
			var (
				expired      bool
				missing      bool
				refreshedPub PublicUser
				refreshedNow time.Time
				refreshedAt  time.Time
			)
			err := s.store.Update(func(st *store.State) error {
				now := s.clock().UTC()
				cur, ok := st.Sessions[tokenHash]
				if !ok || cur == nil {
					missing = true
					return errNoWrite
				}
				if now.After(cur.LastActivityAt.Add(totalIdle)) {
					// Still expired under write lock: delete and return nil so deletion commits!
					delete(st.Sessions, tokenHash)
					expired = true
					return nil
				}
				u, ok := st.Users[cur.UserID]
				if !ok || u == nil {
					delete(st.Sessions, tokenHash)
					missing = true
					return nil
				}
				// Concurrently refreshed: preserve session without writing to disk.
				refreshedPub = toPublicUser(u)
				refreshedNow = now
				refreshedAt = cur.LastActivityAt
				return errNoWrite
			})
			if err != nil && !errors.Is(err, errNoWrite) {
				return nil, nil, domain.ErrInternal(err)
			}
			if expired {
				return nil, nil, domain.ErrSessionExpired()
			}
			if missing {
				return nil, nil, domain.ErrUnauthorized("Sesión inválida")
			}
			info := s.buildSessionInfo(refreshedNow, refreshedAt)
			return &refreshedPub, &info, nil
		}

		if foundUser == nil {
			_ = s.store.Update(func(st *store.State) error {
				cur, ok := st.Sessions[tokenHash]
				if !ok || cur == nil {
					return errNoWrite
				}
				if u, ok := st.Users[cur.UserID]; ok && u != nil {
					return errNoWrite
				}
				delete(st.Sessions, tokenHash)
				return nil
			})
			return nil, nil, domain.ErrUnauthorized("Sesión inválida")
		}

		pub := toPublicUser(foundUser)
		info := s.buildSessionInfo(readNow, foundSess.LastActivityAt)
		return &pub, &info, nil
	}

	// Active touch path: fast read check avoids taking write lock for unknown tokens.
	var exists bool
	if err := s.store.Read(func(st *store.State) error {
		_, exists = st.Sessions[tokenHash]
		return nil
	}); err != nil {
		return nil, nil, domain.ErrInternal(err)
	}
	if !exists {
		return nil, nil, domain.ErrUnauthorized("Sesión inválida")
	}

	var (
		expired        bool
		missing        bool
		pubUser        PublicUser
		now            time.Time
		lastActivityAt time.Time
	)
	err := s.store.Update(func(st *store.State) error {
		now = s.clock().UTC()
		sess, ok := st.Sessions[tokenHash]
		if !ok || sess == nil {
			return errSessionNotFound
		}
		if now.After(sess.LastActivityAt.Add(totalIdle)) {
			// Return nil so the deletion commits atomically to disk.
			delete(st.Sessions, tokenHash)
			expired = true
			return nil
		}
		u, ok := st.Users[sess.UserID]
		if !ok || u == nil {
			// Clean up orphaned session and commit deletion.
			delete(st.Sessions, tokenHash)
			missing = true
			return nil
		}
		if now.After(sess.LastActivityAt) {
			sess.LastActivityAt = now
		}
		lastActivityAt = sess.LastActivityAt
		pubUser = toPublicUser(u)
		return nil
	})
	if errors.Is(err, errSessionNotFound) {
		return nil, nil, domain.ErrUnauthorized("Sesión inválida")
	}
	if err != nil {
		return nil, nil, domain.ErrInternal(err)
	}
	if expired {
		return nil, nil, domain.ErrSessionExpired()
	}
	if missing {
		return nil, nil, domain.ErrUnauthorized("Sesión inválida")
	}

	info := s.buildSessionInfo(now, lastActivityAt)
	return &pubUser, &info, nil
}

// Extend refreshes last_activity_at for an active session and returns updated metadata.
func (s *Service) Extend(rawToken string) (*PublicUser, *domain.SessionInfo, error) {
	return s.Authenticate(rawToken, true)
}

// PurgeExpired removes all expired sessions in a single atomic transaction.
func (s *Service) PurgeExpired() (int, error) {
	totalIdle := s.totalIdle()

	var hasExpired bool
	if err := s.store.Read(func(st *store.State) error {
		readNow := s.clock().UTC()
		for _, sess := range st.Sessions {
			if sess == nil || readNow.After(sess.LastActivityAt.Add(totalIdle)) {
				hasExpired = true
				break
			}
		}
		return nil
	}); err != nil {
		return 0, domain.ErrInternal(err)
	}
	if !hasExpired {
		return 0, nil
	}

	var count int
	err := s.store.Update(func(st *store.State) error {
		count = s.purgeExpiredInState(st, s.clock().UTC())
		if count == 0 {
			return errNoExpired
		}
		return nil
	})
	if errors.Is(err, errNoExpired) {
		return 0, nil
	}
	if err != nil {
		return 0, domain.ErrInternal(err)
	}
	return count, nil
}
