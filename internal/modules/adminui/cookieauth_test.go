package adminui

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/MustafaKheda/go-connect-too-backend/internal/shared/middleware"
	"github.com/MustafaKheda/go-connect-too-backend/internal/shared/security"
)

func TestRequireAdminCookie(t *testing.T) {
	secret := "test-secret-for-middleware-tests"
	normalTM := security.NewTokenManager(secret, 15*time.Minute)
	// shortTM uses a negative TTL so the token is already expired at generation time.
	shortTM := security.NewTokenManager(secret, -1*time.Second)

	adminID := uuid.New()
	adminToken, _, _ := normalTM.GenerateAccessToken(adminID, "admin")
	customerToken, _, _ := normalTM.GenerateAccessToken(uuid.New(), "customer")
	expiredToken, _, _ := shortTM.GenerateAccessToken(uuid.New(), "admin")

	// Build a handler that uses normalTM for validation.
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	h, err := NewHandler(&mockCatService{}, &mockAuth{}, normalTM, log, false)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}

	// sentinel: the next handler writes "OK" with the user id.
	sentinel := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid, _ := middleware.UserIDFromContext(r.Context())
		role, _ := r.Context().Value(middleware.ContextKeyRole).(string)
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "OK uid=%s role=%s", uid, role)
	})

	guarded := h.RequireAdminCookie(sentinel)

	tests := []struct {
		name           string
		cookie         *http.Cookie
		htmx           bool
		wantStatus     int
		wantLocation   string
		wantHXRedirect string
		wantBody       string // substring in body
		wantClear      bool   // Set-Cookie clearing admin_session
	}{
		{
			name:         "no cookie -> redirect",
			cookie:       nil,
			wantStatus:   http.StatusSeeOther,
			wantLocation: "/admin/ui/login",
		},
		{
			name:         "empty cookie -> redirect",
			cookie:       &http.Cookie{Name: sessionCookieName, Value: ""},
			wantStatus:   http.StatusSeeOther,
			wantLocation: "/admin/ui/login",
		},
		{
			name:       "garbage cookie -> redirect + clear",
			cookie:     &http.Cookie{Name: sessionCookieName, Value: "not.a.jwt"},
			wantStatus: http.StatusSeeOther,
			wantClear:  true,
		},
		{
			name:       "expired token -> redirect + clear",
			cookie:     &http.Cookie{Name: sessionCookieName, Value: expiredToken},
			wantStatus: http.StatusSeeOther,
			wantClear:  true,
		},
		{
			name:       "customer role -> redirect + clear",
			cookie:     &http.Cookie{Name: sessionCookieName, Value: customerToken},
			wantStatus: http.StatusSeeOther,
			wantClear:  true,
		},
		{
			name:       "valid admin -> next runs",
			cookie:     &http.Cookie{Name: sessionCookieName, Value: adminToken},
			wantStatus: http.StatusOK,
			wantBody:   fmt.Sprintf("OK uid=%s role=admin", adminID),
		},
		{
			name:           "no cookie + HTMX -> 200 + HX-Redirect",
			cookie:         nil,
			htmx:           true,
			wantStatus:     http.StatusOK,
			wantHXRedirect: "/admin/ui/login",
		},
		{
			name:           "garbage cookie + HTMX -> 200 + HX-Redirect + clear",
			cookie:         &http.Cookie{Name: sessionCookieName, Value: "bad"},
			htmx:           true,
			wantStatus:     http.StatusOK,
			wantHXRedirect: "/admin/ui/login",
			wantClear:      true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/admin/ui/categories", nil)
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			if tc.htmx {
				req.Header.Set("HX-Request", "true")
			}
			rec := httptest.NewRecorder()

			guarded.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantLocation != "" {
				if loc := rec.Header().Get("Location"); loc != tc.wantLocation {
					t.Fatalf("Location = %q, want %q", loc, tc.wantLocation)
				}
			}
			if tc.wantHXRedirect != "" {
				if hx := rec.Header().Get("HX-Redirect"); hx != tc.wantHXRedirect {
					t.Fatalf("HX-Redirect = %q, want %q", hx, tc.wantHXRedirect)
				}
			}
			if tc.wantBody != "" {
				body := rec.Body.String()
				if body != tc.wantBody {
					t.Fatalf("body = %q, want %q", body, tc.wantBody)
				}
			}
			if tc.wantClear {
				found := false
				for _, c := range rec.Result().Cookies() {
					if c.Name == sessionCookieName && (c.MaxAge == -1 || c.MaxAge == 0) {
						found = true
					}
				}
				if !found {
					t.Error("expected Set-Cookie clearing admin_session, not found")
				}
			}
		})
	}
}
