package httpapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"trello-rustico/internal/auth"
	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock(t time.Time) *testClock {
	return &testClock{now: t.UTC()}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type testEnv struct {
	srv   *Server
	clock *testClock
	store *store.JSONStore
}

func newTestEnv(t *testing.T, rateLimit int, registrars ...RouteRegistrar) *testEnv {
	t.Helper()

	dir := t.TempDir()
	st, err := store.NewJSONStore(dir)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hasher, err := auth.NewHasher(1000)
	if err != nil {
		t.Fatalf("NewHasher: %v", err)
	}

	clk := newTestClock(time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC))
	if _, err := store.SeedDemo(st, hasher.Hash, clk.Now); err != nil {
		t.Fatalf("SeedDemo: %v", err)
	}

	authSvc := auth.NewService(st, hasher, auth.Config{
		IdleWarning: 300 * time.Second,
		IdleGrace:   60 * time.Second,
		Clock:       clk.Now,
	})
	rl := auth.NewLoginRateLimiter(rateLimit, clk.Now)

	staticFS := fstest.MapFS{
		"index.html":        &fstest.MapFile{Data: []byte("<!doctype html><html><body>SPA</body></html>")},
		"js/app.js":         &fstest.MapFile{Data: []byte("export const ok = true;\n")},
		"css/base.css":      &fstest.MapFile{Data: []byte("body { margin: 0; }\n")},
		"css/.keep":         &fstest.MapFile{Data: []byte("/* secret placeholder */")},
		"js/.keep":          &fstest.MapFile{Data: []byte("// secret placeholder")},
		".env":              &fstest.MapFile{Data: []byte("SECRET=1")},
		"sub/.hidden/a.txt": &fstest.MapFile{Data: []byte("hidden")},
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := NewServer(Options{
		AuthService:  authSvc,
		RateLimiter:  rl,
		Logger:       logger,
		Clock:        clk.Now,
		StaticFS:     staticFS,
		CookieSecure: false,
		Registrars:   registrars,
	})

	return &testEnv{srv: srv, clock: clk, store: st}
}

func doReq(srv http.Handler, method, target string, body string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, bodyReader)
	req.RemoteAddr = "127.0.0.1:12345"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func findCookie(res *http.Response, name string) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestHTTPAPI_HealthAndSecurityHeaders(t *testing.T) {
	env := newTestEnv(t, 0)
	rec := doReq(env.srv, http.MethodGet, "/api/health", "", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	reqID := rec.Header().Get("X-Request-Id")
	if !strings.HasPrefix(reqID, "req_") {
		t.Errorf("X-Request-Id = %q, want req_ prefix", reqID)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q", got)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q", got)
	}
	if got := rec.Header().Get("Content-Security-Policy"); got != DefaultCSP {
		t.Errorf("CSP = %q, want %q", got, DefaultCSP)
	}

	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode health JSON: %v", err)
	}
	if payload["status"] != "ok" || payload["time"] == "" {
		t.Fatalf("unexpected health payload: %+v", payload)
	}
}

func TestHTTPAPI_AuthLifecycle(t *testing.T) {
	env := newTestEnv(t, 0)

	// 1. Register -> 201 + cookie + token + no password_hash leak
	regRec := doReq(env.srv, http.MethodPost, "/api/auth/register", `{"email":"alice@example.com","password":"password123","name":"Alice"}`, nil)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want 201 (body=%s)", regRec.Code, regRec.Body.String())
	}
	if strings.Contains(regRec.Body.String(), "password_hash") {
		t.Fatalf("register response leaked password_hash: %s", regRec.Body.String())
	}
	cookie := findCookie(regRec.Result(), SessionCookieName)
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.MaxAge != 0 {
		t.Fatalf("unexpected register cookie: %+v", cookie)
	}

	var regResp struct {
		User    auth.PublicUser    `json:"user"`
		Session domain.SessionInfo `json:"session"`
		Token   string             `json:"token"`
	}
	if err := json.Unmarshal(regRec.Body.Bytes(), &regResp); err != nil {
		t.Fatalf("decode register response: %v", err)
	}
	if regResp.User.Email != "alice@example.com" || len(regResp.Token) != 64 {
		t.Fatalf("unexpected register body: %+v", regResp)
	}

	// 2. Login with demo aliases "examine" and "example@example.com"
	for _, alias := range []string{"examine", "example@example.com"} {
		rec := doReq(env.srv, http.MethodPost, "/api/auth/login", `{"email":"`+alias+`","password":"password"}`, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("login(%q) status = %d, want 200 (body=%s)", alias, rec.Code, rec.Body.String())
		}
		if findCookie(rec.Result(), SessionCookieName) == nil {
			t.Errorf("login(%q) did not set session cookie", alias)
		}
	}

	// 3. Wrong password -> 401 INVALID_CREDENTIALS with request_id
	badLogin := doReq(env.srv, http.MethodPost, "/api/auth/login", `{"email":"examine","password":"nope"}`, nil)
	if badLogin.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status = %d, want 401", badLogin.Code)
	}
	var errEnv ErrorEnvelope
	if err := json.Unmarshal(badLogin.Body.Bytes(), &errEnv); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if errEnv.Error.Code != domain.CodeInvalidCredentials || !strings.HasPrefix(errEnv.Error.RequestID, "req_") {
		t.Fatalf("unexpected error envelope: %+v", errEnv)
	}

	// 4. Passive peek (/api/auth/session and /api/auth/me?peek=1) vs active touch (/api/auth/me)
	t0 := env.clock.Now()
	env.clock.Advance(120 * time.Second)
	bearer := map[string]string{"Authorization": "Bearer " + regResp.Token}

	sessRec := doReq(env.srv, http.MethodGet, "/api/auth/session", "", bearer)
	if sessRec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/session status = %d", sessRec.Code)
	}
	var meResp struct {
		User    auth.PublicUser    `json:"user"`
		Session domain.SessionInfo `json:"session"`
	}
	_ = json.Unmarshal(sessRec.Body.Bytes(), &meResp)
	if !meResp.Session.LastActivityAt.Equal(t0) || meResp.Session.RemainingSeconds != 240 {
		t.Fatalf("GET /api/auth/session touched activity unexpectedly: %+v", meResp.Session)
	}

	peekMeRec := doReq(env.srv, http.MethodGet, "/api/auth/me?peek=1", "", bearer)
	_ = json.Unmarshal(peekMeRec.Body.Bytes(), &meResp)
	if !meResp.Session.LastActivityAt.Equal(t0) {
		t.Fatalf("GET /api/auth/me?peek=1 touched activity unexpectedly: %+v", meResp.Session)
	}

	touchMeRec := doReq(env.srv, http.MethodGet, "/api/auth/me", "", bearer)
	_ = json.Unmarshal(touchMeRec.Body.Bytes(), &meResp)
	t1 := env.clock.Now()
	if !meResp.Session.LastActivityAt.Equal(t1) || meResp.Session.RemainingSeconds != 360 {
		t.Fatalf("GET /api/auth/me did not touch activity: %+v", meResp.Session)
	}

	// 5. Extend during grace window
	env.clock.Advance(330 * time.Second)
	t2 := env.clock.Now()
	extRec := doReq(env.srv, http.MethodPost, "/api/auth/extend", "", bearer)
	if extRec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/extend status = %d (body=%s)", extRec.Code, extRec.Body.String())
	}
	_ = json.Unmarshal(extRec.Body.Bytes(), &meResp)
	if !meResp.Session.LastActivityAt.Equal(t2) || meResp.Session.RemainingSeconds != 360 {
		t.Fatalf("POST /api/auth/extend failed to reset window: %+v", meResp.Session)
	}

	// 6. Session expiration via cookie clears cookie (Max-Age=0) and returns 401 SESSION_EXPIRED
	env.clock.Advance(361 * time.Second)
	expRec := doReq(env.srv, http.MethodGet, "/api/auth/session", "", nil, cookie)
	if expRec.Code != http.StatusUnauthorized {
		t.Fatalf("expired session status = %d, want 401", expRec.Code)
	}
	_ = json.Unmarshal(expRec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != domain.CodeSessionExpired {
		t.Fatalf("expired session code = %q, want SESSION_EXPIRED", errEnv.Error.Code)
	}
	cleared := findCookie(expRec.Result(), SessionCookieName)
	if cleared == nil || cleared.MaxAge != -1 {
		t.Fatalf("expired cookie not cleared: %+v", cleared)
	}

	// 7. Logout revokes token, clears cookie, and subsequent use fails with 401 UNAUTHORIZED
	loginRec := doReq(env.srv, http.MethodPost, "/api/auth/login", `{"email":"examine","password":"password"}`, nil)
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &loginResp)
	loginCookie := findCookie(loginRec.Result(), SessionCookieName)

	logoutRec := doReq(env.srv, http.MethodPost, "/api/auth/logout", "", map[string]string{"X-Requested-With": "XMLHttpRequest"}, loginCookie)
	if logoutRec.Code != http.StatusOK || !strings.Contains(logoutRec.Body.String(), `"logged_out"`) {
		t.Fatalf("logout failed: status=%d body=%s", logoutRec.Code, logoutRec.Body.String())
	}
	if c := findCookie(logoutRec.Result(), SessionCookieName); c == nil || c.MaxAge != -1 {
		t.Fatalf("logout did not clear cookie: %+v", c)
	}

	reuseRec := doReq(env.srv, http.MethodGet, "/api/auth/me", "", map[string]string{"Authorization": "Bearer " + loginResp.Token})
	if reuseRec.Code != http.StatusUnauthorized {
		t.Fatalf("reused logged-out token status = %d, want 401", reuseRec.Code)
	}
}

func TestHTTPAPI_CSRFMatrix(t *testing.T) {
	env := newTestEnv(t, 0)

	loginRec := doReq(env.srv, http.MethodPost, "/api/auth/login", `{"email":"examine","password":"password"}`, nil)
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &loginResp)
	cookie := findCookie(loginRec.Result(), SessionCookieName)
	t0 := env.clock.Now()

	env.clock.Advance(60 * time.Second)

	// Cookie POST without CSRF header -> 403 FORBIDDEN (and MUST NOT touch last_activity_at)
	noCSRF := doReq(env.srv, http.MethodPost, "/api/auth/extend", "", nil, cookie)
	if noCSRF.Code != http.StatusForbidden {
		t.Fatalf("cookie POST without CSRF status = %d, want 403", noCSRF.Code)
	}
	var errEnv ErrorEnvelope
	_ = json.Unmarshal(noCSRF.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != domain.CodeForbidden {
		t.Fatalf("cookie POST without CSRF code = %q, want FORBIDDEN", errEnv.Error.Code)
	}

	// Verify last_activity_at was NOT touched by rejected CSRF request
	peekRec := doReq(env.srv, http.MethodGet, "/api/auth/session", "", nil, cookie)
	var sessResp struct {
		Session domain.SessionInfo `json:"session"`
	}
	_ = json.Unmarshal(peekRec.Body.Bytes(), &sessResp)
	if !sessResp.Session.LastActivityAt.Equal(t0) {
		t.Fatalf("rejected CSRF request mutated last_activity_at!")
	}

	// Cookie POST with X-Requested-With: XMLHttpRequest -> 200
	xhrRec := doReq(env.srv, http.MethodPost, "/api/auth/extend", "", map[string]string{"X-Requested-With": "XMLHttpRequest"}, cookie)
	if xhrRec.Code != http.StatusOK {
		t.Fatalf("cookie POST with X-Requested-With status = %d, want 200", xhrRec.Code)
	}

	// Cookie POST with X-Trello-Client: web -> 200
	clientRec := doReq(env.srv, http.MethodPost, "/api/auth/extend", "", map[string]string{"X-Trello-Client": "web"}, cookie)
	if clientRec.Code != http.StatusOK {
		t.Fatalf("cookie POST with X-Trello-Client status = %d, want 200", clientRec.Code)
	}

	// Cookie GET without CSRF header -> 200
	getRec := doReq(env.srv, http.MethodGet, "/api/auth/me", "", nil, cookie)
	if getRec.Code != http.StatusOK {
		t.Fatalf("cookie GET without CSRF status = %d, want 200", getRec.Code)
	}

	// Bearer POST without CSRF header -> 200
	bearerRec := doReq(env.srv, http.MethodPost, "/api/auth/extend", "", map[string]string{"Authorization": "Bearer " + loginResp.Token})
	if bearerRec.Code != http.StatusOK {
		t.Fatalf("bearer POST without CSRF status = %d, want 200", bearerRec.Code)
	}
}

func TestHTTPAPI_LoginRateLimiting(t *testing.T) {
	env := newTestEnv(t, 3)

	for i := range 3 {
		rec := doReq(env.srv, http.MethodPost, "/api/auth/login", `{"email":"examine","password":"wrong"}`, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i+1, rec.Code)
		}
	}

	limited := doReq(env.srv, http.MethodPost, "/api/auth/login", `{"email":"examine","password":"password"}`, nil)
	if limited.Code != http.StatusTooManyRequests {
		t.Fatalf("4th attempt status = %d, want 429", limited.Code)
	}
	if limited.Header().Get("Retry-After") == "" {
		t.Errorf("expected Retry-After header on 429 response")
	}
	var errEnv ErrorEnvelope
	_ = json.Unmarshal(limited.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != domain.CodeRateLimited {
		t.Fatalf("429 code = %q, want RATE_LIMITED", errEnv.Error.Code)
	}

	// Spoofing X-Forwarded-For / X-Real-IP MUST NOT bypass per-RemoteAddr rate limit
	spoofed := doReq(env.srv, http.MethodPost, "/api/auth/login", `{"email":"examine","password":"password"}`, map[string]string{
		"X-Forwarded-For": "1.2.3.4",
		"X-Real-IP":       "5.6.7.8",
	})
	if spoofed.Code != http.StatusTooManyRequests {
		t.Fatalf("spoofed XFF attempt status = %d, want 429", spoofed.Code)
	}
	var spoofEnv ErrorEnvelope
	_ = json.Unmarshal(spoofed.Body.Bytes(), &spoofEnv)
	if spoofEnv.Error.Code != domain.CodeRateLimited {
		t.Fatalf("spoofed XFF code = %q, want RATE_LIMITED", spoofEnv.Error.Code)
	}
}

func TestHTTPAPI_JSONDecodingAndSizeLimits(t *testing.T) {
	env := newTestEnv(t, 0)

	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{"malformed json", `{"email":`, http.StatusBadRequest, domain.CodeInvalidJSON},
		{"empty body", ``, http.StatusBadRequest, domain.CodeInvalidJSON},
		{"trailing garbage", `{"email":"a@b.co","password":"password"}{"extra":1}`, http.StatusBadRequest, domain.CodeInvalidJSON},
		{"oversized >1MiB", `{"email":"` + strings.Repeat("a", (1<<20)+100) + `"}`, http.StatusRequestEntityTooLarge, domain.CodePayloadTooLarge},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doReq(env.srv, http.MethodPost, "/api/auth/login", tc.body, nil)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			var errEnv ErrorEnvelope
			_ = json.Unmarshal(rec.Body.Bytes(), &errEnv)
			if errEnv.Error.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", errEnv.Error.Code, tc.wantCode)
			}
		})
	}
}

func TestHTTPAPI_PanicRecoveryAndUnknownAPIRoutes(t *testing.T) {
	panicReg := RouteRegistrarFunc(func(s *Server) {
		s.HandlePublic("GET /api/test-panic", func(w http.ResponseWriter, r *http.Request) {
			panic("secret internal db panic")
		})
	})
	env := newTestEnv(t, 0, panicReg)

	rec := doReq(env.srv, http.MethodGet, "/api/test-panic", "", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("panic status = %d, want 500", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "secret internal db panic") || strings.Contains(body, "goroutine") {
		t.Fatalf("panic response leaked internal details: %s", body)
	}
	if rec.Header().Get("X-Request-Id") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("panic response missing request ID or security headers")
	}
	var errEnv ErrorEnvelope
	_ = json.Unmarshal(rec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != domain.CodeInternalError || errEnv.Error.RequestID == "" {
		t.Fatalf("unexpected panic error envelope: %+v", errEnv)
	}

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/nonexistent"},
		{http.MethodPost, "/api/nonexistent"},
		{http.MethodGet, "/api"},
	} {
		r := doReq(env.srv, tc.method, tc.path, "", nil)
		if r.Code != http.StatusNotFound {
			t.Errorf("%s %s status = %d, want 404", tc.method, tc.path, r.Code)
		}
		if ct := r.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s %s Content-Type = %q, want JSON", tc.method, tc.path, ct)
		}
		var nf ErrorEnvelope
		if err := json.Unmarshal(r.Body.Bytes(), &nf); err != nil || nf.Error.Code != domain.CodeNotFound {
			t.Errorf("%s %s invalid 404 JSON envelope: %s", tc.method, tc.path, r.Body.String())
		}
	}
}

func TestHTTPAPI_StaticSPAServingAndDotSegmentBlocking(t *testing.T) {
	env := newTestEnv(t, 0)

	// Root serves index.html
	root := doReq(env.srv, http.MethodGet, "/", "", nil)
	if root.Code != http.StatusOK || root.Header().Get("Content-Type") != "text/html; charset=utf-8" || !bytes.Contains(root.Body.Bytes(), []byte("SPA")) {
		t.Fatalf("GET / unexpected response: code=%d ct=%q body=%s", root.Code, root.Header().Get("Content-Type"), root.Body.String())
	}

	// JS and CSS explicit MIME types
	js := doReq(env.srv, http.MethodGet, "/js/app.js", "", nil)
	if js.Code != http.StatusOK || js.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("GET /js/app.js unexpected: code=%d ct=%q", js.Code, js.Header().Get("Content-Type"))
	}
	css := doReq(env.srv, http.MethodGet, "/css/base.css", "", nil)
	if css.Code != http.StatusOK || css.Header().Get("Content-Type") != "text/css; charset=utf-8" {
		t.Fatalf("GET /css/base.css unexpected: code=%d ct=%q", css.Code, css.Header().Get("Content-Type"))
	}

	// Extensionless SPA route falls back to index.html
	spa := doReq(env.srv, http.MethodGet, "/boards/brd_123", "", nil)
	if spa.Code != http.StatusOK || spa.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("GET /boards/brd_123 unexpected: code=%d ct=%q", spa.Code, spa.Header().Get("Content-Type"))
	}

	// Missing asset with extension returns 404 (never index.html)
	for _, missing := range []string{"/js/does-not-exist.js", "/css/missing.css"} {
		rec := doReq(env.srv, http.MethodGet, missing, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", missing, rec.Code)
		}
	}

	// Dot-prefixed path segments MUST return 404 (never exposed, never fall back to index.html)
	for _, dotPath := range []string{"/css/.keep", "/js/.keep", "/.env", "/sub/.hidden/a.txt", "/sub/.hidden"} {
		rec := doReq(env.srv, http.MethodGet, dotPath, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404 (body=%q)", dotPath, rec.Code, rec.Body.String())
		}
	}

	// Non-GET/HEAD on static path returns 405 Method Not Allowed
	postRoot := doReq(env.srv, http.MethodPost, "/", "", nil)
	if postRoot.Code != http.StatusMethodNotAllowed || postRoot.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST / unexpected: code=%d allow=%q", postRoot.Code, postRoot.Header().Get("Allow"))
	}
}

func TestHTTPAPI_M2M3ExtensibilityHook(t *testing.T) {
	extReg := RouteRegistrarFunc(func(s *Server) {
		s.HandleProtected("GET /api/test-ext", func(w http.ResponseWriter, r *http.Request) {
			ac, ok := AuthFromContext(r.Context())
			if !ok {
				WriteError(w, r, domain.ErrUnauthorized(""))
				return
			}
			WriteJSON(w, http.StatusOK, map[string]any{
				"user_email":       ac.User.Email,
				"last_activity_at": ac.Session.LastActivityAt,
				"max_json":         s.MaxJSONBytes(),
				"max_upload":       s.MaxUploadBytes(),
			})
		})
	})

	env := newTestEnv(t, 0, extReg)

	// Unauthenticated -> 401
	unauth := doReq(env.srv, http.MethodGet, "/api/test-ext", "", nil)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/test-ext status = %d, want 401", unauth.Code)
	}

	// Authenticated -> 200 and touches last_activity_at
	loginRec := doReq(env.srv, http.MethodPost, "/api/auth/login", `{"email":"examine","password":"password"}`, nil)
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &loginResp)

	env.clock.Advance(45 * time.Second)
	expectedActivity := env.clock.Now()

	okRec := doReq(env.srv, http.MethodGet, "/api/test-ext", "", map[string]string{"Authorization": "Bearer " + loginResp.Token})
	if okRec.Code != http.StatusOK {
		t.Fatalf("authenticated /api/test-ext status = %d (body=%s)", okRec.Code, okRec.Body.String())
	}
	var payload struct {
		UserEmail      string    `json:"user_email"`
		LastActivityAt time.Time `json:"last_activity_at"`
		MaxJSON        int64     `json:"max_json"`
		MaxUpload      int64     `json:"max_upload"`
	}
	if err := json.Unmarshal(okRec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode ext payload: %v", err)
	}
	if payload.UserEmail != auth.DemoUserEmail || !payload.LastActivityAt.Equal(expectedActivity) || payload.MaxJSON != domain.MaxJSONBodyBytes || payload.MaxUpload != 5<<20 {
		t.Fatalf("unexpected ext payload: %+v", payload)
	}
}

func TestHTTPAPI_ExampleEmailAliasCollision(t *testing.T) {
	t.Run("seeded demo rejects example@example.com registration with 409 and allows all demo login aliases", func(t *testing.T) {
		env := newTestEnv(t, 0)

		reg := doReq(env.srv, http.MethodPost, "/api/auth/register", `{"email":"example@example.com","password":"mysecret123","name":"Alias"}`, nil)
		if reg.Code != http.StatusConflict {
			t.Fatalf("POST /api/auth/register example@example.com status = %d, want 409 (body=%s)", reg.Code, reg.Body.String())
		}
		var errEnv ErrorEnvelope
		if err := json.Unmarshal(reg.Body.Bytes(), &errEnv); err != nil || errEnv.Error.Code != domain.CodeEmailAlreadyExists {
			t.Fatalf("unexpected error envelope: %s", reg.Body.String())
		}

		for _, ident := range []string{"examine", "example@example.com", "examine@example.com"} {
			rec := doReq(env.srv, http.MethodPost, "/api/auth/login", fmt.Sprintf(`{"email":%q,"password":"password"}`, ident), nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("login(%q) status = %d, want 200 (body=%s)", ident, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("unseeded store allows registering and logging in as example@example.com", func(t *testing.T) {
		dir := t.TempDir()
		st, err := store.NewJSONStore(dir)
		if err != nil {
			t.Fatalf("NewJSONStore: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })

		hasher, err := auth.NewHasher(1000)
		if err != nil {
			t.Fatalf("NewHasher: %v", err)
		}
		clk := newTestClock(time.Date(2026, 12, 25, 0, 20, 0, 0, time.UTC))
		authSvc := auth.NewService(st, hasher, auth.Config{
			IdleWarning: 300 * time.Second,
			IdleGrace:   60 * time.Second,
			Clock:       clk.Now,
		})
		srv := NewServer(Options{
			AuthService: authSvc,
			Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
			Clock:       clk.Now,
		})

		reg := doReq(srv, http.MethodPost, "/api/auth/register", `{"email":"example@example.com","password":"secret123","name":"Real"}`, nil)
		if reg.Code != http.StatusCreated {
			t.Fatalf("register example@example.com without seed status = %d, want 201 (body=%s)", reg.Code, reg.Body.String())
		}

		login := doReq(srv, http.MethodPost, "/api/auth/login", `{"email":"example@example.com","password":"secret123"}`, nil)
		if login.Code != http.StatusOK {
			t.Fatalf("login example@example.com without seed status = %d, want 200 (body=%s)", login.Code, login.Body.String())
		}
		var resp struct {
			User auth.PublicUser `json:"user"`
		}
		if err := json.Unmarshal(login.Body.Bytes(), &resp); err != nil || resp.User.Email != "example@example.com" {
			t.Fatalf("unexpected login response: %s", login.Body.String())
		}
	})
}

func TestHTTPAPI_RawTraversalAndNonCanonicalPaths(t *testing.T) {
	env := newTestEnv(t, 0)
	ts := httptest.NewServer(env.srv)
	defer ts.Close()

	addr := ts.Listener.Addr().String()

	sendRaw := func(method, rawTarget string) *http.Response {
		t.Helper()
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatalf("dial %s: %v", addr, err)
		}
		defer conn.Close()

		reqText := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", method, rawTarget, addr)
		if _, err := io.WriteString(conn, reqText); err != nil {
			t.Fatalf("write raw request: %v", err)
		}
		resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: method})
		if err != nil {
			t.Fatalf("read raw response for %s %s: %v", method, rawTarget, err)
		}
		return resp
	}

	assertSecurityHeaders := func(t *testing.T, label string, h http.Header) {
		t.Helper()
		if h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: missing nosniff header", label)
		}
		if h.Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: missing X-Frame-Options: DENY", label)
		}
		if h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: missing Referrer-Policy: no-referrer", label)
		}
		if h.Get("Content-Security-Policy") != DefaultCSP {
			t.Errorf("%s: CSP mismatch: %q", label, h.Get("Content-Security-Policy"))
		}
	}

	staticCases := []struct {
		method string
		target string
	}{
		{http.MethodGet, "/../go.mod"},
		{http.MethodGet, "/css/../.keep"},
		{http.MethodGet, "/%2e%2e/go.mod"},
		{http.MethodGet, "//index.html"},
		{http.MethodGet, "/./index.html"},
	}
	for _, tc := range staticCases {
		resp := sendRaw(tc.method, tc.target)
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		label := tc.method + " " + tc.target
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404 (location=%q body=%q)", label, resp.StatusCode, resp.Header.Get("Location"), string(body))
		}
		if bytes.Contains(body, []byte("SPA")) || bytes.Contains(body, []byte("Moved Permanently")) {
			t.Errorf("%s leaked SPA or 301 HTML: %q", label, string(body))
		}
		assertSecurityHeaders(t, label, resp.Header)
	}

	apiCases := []struct {
		method string
		target string
	}{
		{http.MethodGet, "/api//unknown"},
		{http.MethodGet, "/api/../api/health"},
		{http.MethodPost, "/api//unknown"},
		{http.MethodPost, "/api/../api/health"},
		{http.MethodGet, "/api/./health"},
	}
	for _, tc := range apiCases {
		resp := sendRaw(tc.method, tc.target)
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		label := tc.method + " " + tc.target
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404 (location=%q body=%q)", label, resp.StatusCode, resp.Header.Get("Location"), string(body))
		}
		if ct := resp.Header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Errorf("%s Content-Type = %q, want application/json; charset=utf-8", label, ct)
		}
		var envErr ErrorEnvelope
		if err := json.Unmarshal(body, &envErr); err != nil || envErr.Error.Code != domain.CodeNotFound || !strings.HasPrefix(envErr.Error.RequestID, "req_") {
			t.Errorf("%s invalid JSON 404 ErrorEnvelope: %q", label, string(body))
		}
		assertSecurityHeaders(t, label, resp.Header)
	}
}

func TestHTTPAPI_CookieNotClearedOnTransient500(t *testing.T) {
	env := newTestEnv(t, 0)

	loginRec := doReq(env.srv, http.MethodPost, "/api/auth/login", `{"email":"examine","password":"password"}`, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login status = %d", loginRec.Code)
	}
	cookie := findCookie(loginRec.Result(), SessionCookieName)
	if cookie == nil {
		t.Fatalf("missing session cookie")
	}

	// Simulate transient storage failure (closed store -> 500 INTERNAL_ERROR)
	_ = env.store.Close()

	rec := doReq(env.srv, http.MethodGet, "/api/auth/session", "", nil, cookie)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body=%s)", rec.Code, rec.Body.String())
	}
	if cleared := findCookie(rec.Result(), SessionCookieName); cleared != nil {
		t.Fatalf("transient 500 error MUST NOT clear valid user cookie, got Set-Cookie: %+v", cleared)
	}
}
