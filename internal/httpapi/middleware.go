package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"trello-rustico/internal/auth"
	"trello-rustico/internal/domain"
)

const (
	// SessionCookieName is the HTTP cookie carrying the session token.
	SessionCookieName = "trello_session"

	// DefaultCSP is the global Content-Security-Policy header applied to all responses.
	// M3 attachment serving overrides this to "default-src 'none'".
	DefaultCSP = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' blob: data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"
)

type ctxKeyRequestID struct{}
type ctxKeyAuth struct{}

type authMode int

const (
	authModeTouch authMode = iota
	authModePeek
	authModeAutoPeek
)

// AuthContext carries authenticated user and session information on request context.
type AuthContext struct {
	User      auth.PublicUser
	Session   domain.SessionInfo
	RawToken  string
	ViaCookie bool
}

// RequestIDFromContext returns the request ID attached by requestIDMiddleware, if any.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(ctxKeyRequestID{}).(string); ok {
		return v
	}
	return ""
}

// AuthFromContext returns the authenticated AuthContext attached by requireAuth, if any.
func AuthFromContext(ctx context.Context) (*AuthContext, bool) {
	if ctx == nil {
		return nil, false
	}
	ac, ok := ctx.Value(ctxKeyAuth{}).(*AuthContext)
	return ac, ok && ac != nil
}

var reqIDFallback atomic.Uint64

func generateRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		n := reqIDFallback.Add(1)
		return fmt.Sprintf("req_%016x", n)
	}
	return "req_" + hex.EncodeToString(b[:])
}

func applySecurityHeaders(h http.Header) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", DefaultCSP)
}

func (s *Server) requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := generateRequestID()
		w.Header().Set("X-Request-Id", reqID)
		ctx := context.WithValue(r.Context(), ctxKeyRequestID{}, reqID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				reqID := RequestIDFromContext(r.Context())
				s.logger.Error(
					"http panic recovered",
					"request_id", reqID,
					"method", r.Method,
					"path", r.URL.Path,
					"panic", fmt.Sprint(rec),
					"stack", string(debug.Stack()),
				)
				applySecurityHeaders(w.Header())
				WriteError(w, r, domain.ErrInternal(fmt.Errorf("panic: %v", rec)))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusResponseWriter struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (w *statusResponseWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *statusResponseWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += n
	return n, err
}

func (w *statusResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (s *Server) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusResponseWriter{
			ResponseWriter: w,
			status:         http.StatusOK,
		}
		next.ServeHTTP(sw, r)
		dur := time.Since(start)
		s.logger.Info(
			"http request",
			"request_id", RequestIDFromContext(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"bytes", sw.bytes,
			"duration_ms", dur.Milliseconds(),
		)
	})
}

func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		applySecurityHeaders(w.Header())
		next.ServeHTTP(w, r)
	})
}

func hasNonCanonicalOrTraversalPath(p string) bool {
	if p == "" {
		return false
	}
	if strings.Contains(p, "//") {
		return true
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

func isAPIPath(p string) bool {
	return p == "/api" || strings.HasPrefix(p, "/api/")
}

// pathGuardMiddleware runs strictly before ServeMux so raw traversal and
// non-canonical paths (containing //, ., or ..) return 404 (or JSON 404
// ErrorEnvelope for /api*) instead of ServeMux's 301 Moved Permanently HTML.
func (s *Server) pathGuardMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bad := hasNonCanonicalOrTraversalPath(r.URL.Path) ||
			(r.URL.RawPath != "" && hasNonCanonicalOrTraversalPath(r.URL.RawPath))
		if bad {
			if isAPIPath(r.URL.Path) || (r.URL.RawPath != "" && isAPIPath(r.URL.RawPath)) {
				s.handleAPINotFound(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func hasValidCSRFHeader(r *http.Request) bool {
	if r.Header.Get("X-Requested-With") == "XMLHttpRequest" {
		return true
	}
	if r.Header.Get("X-Trello-Client") == "web" {
		return true
	}
	return false
}

func (s *Server) requireAuth(mode authMode) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.auth == nil {
				WriteError(w, r, domain.ErrInternal(fmt.Errorf("auth service not configured")))
				return
			}

			var (
				rawToken  string
				hasBearer bool
				viaCookie bool
			)

			// Step 1: Extract token — Authorization: Bearer takes precedence over cookie.
			authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
			if authHeader != "" {
				if len(authHeader) < 7 || !strings.EqualFold(authHeader[:7], "bearer ") {
					WriteError(w, r, domain.ErrUnauthorized("Esquema de autorización inválido"))
					return
				}
				rawToken = strings.TrimSpace(authHeader[7:])
				if rawToken == "" {
					WriteError(w, r, domain.ErrUnauthorized("Token de autorización vacío"))
					return
				}
				hasBearer = true
			} else if c, err := r.Cookie(SessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
				rawToken = strings.TrimSpace(c.Value)
				viaCookie = true
			}

			if rawToken == "" {
				WriteError(w, r, domain.ErrUnauthorized("Autenticación requerida"))
				return
			}

			// Step 2: CSRF check BEFORE Authenticate so rejected requests cannot touch last_activity_at.
			if viaCookie && !hasBearer && isMutatingMethod(r.Method) {
				if !hasValidCSRFHeader(r) {
					WriteError(w, r, domain.ErrForbidden("Cabecera CSRF requerida para mutaciones con cookie"))
					return
				}
			}

			// Step 3: Determine sliding touch vs passive peek.
			var touch bool
			switch mode {
			case authModeTouch:
				touch = true
			case authModePeek:
				touch = false
			case authModeAutoPeek:
				touch = r.URL.Query().Get("peek") != "1"
			}

			// Step 4: Authenticate against auth.Service.
			user, sess, err := s.auth.Authenticate(rawToken, touch)
			if err != nil {
				appErr, isAppErr := domain.AsAppError(err)
				if viaCookie {
					if isAppErr && appErr.Status == http.StatusUnauthorized {
						s.clearSessionCookie(w)
					}
				} else if _, cookieErr := r.Cookie(SessionCookieName); cookieErr == nil {
					if isAppErr && appErr.Code == domain.CodeSessionExpired {
						s.clearSessionCookie(w)
					}
				}
				WriteError(w, r, err)
				return
			}

			// Step 5: Attach AuthContext and proceed.
			ac := &AuthContext{
				User:      *user,
				Session:   *sess,
				RawToken:  rawToken,
				ViaCookie: viaCookie,
			}
			ctx := context.WithValue(r.Context(), ctxKeyAuth{}, ac)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
