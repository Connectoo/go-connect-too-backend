package adminui

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/MustafaKheda/go-connect-too-backend/internal/modules/auth"
	"github.com/MustafaKheda/go-connect-too-backend/internal/modules/categories"
)

// sessionTTL is the cookie lifetime (mirrors the JWT TTL).
// Set from config at the handler level by the wiring code; for now we use a
// reasonable default, and the actual JWT exp is authoritative.
const sessionTTL = 15 * time.Minute

// --- data structs passed to templates ---

type loginData struct {
	CSRFToken string
	Email     string
	Error     string
}

type categoriesData struct {
	CSRFToken  string
	Categories []categories.CategoryResponse
	Error      string
}

type rowData struct {
	categories.CategoryResponse
}

type editRowData struct {
	categories.CategoryResponse
	Error string
}

type addFormData struct {
	CSRFToken string
	Error     string
}

// --- handlers ---

// loginForm renders GET /admin/ui/login.
func (h *Handler) loginForm(w http.ResponseWriter, _ *http.Request) {
	h.render(w, http.StatusOK, "login", loginData{})
}

// login handles POST /admin/ui/login.
func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.render(w, http.StatusBadRequest, "login", loginData{Error: "Invalid form data"})
		return
	}

	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")

	resp, err := h.auth.LoginAdmin(r.Context(), auth.LoginRequest{
		Email:    email,
		Password: password,
	})
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) ||
			errors.Is(err, auth.ErrUserInactive) ||
			errors.Is(err, auth.ErrValidation) {
			h.render(w, http.StatusOK, "login", loginData{
				Email: email,
				Error: "Invalid email or password",
			})
			return
		}
		h.log.Error("admin ui login error", slog.String("error", err.Error()))
		h.render(w, http.StatusInternalServerError, "login", loginData{
			Email: email,
			Error: "Something went wrong",
		})
		return
	}

	h.setSessionCookie(w, resp.Tokens.AccessToken, sessionTTL)

	// Both headers are safe to send: non-HTMX clients follow 303+Location;
	// HTMX clients follow HX-Redirect and ignore the Location.
	w.Header().Set("HX-Redirect", "/admin/ui/categories")
	http.Redirect(w, r, "/admin/ui/categories", http.StatusSeeOther)
}

// logout handles POST /admin/ui/logout.
func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	h.clearSessionCookie(w)
	h.clearCSRFCookie(w)
	redirect(w, r, "/admin/ui/login")
}

// listPage renders GET /admin/ui/categories with the full page.
func (h *Handler) listPage(w http.ResponseWriter, r *http.Request) {
	csrfToken, err := generateCSRFToken()
	if err != nil {
		h.log.Error("admin ui csrf token generation failed", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	h.setCSRFCookie(w, csrfToken, sessionTTL)

	cats, err := h.cats.ListAll(r.Context())
	if err != nil {
		h.log.Error("admin ui list categories error", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}

	h.render(w, http.StatusOK, "categories", categoriesData{
		CSRFToken:  csrfToken,
		Categories: cats,
	})
}

// create handles POST /admin/ui/categories.
func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		h.render(w, http.StatusBadRequest, "add_form", addFormData{Error: "Invalid form data"})
		return
	}

	name := r.FormValue("name")
	desc := r.FormValue("description")
	var descPtr *string
	if strings.TrimSpace(desc) != "" {
		descPtr = &desc
	}

	cat, err := h.cats.CreateCategory(r.Context(), categories.CreateCategoryRequest{
		Name:        name,
		Description: descPtr,
	})
	if err != nil {
		if errors.Is(err, categories.ErrValidation) || errors.Is(err, categories.ErrDuplicateName) {
			h.render(w, http.StatusOK, "add_form", addFormData{Error: err.Error()})
			return
		}
		h.log.Error("admin ui create category error", slog.String("error", err.Error()))
		h.render(w, http.StatusInternalServerError, "add_form", addFormData{Error: "Something went wrong"})
		return
	}

	h.render(w, http.StatusOK, "row", rowData{CategoryResponse: *cat})
}

// editForm handles GET /admin/ui/categories/{id}/edit.
func (h *Handler) editForm(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}

	cat, err := h.cats.GetCategory(r.Context(), id)
	if err != nil {
		if errors.Is(err, categories.ErrNotFound) {
			h.log.Info("admin ui category not found", slog.String("id", id.String()))
			w.Header().Set("HX-Reswap", "none")
			http.Error(w, "Category not found", http.StatusNotFound)
			return
		}
		h.log.Error("admin ui get category error", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}

	// Cancel button passes cancel=1 — render the plain row instead.
	if r.URL.Query().Get("cancel") == "1" {
		h.render(w, http.StatusOK, "row", rowData{CategoryResponse: *cat})
		return
	}

	h.render(w, http.StatusOK, "edit_row", editRowData{CategoryResponse: *cat})
}

// update handles PUT /admin/ui/categories/{id}.
func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}

	id, ok := h.parseID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}

	// Load current to preserve IsActive (UpdateCategory defaults to true
	// when IsActive is nil — we must not silently reactivate).
	current, err := h.cats.GetCategory(r.Context(), id)
	if err != nil {
		if errors.Is(err, categories.ErrNotFound) {
			h.log.Info("admin ui category not found for update", slog.String("id", id.String()))
			w.Header().Set("HX-Reswap", "none")
			http.Error(w, "Category not found", http.StatusNotFound)
			return
		}
		h.log.Error("admin ui get category for update error", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}

	if err := r.ParseForm(); err != nil {
		h.render(w, http.StatusBadRequest, "edit_row", editRowData{
			CategoryResponse: *current,
			Error:            "Invalid form data",
		})
		return
	}

	name := r.FormValue("name")
	desc := r.FormValue("description")
	var descPtr *string
	if strings.TrimSpace(desc) != "" {
		descPtr = &desc
	}

	updated, err := h.cats.UpdateCategory(r.Context(), id, categories.UpdateCategoryRequest{
		Name:        name,
		Description: descPtr,
		IsActive:    &current.IsActive,
	})
	if err != nil {
		if errors.Is(err, categories.ErrValidation) || errors.Is(err, categories.ErrDuplicateName) {
			h.render(w, http.StatusOK, "edit_row", editRowData{
				CategoryResponse: *current,
				Error:            err.Error(),
			})
			return
		}
		if errors.Is(err, categories.ErrNotFound) {
			w.Header().Set("HX-Reswap", "none")
			http.Error(w, "Category not found", http.StatusNotFound)
			return
		}
		h.log.Error("admin ui update category error", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}

	h.render(w, http.StatusOK, "row", rowData{CategoryResponse: *updated})
}

// delete handles DELETE /admin/ui/categories/{id} — soft deactivate via SetActive.
func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}

	id, ok := h.parseID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}

	cat, err := h.cats.SetActive(r.Context(), id, false)
	if err != nil {
		if errors.Is(err, categories.ErrNotFound) {
			h.log.Info("admin ui category not found for delete", slog.String("id", id.String()))
			w.Header().Set("HX-Reswap", "none")
			http.Error(w, "Category not found", http.StatusNotFound)
			return
		}
		h.log.Error("admin ui delete category error", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}

	h.render(w, http.StatusOK, "row", rowData{CategoryResponse: *cat})
}

// toggle handles POST /admin/ui/categories/{id}/toggle.
func (h *Handler) toggle(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}

	id, ok := h.parseID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}

	current, err := h.cats.GetCategory(r.Context(), id)
	if err != nil {
		if errors.Is(err, categories.ErrNotFound) {
			h.log.Info("admin ui category not found for toggle", slog.String("id", id.String()))
			w.Header().Set("HX-Reswap", "none")
			http.Error(w, "Category not found", http.StatusNotFound)
			return
		}
		h.log.Error("admin ui get category for toggle error", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}

	cat, err := h.cats.SetActive(r.Context(), id, !current.IsActive)
	if err != nil {
		if errors.Is(err, categories.ErrNotFound) {
			w.Header().Set("HX-Reswap", "none")
			http.Error(w, "Category not found", http.StatusNotFound)
			return
		}
		h.log.Error("admin ui toggle category error", slog.String("error", err.Error()))
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}

	h.render(w, http.StatusOK, "row", rowData{CategoryResponse: *cat})
}

// --- CSRF helpers ---

// requireCSRF compares the X-CSRF-Token header to the admin_csrf cookie.
// Returns true if the check passes; on failure it writes a 403 with
// HX-Refresh: true so HTMX reloads the page (which re-issues the token).
func (h *Handler) requireCSRF(w http.ResponseWriter, r *http.Request) bool {
	headerToken := r.Header.Get("X-CSRF-Token")
	cookie, err := r.Cookie(csrfCookieName)
	if err != nil || cookie.Value == "" || headerToken == "" {
		h.log.Info("admin ui CSRF check failed: missing token or cookie")
		w.Header().Set("HX-Refresh", "true")
		http.Error(w, "CSRF validation failed — please reload", http.StatusForbidden)
		return false
	}

	if subtle.ConstantTimeCompare([]byte(headerToken), []byte(cookie.Value)) != 1 {
		h.log.Info("admin ui CSRF check failed: token mismatch")
		w.Header().Set("HX-Refresh", "true")
		http.Error(w, "CSRF validation failed — please reload", http.StatusForbidden)
		return false
	}
	return true
}

// generateCSRFToken creates a 32-byte random token, base64url-encoded.
func generateCSRFToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// --- helpers ---

// parseID parses a UUID path parameter and writes a 400 + HX-Reswap:none on failure.
func (h *Handler) parseID(w http.ResponseWriter, raw string) (uuid.UUID, bool) {
	id, err := uuid.Parse(raw)
	if err != nil {
		w.Header().Set("HX-Reswap", "none")
		http.Error(w, "Invalid category id", http.StatusBadRequest)
		return uuid.Nil, false
	}
	return id, true
}
