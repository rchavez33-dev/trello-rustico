package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"trello-rustico/internal/auth"
	"trello-rustico/internal/domain"
)

const (
	defaultMaxJSONBytes   int64 = domain.MaxJSONBodyBytes // 1 MiB
	defaultMaxUploadBytes int64 = 5 << 20                 // 5 MiB
)

// RouteRegistrar allows feature milestones (M2 boards/columns/cards/links and
// M3 attachments/tasks/relations/filters) to mount routes on Server cleanly.
type RouteRegistrar interface {
	RegisterRoutes(s *Server)
}

// RouteRegistrarFunc adapts a plain function into a RouteRegistrar.
type RouteRegistrarFunc func(s *Server)

// RegisterRoutes calls f(s).
func (f RouteRegistrarFunc) RegisterRoutes(s *Server) { f(s) }

// Options configures the HTTP API server.
type Options struct {
	AuthService    *auth.Service
	RateLimiter    *auth.LoginRateLimiter // nil disables login rate limiting
	Logger         *slog.Logger           // nil defaults to slog.Default()
	Clock          func() time.Time       // nil defaults to time.Now().UTC
	StaticFS       fs.FS                  // embedded web/ FS; nil returns 404 for non-API routes
	CookieSecure   bool
	MaxJSONBytes   int64 // default 1 MiB
	MaxUploadBytes int64 // default 5 MiB (exposed for M3 attachment handlers)
	Registrars     []RouteRegistrar
}

// Server wires Go 1.24 ServeMux, middleware, auth/health endpoints, static SPA
// serving, and extensibility hooks for M2/M3 route modules.
type Server struct {
	mux            *http.ServeMux
	handler        http.Handler
	auth           *auth.Service
	rateLimiter    *auth.LoginRateLimiter
	logger         *slog.Logger
	clock          func() time.Time
	staticFS       fs.FS
	cookieSecure   bool
	maxJSONBytes   int64
	maxUploadBytes int64
}

// NewServer constructs and wires the HTTP server and global middleware chain.
func NewServer(opts Options) *Server {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	clock := opts.Clock
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	maxJSON := opts.MaxJSONBytes
	if maxJSON <= 0 {
		maxJSON = defaultMaxJSONBytes
	}
	maxUpload := opts.MaxUploadBytes
	if maxUpload <= 0 {
		maxUpload = defaultMaxUploadBytes
	}

	s := &Server{
		mux:            http.NewServeMux(),
		auth:           opts.AuthService,
		rateLimiter:    opts.RateLimiter,
		logger:         logger,
		clock:          clock,
		staticFS:       opts.StaticFS,
		cookieSecure:   opts.CookieSecure,
		maxJSONBytes:   maxJSON,
		maxUploadBytes: maxUpload,
	}

	// M1 core public and authentication endpoints
	s.HandlePublic("GET /api/health", s.handleHealth)
	s.HandlePublic("POST /api/auth/register", s.handleRegister)
	s.HandlePublic("POST /api/auth/login", s.handleLogin)
	s.HandleProtectedPeek("POST /api/auth/logout", s.handleLogout)
	s.HandleProtectedAutoPeek("GET /api/auth/me", s.handleMe)
	s.HandleProtectedPeek("GET /api/auth/session", s.handleSession)
	s.HandleProtectedPeek("POST /api/auth/extend", s.handleExtend)

	// Mount M2/M3 route registrars if provided
	for _, reg := range opts.Registrars {
		if reg != nil {
			reg.RegisterRoutes(s)
		}
	}

	// Guarantee JSON 404 for any unmatched /api or /api/* route (prevents 301 on /api)
	s.mux.HandleFunc("/api/", s.handleAPINotFound)
	s.mux.HandleFunc("/api", s.handleAPINotFound)

	// Methodless static/SPA fallback (handler enforces GET/HEAD)
	s.mux.Handle("/", s.staticHandler())

	// Compose global middleware stack (outermost -> innermost):
	// 1. Request ID -> 2. Panic Recovery -> 3. Structured Logging -> 4. Security Headers -> 5. Path Guard -> Mux
	var h http.Handler = s.mux
	h = s.pathGuardMiddleware(h)
	h = s.securityHeadersMiddleware(h)
	h = s.loggingMiddleware(h)
	h = s.recoveryMiddleware(h)
	h = s.requestIDMiddleware(h)
	s.handler = h

	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

// HandlePublic registers an unauthenticated route on the internal ServeMux.
func (s *Server) HandlePublic(pattern string, h http.HandlerFunc) {
	s.mux.HandleFunc(pattern, h)
}

// HandleProtected registers an authenticated route that updates last_activity_at (sliding window).
func (s *Server) HandleProtected(pattern string, h http.HandlerFunc) {
	s.mux.Handle(pattern, s.requireAuth(authModeTouch)(h))
}

// HandleProtectedPeek registers an authenticated route that checks session validity WITHOUT touching last_activity_at.
func (s *Server) HandleProtectedPeek(pattern string, h http.HandlerFunc) {
	s.mux.Handle(pattern, s.requireAuth(authModePeek)(h))
}

// HandleProtectedAutoPeek registers an authenticated route that touches unless ?peek=1 is present.
func (s *Server) HandleProtectedAutoPeek(pattern string, h http.HandlerFunc) {
	s.mux.Handle(pattern, s.requireAuth(authModeAutoPeek)(h))
}

// MaxJSONBytes returns the configured maximum JSON request body size in bytes.
func (s *Server) MaxJSONBytes() int64 { return s.maxJSONBytes }

// MaxUploadBytes returns the configured maximum image upload size in bytes.
func (s *Server) MaxUploadBytes() int64 { return s.maxUploadBytes }

// Logger returns the server's structured slog logger.
func (s *Server) Logger() *slog.Logger { return s.logger }

// Clock returns the server's clock function.
func (s *Server) Clock() func() time.Time { return s.clock }
