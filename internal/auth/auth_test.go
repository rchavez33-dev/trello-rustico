package auth

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(t time.Time) *fakeClock {
	return &fakeClock{now: t.UTC()}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t.UTC()
}

func TestHasher_PBKDF2FormatVerifyAndBounds(t *testing.T) {
	hDefault, err := NewHasher(0)
	if err != nil || hDefault.Iterations() != DefaultPBKDF2Iterations {
		t.Fatalf("NewHasher(0) = (%v, %v), want %d iterations", hDefault, err, DefaultPBKDF2Iterations)
	}
	if _, err := NewHasher(MinPBKDF2Iterations - 1); err == nil {
		t.Errorf("expected error for iterations below min")
	}
	if _, err := NewHasher(MaxPBKDF2Iterations + 1); err == nil {
		t.Errorf("expected error for iterations above max")
	}

	h, err := NewHasher(1000)
	if err != nil {
		t.Fatalf("NewHasher(1000): %v", err)
	}

	hash1, err := h.Hash("password")
	if err != nil {
		t.Fatalf("Hash 1: %v", err)
	}
	hash2, err := h.Hash("password")
	if err != nil {
		t.Fatalf("Hash 2: %v", err)
	}
	if hash1 == hash2 {
		t.Fatalf("expected unique salts per hash, got identical outputs: %q", hash1)
	}

	parts := strings.Split(hash1, "$")
	if len(parts) != 4 || parts[0] != pbkdf2Scheme || parts[1] != "1000" {
		t.Fatalf("unexpected encoded hash format: %q", hash1)
	}
	saltBytes, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(saltBytes) != 16 {
		t.Fatalf("unexpected salt length %d (err=%v)", len(saltBytes), err)
	}
	dkBytes, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(dkBytes) != 32 {
		t.Fatalf("unexpected key length %d (err=%v)", len(dkBytes), err)
	}

	if !h.Verify("password", hash1) || !h.Verify("password", hash2) {
		t.Fatalf("expected valid password to verify true for both hashes")
	}
	if h.Verify("Password", hash1) || h.Verify("wrong", hash1) {
		t.Fatalf("expected wrong/case-mismatched password to verify false")
	}

	validSalt := base64.RawStdEncoding.EncodeToString(make([]byte, 16))
	shortHash := base64.RawStdEncoding.EncodeToString(make([]byte, 16))
	validHash := base64.RawStdEncoding.EncodeToString(make([]byte, 32))
	malformed := []string{
		"",
		"pbkdf2_sha256$1000$only3",
		"bcrypt$1000$" + validSalt + "$" + validHash,
		"pbkdf2_sha256$abc$" + validSalt + "$" + validHash,
		"pbkdf2_sha256$10$" + validSalt + "$" + validHash,
		"pbkdf2_sha256$99999999$" + validSalt + "$" + validHash,
		"pbkdf2_sha256$1000$!!!bad_b64!!!$" + validHash,
		"pbkdf2_sha256$1000$" + validSalt + "$!!!bad_b64!!!",
		"pbkdf2_sha256$1000$" + validSalt + "$" + shortHash,
	}
	for _, m := range malformed {
		if h.Verify("password", m) {
			t.Errorf("expected malformed hash %q to return false", m)
		}
	}

	// Ensure DummyVerify runs cleanly without panic
	h.DummyVerify("password")
}

func TestService_RegisterAndTokenHashing(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	defer st.Close()

	hasher, err := NewHasher(1000)
	if err != nil {
		t.Fatalf("NewHasher: %v", err)
	}
	clk := newFakeClock(time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC))
	svc := NewService(st, hasher, Config{
		IdleWarning: 300 * time.Second,
		IdleGrace:   60 * time.Second,
		Clock:       clk.Now,
	})

	// Valid registration trims & lowercases email, defaults empty name to local part
	res, err := svc.Register("  Alice.Smith@Example.COM  ", "secret123", "   ")
	if err != nil {
		t.Fatalf("Register valid: %v", err)
	}
	if res.User.Email != "alice.smith@example.com" {
		t.Errorf("User.Email = %q, want alice.smith@example.com", res.User.Email)
	}
	if res.User.Name != "alice.smith" {
		t.Errorf("User.Name = %q, want alice.smith", res.User.Name)
	}
	if len(res.RawToken) != 64 {
		t.Errorf("len(RawToken) = %d, want 64", len(res.RawToken))
	}

	// Verify raw token NEVER appears in state.json on disk, only SHA-256 hash
	rawDisk, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("ReadFile state.json: %v", err)
	}
	if strings.Contains(string(rawDisk), res.RawToken) {
		t.Fatalf("raw session token leaked into state.json!")
	}
	if !strings.Contains(string(rawDisk), HashToken(res.RawToken)) {
		t.Fatalf("hashed session token missing from state.json")
	}

	// Duplicate email (mixed case) -> 409 EMAIL_ALREADY_EXISTS
	_, err = svc.Register("ALICE.SMITH@example.com", "anotherpw", "Other")
	appErr, ok := domain.AsAppError(err)
	if !ok || appErr.Status != 409 || appErr.Code != domain.CodeEmailAlreadyExists {
		t.Fatalf("duplicate register err = %v, want 409 EMAIL_ALREADY_EXISTS", err)
	}

	// Register MUST reject bare "examine" alias (strict email validation on register)
	_, err = svc.Register("examine", "password", "")
	appErr, ok = domain.AsAppError(err)
	if !ok || appErr.Status != 422 || appErr.Code != domain.CodeValidationError {
		t.Fatalf("register 'examine' err = %v, want 422 VALIDATION_ERROR", err)
	}

	// Short password (< 6) -> 422 VALIDATION_ERROR
	_, err = svc.Register("bob@example.com", "12345", "Bob")
	appErr, ok = domain.AsAppError(err)
	if !ok || appErr.Status != 422 || appErr.Code != domain.CodeValidationError {
		t.Fatalf("short password err = %v, want 422 VALIDATION_ERROR", err)
	}
}

func TestService_LoginAndDemoAliases(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	defer st.Close()

	hasher, err := NewHasher(1000)
	if err != nil {
		t.Fatalf("NewHasher: %v", err)
	}
	clk := newFakeClock(time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC))

	if _, err := store.SeedDemo(st, hasher.Hash, clk.Now); err != nil {
		t.Fatalf("SeedDemo: %v", err)
	}

	svc := NewService(st, hasher, Config{
		IdleWarning: 300 * time.Second,
		IdleGrace:   60 * time.Second,
		Clock:       clk.Now,
	})

	aliases := []string{
		"examine",
		"  EXAMINE  ",
		"example@example.com",
		"EXAMPLE@Example.com",
		"examine@example.com",
	}
	for _, ident := range aliases {
		res, err := svc.Login(ident, "password")
		if err != nil {
			t.Fatalf("Login(%q) failed: %v", ident, err)
		}
		if res.User.Email != DemoUserEmail {
			t.Errorf("Login(%q) email = %q, want %q", ident, res.User.Email, DemoUserEmail)
		}
	}

	// Registering example@example.com while seeded demo user exists MUST fail with 409 EMAIL_ALREADY_EXISTS
	for _, attempt := range []string{"example@example.com", "EXAMPLE@Example.COM"} {
		_, err = svc.Register(attempt, "mysecret123", "AliasCollision")
		appErr, ok := domain.AsAppError(err)
		if !ok || appErr.Status != 409 || appErr.Code != domain.CodeEmailAlreadyExists {
			t.Fatalf("Register(%q) with demo seeded err = %v, want 409 EMAIL_ALREADY_EXISTS", attempt, err)
		}
	}

	// Wrong password vs non-existent user MUST return identical generic 401 INVALID_CREDENTIALS
	_, wrongPwErr := svc.Login("examine", "wrongpassword")
	_, noUserErr := svc.Login("nobody@example.com", "wrongpassword")
	e1, ok1 := domain.AsAppError(wrongPwErr)
	e2, ok2 := domain.AsAppError(noUserErr)
	if !ok1 || !ok2 || e1.Status != 401 || e2.Status != 401 || e1.Code != domain.CodeInvalidCredentials || e2.Code != domain.CodeInvalidCredentials || e1.Message != e2.Message {
		t.Fatalf("user enumeration risk: wrongPw=%v vs noUser=%v", wrongPwErr, noUserErr)
	}
}

func TestService_ExampleEmailWithoutDemoSeed(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	defer st.Close()

	hasher, err := NewHasher(1000)
	if err != nil {
		t.Fatalf("NewHasher: %v", err)
	}
	clk := newFakeClock(time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC))
	svc := NewService(st, hasher, Config{
		IdleWarning: 300 * time.Second,
		IdleGrace:   60 * time.Second,
		Clock:       clk.Now,
	})

	// Without demo seeded, registering example@example.com succeeds AND can subsequently log in!
	reg, err := svc.Register("example@example.com", "secret123", "Real Example")
	if err != nil {
		t.Fatalf("Register(example@example.com) without demo seed failed: %v", err)
	}
	if reg.User.Email != "example@example.com" {
		t.Fatalf("registered email = %q, want example@example.com", reg.User.Email)
	}

	login, err := svc.Login("example@example.com", "secret123")
	if err != nil {
		t.Fatalf("Login(example@example.com) failed: %v", err)
	}
	if login.User.ID != reg.User.ID || login.User.Email != "example@example.com" {
		t.Fatalf("Login returned unexpected user: %+v", login.User)
	}

	// Wrong password fails with 401
	if _, err := svc.Login("example@example.com", "password"); err == nil {
		t.Fatalf("expected wrong password for example@example.com to fail")
	}
}

type interceptStore struct {
	store.Store
	afterRead    func()
	beforeUpdate func()
}

func (is *interceptStore) Read(fn func(state *store.State) error) error {
	err := is.Store.Read(fn)
	if is.afterRead != nil {
		hook := is.afterRead
		is.afterRead = nil
		hook()
	}
	return err
}

func (is *interceptStore) Update(fn func(state *store.State) error) error {
	if is.beforeUpdate != nil {
		hook := is.beforeUpdate
		is.beforeUpdate = nil
		hook()
	}
	return is.Store.Update(fn)
}

func TestService_AuthenticateTOCTOUAndMonotonicTimestamp(t *testing.T) {
	t.Run("passive peek does not wipe concurrently refreshed session", func(t *testing.T) {
		dir := t.TempDir()
		realStore, err := store.NewJSONStore(dir)
		if err != nil {
			t.Fatalf("NewJSONStore: %v", err)
		}
		defer realStore.Close()

		hasher, err := NewHasher(1000)
		if err != nil {
			t.Fatalf("NewHasher: %v", err)
		}

		t0 := time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC)
		clk := newFakeClock(t0)
		wrapped := &interceptStore{Store: realStore}

		svc := NewService(wrapped, hasher, Config{
			IdleWarning: 300 * time.Second,
			IdleGrace:   60 * time.Second,
			Clock:       clk.Now,
		})

		res, err := svc.Register("race@example.com", "secret123", "Race")
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		tok := res.RawToken
		tokHash := HashToken(tok)

		// Advance past expiration so passive peek Read observes expired session.
		refreshedAt := t0.Add(350 * time.Second)
		clk.Set(t0.Add(361 * time.Second))

		// Between passive peek's Read and Update, simulate a concurrent Extend that refreshed LastActivityAt.
		wrapped.afterRead = func() {
			if err := realStore.Update(func(st *store.State) error {
				st.Sessions[tokHash].LastActivityAt = refreshedAt
				return nil
			}); err != nil {
				t.Errorf("concurrent refresh failed: %v", err)
			}
		}

		pub, info, err := svc.Authenticate(tok, false)
		if err != nil {
			t.Fatalf("passive peek should preserve concurrently refreshed session, got err=%v", err)
		}
		if pub.Email != "race@example.com" || !info.LastActivityAt.Equal(refreshedAt) {
			t.Fatalf("unexpected refreshed result: pub=%+v info=%+v", pub, info)
		}

		// Verify session survived in store and on disk
		reopened, err := store.NewJSONStore(dir)
		if err != nil {
			t.Fatalf("reopen JSONStore: %v", err)
		}
		defer reopened.Close()
		_ = reopened.Read(func(st *store.State) error {
			sess, ok := st.Sessions[tokHash]
			if !ok || !sess.LastActivityAt.Equal(refreshedAt) {
				t.Fatalf("session was wrongly deleted or altered on disk: ok=%v sess=%+v", ok, sess)
			}
			return nil
		})
	})

	t.Run("active touch captures clock inside Update and never moves LastActivityAt backwards", func(t *testing.T) {
		dir := t.TempDir()
		realStore, err := store.NewJSONStore(dir)
		if err != nil {
			t.Fatalf("NewJSONStore: %v", err)
		}
		defer realStore.Close()

		hasher, err := NewHasher(1000)
		if err != nil {
			t.Fatalf("NewHasher: %v", err)
		}

		t0 := time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC)
		clk := newFakeClock(t0)
		wrapped := &interceptStore{Store: realStore}

		svc := NewService(wrapped, hasher, Config{
			IdleWarning: 300 * time.Second,
			IdleGrace:   60 * time.Second,
			Clock:       clk.Now,
		})

		res, err := svc.Register("mono@example.com", "secret123", "Mono")
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		tok := res.RawToken
		tokHash := HashToken(tok)

		// Advance clock just before Update runs (after fast Read check): active touch must use clock inside Update.
		t1 := t0.Add(100 * time.Second)
		wrapped.beforeUpdate = func() {
			clk.Set(t1)
		}
		_, info1, err := svc.Authenticate(tok, true)
		if err != nil {
			t.Fatalf("active touch #1: %v", err)
		}
		if !info1.LastActivityAt.Equal(t1) {
			t.Fatalf("LastActivityAt = %v, want %v (clock captured inside Update)", info1.LastActivityAt, t1)
		}

		// Simulate backward clock skew: LastActivityAt MUST NOT move backwards.
		clk.Set(t0.Add(50 * time.Second))
		_, info2, err := svc.Authenticate(tok, true)
		if err != nil {
			t.Fatalf("active touch with backward clock skew: %v", err)
		}
		if !info2.LastActivityAt.Equal(t1) {
			t.Fatalf("LastActivityAt regressed backwards: got %v, want %v", info2.LastActivityAt, t1)
		}
		_ = realStore.Read(func(st *store.State) error {
			if got := st.Sessions[tokHash].LastActivityAt; !got.Equal(t1) {
				t.Fatalf("stored LastActivityAt regressed backwards: got %v, want %v", got, t1)
			}
			return nil
		})
	})
}

func TestService_SessionLifecyclePeekExtendExpireAndLogout(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	defer st.Close()

	hasher, err := NewHasher(1000)
	if err != nil {
		t.Fatalf("NewHasher: %v", err)
	}
	t0 := time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC)
	clk := newFakeClock(t0)

	svc := NewService(st, hasher, Config{
		IdleWarning: 300 * time.Second,
		IdleGrace:   60 * time.Second,
		Clock:       clk.Now,
	})

	res, err := svc.Register("user@example.com", "password123", "User")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	tok := res.RawToken

	// Initial SessionInfo exact values
	if !res.Session.ServerNow.Equal(t0) || !res.Session.LastActivityAt.Equal(t0) ||
		!res.Session.WarnAt.Equal(t0.Add(300*time.Second)) ||
		!res.Session.ExpiresAt.Equal(t0.Add(360*time.Second)) ||
		res.Session.IdleWarningSeconds != 300 || res.Session.IdleGraceSeconds != 60 ||
		res.Session.RemainingSeconds != 360 {
		t.Fatalf("initial SessionInfo mismatch: %+v", res.Session)
	}

	// Passive peek at t0 + 250s MUST NOT advance last_activity_at
	clk.Advance(250 * time.Second)
	_, peekInfo, err := svc.Authenticate(tok, false)
	if err != nil {
		t.Fatalf("passive peek at +250s: %v", err)
	}
	if !peekInfo.LastActivityAt.Equal(t0) || peekInfo.RemainingSeconds != 110 {
		t.Fatalf("passive peek mutated or miscomputed session: %+v", peekInfo)
	}

	// Active touch at t0 + 250s advances last_activity_at to t0 + 250s
	_, touchInfo, err := svc.Authenticate(tok, true)
	if err != nil {
		t.Fatalf("active touch at +250s: %v", err)
	}
	t1 := t0.Add(250 * time.Second)
	if !touchInfo.LastActivityAt.Equal(t1) || !touchInfo.WarnAt.Equal(t1.Add(300*time.Second)) ||
		!touchInfo.ExpiresAt.Equal(t1.Add(360*time.Second)) || touchInfo.RemainingSeconds != 360 {
		t.Fatalf("active touch mismatch: %+v", touchInfo)
	}

	// Extend during 1-minute grace window (t1 + 350s) resets sliding window
	clk.Advance(350 * time.Second)
	t2 := clk.Now()
	_, extInfo, err := svc.Extend(tok)
	if err != nil {
		t.Fatalf("Extend at +350s: %v", err)
	}
	if !extInfo.LastActivityAt.Equal(t2) || extInfo.RemainingSeconds != 360 {
		t.Fatalf("Extend mismatch: %+v", extInfo)
	}

	// Exact boundary t2 + 360s (now == expiresAt): still valid, remaining_seconds == 0
	clk.Advance(360 * time.Second)
	_, boundaryInfo, err := svc.Authenticate(tok, false)
	if err != nil {
		t.Fatalf("exact boundary now==expiresAt should still be valid, got: %v", err)
	}
	if boundaryInfo.RemainingSeconds != 0 {
		t.Errorf("exact boundary RemainingSeconds = %d, want 0", boundaryInfo.RemainingSeconds)
	}

	// 1ns past expiration (t2 + 360s + 1ns): active Authenticate MUST return 401 SESSION_EXPIRED
	// AND permanently commit deletion to disk (no rollback trap!)
	clk.Advance(time.Nanosecond)
	_, _, err = svc.Authenticate(tok, true)
	appErr, ok := domain.AsAppError(err)
	if !ok || appErr.Status != 401 || appErr.Code != domain.CodeSessionExpired {
		t.Fatalf("expired active Authenticate err = %v, want 401 SESSION_EXPIRED", err)
	}

	// Verify session was deleted on disk too
	reopened, err := store.NewJSONStore(dir)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer reopened.Close()
	_ = reopened.Read(func(s *store.State) error {
		if len(s.Sessions) != 0 {
			t.Fatalf("expired session was NOT deleted on disk (rollback trap!): count=%d", len(s.Sessions))
		}
		return nil
	})

	// Also verify passive peek deletes expired session on disk
	res2, err := svc.Login("user@example.com", "password123")
	if err != nil {
		t.Fatalf("second Login: %v", err)
	}
	clk.Advance(361 * time.Second)
	_, _, err = svc.Authenticate(res2.RawToken, false)
	appErr, ok = domain.AsAppError(err)
	if !ok || appErr.Status != 401 || appErr.Code != domain.CodeSessionExpired {
		t.Fatalf("expired passive peek err = %v, want 401 SESSION_EXPIRED", err)
	}
	_ = st.Read(func(s *store.State) error {
		if len(s.Sessions) != 0 {
			t.Fatalf("expired passive peek did not delete session: count=%d", len(s.Sessions))
		}
		return nil
	})

	// Logout revokes session and is idempotent
	res3, err := svc.Login("user@example.com", "password123")
	if err != nil {
		t.Fatalf("third Login: %v", err)
	}
	if err := svc.Logout(res3.RawToken); err != nil {
		t.Fatalf("Logout #1: %v", err)
	}
	if err := svc.Logout(res3.RawToken); err != nil {
		t.Fatalf("Logout #2 (idempotent): %v", err)
	}
	_, _, err = svc.Authenticate(res3.RawToken, true)
	appErr, ok = domain.AsAppError(err)
	if !ok || appErr.Status != 401 || appErr.Code != domain.CodeUnauthorized {
		t.Fatalf("Authenticate after Logout err = %v, want 401 UNAUTHORIZED", err)
	}
}

func TestLoginRateLimiter(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC)
	clk := newFakeClock(t0)

	// Disabled when maxPerMinute == 0
	disabled := NewLoginRateLimiter(0, clk.Now)
	for range 100 {
		if ok, retry := disabled.Allow("1.2.3.4"); !ok || retry != 0 {
			t.Fatalf("disabled limiter rejected request")
		}
	}

	rl := NewLoginRateLimiter(3, clk.Now)
	for i := range 3 {
		ok, retry := rl.Allow("10.0.0.1")
		if !ok || retry != 0 {
			t.Fatalf("attempt %d should be allowed, got (%v, %v)", i+1, ok, retry)
		}
		clk.Advance(5 * time.Second)
	}

	// 4th attempt from same IP blocked with retryAfter > 0
	ok, retry := rl.Allow("10.0.0.1")
	if ok || retry <= 0 {
		t.Fatalf("4th attempt should be blocked with retryAfter > 0, got (%v, %v)", ok, retry)
	}

	// Different IP is independent
	if okB, _ := rl.Allow("10.0.0.2"); !okB {
		t.Fatalf("different IP should not be blocked")
	}

	// Advance past oldest attempt (1st was at t0, current is t0+15s -> advance 46s -> t0+61s)
	clk.Advance(46 * time.Second)
	if okRecovered, _ := rl.Allow("10.0.0.1"); !okRecovered {
		t.Fatalf("expected sliding window recovery after oldest attempt expired")
	}

	// Stale IP pruning removes expired keys
	clk.Advance(2 * time.Minute)
	rl.Allow("10.0.0.3")
	rl.mu.Lock()
	_, hasOldIP := rl.attempts["10.0.0.2"]
	rl.mu.Unlock()
	if hasOldIP {
		t.Errorf("expected stale IP 10.0.0.2 to be pruned")
	}

	// Concurrency safety under -race
	raceRL := NewLoginRateLimiter(50, time.Now)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				raceRL.Allow("192.168.1.1")
			}
		}()
	}
	wg.Wait()
}
