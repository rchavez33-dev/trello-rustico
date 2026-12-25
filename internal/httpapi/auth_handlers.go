package httpapi

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"trello-rustico/internal/domain"
)

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) setSessionCookie(w http.ResponseWriter, rawToken string) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		MaxAge:   0, // browser session cookie; sliding expiry enforced server-side
		HttpOnly: true,
		Secure:   s.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1, // Go serializes as Max-Age=0 (immediate deletion)
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   s.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// clientIP extracts the remote IP from r.RemoteAddr only (never trusts spoofable X-Forwarded-For).
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"time":   s.clock().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req registerRequest
	if err := DecodeJSON(w, r, s.maxJSONBytes, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	res, err := s.auth.Register(req.Email, req.Password, req.Name)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	s.setSessionCookie(w, res.RawToken)
	WriteJSON(w, http.StatusCreated, res)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	// Rate-limit BEFORE JSON decoding or PBKDF2 hashing to protect CPU under brute-force.
	if s.rateLimiter != nil {
		if allowed, retryAfter := s.rateLimiter.Allow(clientIP(r)); !allowed {
			secs := int(math.Ceil(retryAfter.Seconds()))
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			WriteError(w, r, domain.ErrRateLimited("Demasiados intentos de inicio de sesión; inténtalo más tarde"))
			return
		}
	}

	var req loginRequest
	if err := DecodeJSON(w, r, s.maxJSONBytes, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	res, err := s.auth.Login(req.Email, req.Password)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	s.setSessionCookie(w, res.RawToken)
	WriteJSON(w, http.StatusOK, res)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ac, ok := AuthFromContext(r.Context())
	if !ok {
		WriteError(w, r, domain.ErrUnauthorized("Autenticación requerida"))
		return
	}

	if err := s.auth.Logout(ac.RawToken); err != nil {
		WriteError(w, r, err)
		return
	}

	s.clearSessionCookie(w)
	WriteJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ac, ok := AuthFromContext(r.Context())
	if !ok {
		WriteError(w, r, domain.ErrUnauthorized("Autenticación requerida"))
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"user":    ac.User,
		"session": ac.Session,
	})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ac, ok := AuthFromContext(r.Context())
	if !ok {
		WriteError(w, r, domain.ErrUnauthorized("Autenticación requerida"))
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"user":    ac.User,
		"session": ac.Session,
	})
}

func (s *Server) handleExtend(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ac, ok := AuthFromContext(r.Context())
	if !ok {
		WriteError(w, r, domain.ErrUnauthorized("Autenticación requerida"))
		return
	}

	user, sess, err := s.auth.Extend(ac.RawToken)
	if err != nil {
		if ac.ViaCookie {
			if appErr, ok := domain.AsAppError(err); ok && appErr.Status == http.StatusUnauthorized {
				s.clearSessionCookie(w)
			}
		}
		WriteError(w, r, err)
		return
	}

	WriteJSON(w, http.StatusOK, map[string]any{
		"user":    user,
		"session": sess,
	})
}

func (s *Server) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, domain.ErrNotFound("Ruta de API no encontrada"))
}
