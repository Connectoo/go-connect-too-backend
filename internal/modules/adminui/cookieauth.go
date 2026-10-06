package adminui

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/MustafaKheda/go-connect-too-backend/internal/modules/users"
	"github.com/MustafaKheda/go-connect-too-backend/internal/shared/middleware"
)

const (
	sessionCookieName = "admin_session"
	csrfCookieName    = "admin_csrf"
	cookiePath        = "/admin/ui"
)

// setSessionCookie writes the JWT into a secure HttpOnly cookie.
func (h *Handler) setSessionCookie(w http.ResponseWriter, token string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     cookiePath,
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secureCookie,
	})
}

// clearSessionCookie removes the session cookie.
func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     cookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secureCookie,
	})
}

// setCSRFCookie writes the non-HttpOnly CSRF token cookie.
func (h *Handler) setCSRFCookie(w http.ResponseWriter, token string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    token,
		Path:     cookiePath,
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secureCookie,
	})
}

// clearCSRFCookie removes the CSRF cookie.
func (h *Handler) clearCSRFCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    "",
		Path:     cookiePath,
		MaxAge:   -1,
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secureCookie,
	})
}

// redirect sends a 303 redirect for regular requests and HX-Redirect for HTMX
// requests (HTMX ignores Location on partial swaps).
func redirect(w http.ResponseWriter, r *http.Request, target string) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// RequireAdminCookie is a middleware that validates the session cookie JWT and
// ensures the caller has the admin role. On failure it redirects to the login
// page (never emits JSON).
func (h *Handler) RequireAdminCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			h.log.Debug("admin ui: missing session cookie")
			redirect(w, r, "/admin/ui/login")
			return
		}

		claims, err := h.tokens.ParseAccessToken(cookie.Value)
		if err != nil {
			h.log.Debug("admin ui: invalid session token", slog.String("error", err.Error()))
			h.clearSessionCookie(w)
			redirect(w, r, "/admin/ui/login")
			return
		}

		if claims.Role != users.RoleAdmin {
			h.log.Debug("admin ui: non-admin role", slog.String("role", claims.Role))
			h.clearSessionCookie(w)
			redirect(w, r, "/admin/ui/login")
			return
		}

		ctx := context.WithValue(r.Context(), middleware.ContextKeyUserID, claims.UserID)
		ctx = context.WithValue(ctx, middleware.ContextKeyRole, claims.Role)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
