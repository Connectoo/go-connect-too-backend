package adminui

import (
	"bytes"
	"context"
	"embed"
	"html/template"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/MustafaKheda/go-connect-too-backend/internal/modules/auth"
	"github.com/MustafaKheda/go-connect-too-backend/internal/modules/categories"
	"github.com/MustafaKheda/go-connect-too-backend/internal/shared/security"
)

//go:embed templates/*.html
var templatesFS embed.FS

// CategoryService is the narrow slice of the categories service the admin UI uses.
// NOTE: there is deliberately no DeleteCategory here — the UI "delete" is a soft
// deactivate rendered back to the client via SetActive, which returns the row.
type CategoryService interface {
	ListAll(ctx context.Context) ([]categories.CategoryResponse, error)
	GetCategory(ctx context.Context, id uuid.UUID) (*categories.CategoryResponse, error)
	CreateCategory(ctx context.Context, req categories.CreateCategoryRequest) (*categories.CategoryResponse, error)
	UpdateCategory(ctx context.Context, id uuid.UUID, req categories.UpdateCategoryRequest) (*categories.CategoryResponse, error)
	SetActive(ctx context.Context, id uuid.UUID, active bool) (*categories.CategoryResponse, error)
}

// AdminAuthenticator verifies admin credentials and issues the session JWT.
type AdminAuthenticator interface {
	LoginAdmin(ctx context.Context, req auth.LoginRequest) (*auth.AuthResponse, error)
}

// Handler serves the HTMX category admin panel.
type Handler struct {
	cats         CategoryService
	auth         AdminAuthenticator
	tokens       *security.TokenManager
	log          *slog.Logger
	tmpl         *template.Template
	secureCookie bool
}

// NewHandler parses the embedded templates and builds the admin UI handler.
// It returns the parse error so callers (and tests) can fail fast.
func NewHandler(cats CategoryService, authn AdminAuthenticator, tokens *security.TokenManager, log *slog.Logger, secureCookie bool) (*Handler, error) {
	funcs := template.FuncMap{
		// deref safely renders a *string in auto-escaped (text/attribute) context.
		"deref": func(s *string) string {
			if s == nil {
				return ""
			}
			return *s
		},
	}

	tmpl, err := template.New("").Funcs(funcs).ParseFS(templatesFS, "templates/*.html")
	if err != nil {
		return nil, err
	}

	return &Handler{
		cats:         cats,
		auth:         authn,
		tokens:       tokens,
		log:          log,
		tmpl:         tmpl,
		secureCookie: secureCookie,
	}, nil
}

// MustNewHandler wraps NewHandler and panics on a template parse error. Because
// the templates are compiled-in, a parse failure is a build/dev-time bug caught
// by the handler test, never a runtime condition in a shipped binary.
func MustNewHandler(cats CategoryService, authn AdminAuthenticator, tokens *security.TokenManager, log *slog.Logger, secureCookie bool) *Handler {
	h, err := NewHandler(cats, authn, tokens, log, secureCookie)
	if err != nil {
		panic(err)
	}
	return h
}

// render executes a named template into a buffer first, so a mid-render error
// yields a clean 500 instead of a half-written 200.
func (h *Handler) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		h.log.Error("admin ui render failed", slog.String("template", name), slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}
