package adminui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"log/slog"
	"os"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/MustafaKheda/go-connect-too-backend/internal/modules/auth"
	"github.com/MustafaKheda/go-connect-too-backend/internal/modules/categories"
	"github.com/MustafaKheda/go-connect-too-backend/internal/shared/security"
)

// --- mock CategoryService ---

type mockCatService struct {
	listAllResult []categories.CategoryResponse
	listAllErr    error

	getCategoryResult *categories.CategoryResponse
	getCategoryErr    error

	createResult *categories.CategoryResponse
	createErr    error

	updateResult *categories.CategoryResponse
	updateErr    error
	// updateReq records the last UpdateCategory call.
	updateReq *categories.UpdateCategoryRequest

	setActiveResult *categories.CategoryResponse
	setActiveErr    error
	// setActiveCalled records whether SetActive was called.
	setActiveCalled bool
	setActiveActive *bool
}

func (m *mockCatService) ListAll(_ context.Context) ([]categories.CategoryResponse, error) {
	return m.listAllResult, m.listAllErr
}

func (m *mockCatService) GetCategory(_ context.Context, _ uuid.UUID) (*categories.CategoryResponse, error) {
	return m.getCategoryResult, m.getCategoryErr
}

func (m *mockCatService) CreateCategory(_ context.Context, _ categories.CreateCategoryRequest) (*categories.CategoryResponse, error) {
	return m.createResult, m.createErr
}

func (m *mockCatService) UpdateCategory(_ context.Context, _ uuid.UUID, req categories.UpdateCategoryRequest) (*categories.CategoryResponse, error) {
	m.updateReq = &req
	return m.updateResult, m.updateErr
}

func (m *mockCatService) SetActive(_ context.Context, _ uuid.UUID, active bool) (*categories.CategoryResponse, error) {
	m.setActiveCalled = true
	m.setActiveActive = &active
	return m.setActiveResult, m.setActiveErr
}

// --- mock AdminAuthenticator ---

type mockAuth struct {
	loginResult *auth.AuthResponse
	loginErr    error
}

func (m *mockAuth) LoginAdmin(_ context.Context, _ auth.LoginRequest) (*auth.AuthResponse, error) {
	return m.loginResult, m.loginErr
}

// --- test helpers ---

var (
	testSecret = "test-secret-for-admin-ui-handler-tests"
	testTTL    = 15 * time.Minute
	testLog    = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
)

func testTokenManager() *security.TokenManager {
	return security.NewTokenManager(testSecret, testTTL)
}

func newTestHandler(t *testing.T, cats *mockCatService, authn *mockAuth) *Handler {
	t.Helper()
	tm := testTokenManager()
	h, err := NewHandler(cats, authn, tm, testLog, false)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	return h
}

func adminCookie(t *testing.T) *http.Cookie {
	t.Helper()
	tm := testTokenManager()
	token, _, err := tm.GenerateAccessToken(uuid.New(), "admin")
	if err != nil {
		t.Fatalf("GenerateAccessToken error = %v", err)
	}
	return &http.Cookie{Name: sessionCookieName, Value: token, Path: cookiePath}
}

func csrfPair(t *testing.T) (string, *http.Cookie) {
	t.Helper()
	token, err := generateCSRFToken()
	if err != nil {
		t.Fatalf("csrf token error = %v", err)
	}
	return token, &http.Cookie{Name: csrfCookieName, Value: token, Path: cookiePath}
}

// routerWith wires the handler into a chi router so URL params resolve.
func routerWith(h *Handler) chi.Router {
	r := chi.NewRouter()
	RegisterRoutes(r, h)
	return r
}

// --- tests ---

func TestNewHandler_parsesTemplates(t *testing.T) {
	tm := testTokenManager()
	_, err := NewHandler(&mockCatService{}, &mockAuth{}, tm, testLog, false)
	if err != nil {
		t.Fatalf("NewHandler() returned parse error: %v", err)
	}
}

func TestGETCategories_authenticated(t *testing.T) {
	cats := &mockCatService{
		listAllResult: []categories.CategoryResponse{
			{ID: uuid.New(), Name: "Plumbing", IsActive: true},
			{ID: uuid.New(), Name: "Inactive Cat", IsActive: false},
		},
	}
	h := newTestHandler(t, cats, &mockAuth{})
	r := routerWith(h)

	req := httptest.NewRequest(http.MethodGet, "/admin/ui/categories", nil)
	req.AddCookie(adminCookie(t))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Plumbing") {
		t.Error("body does not contain Plumbing")
	}
	if !strings.Contains(body, "Inactive Cat") {
		t.Error("body does not contain Inactive Cat")
	}
	if !strings.Contains(body, `hx-post="/admin/ui/categories"`) {
		t.Error("body does not contain add form hx-post")
	}
}

func TestGETCategories_unauthenticated_redirects(t *testing.T) {
	h := newTestHandler(t, &mockCatService{}, &mockAuth{})
	r := routerWith(h)

	req := httptest.NewRequest(http.MethodGet, "/admin/ui/categories", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d (303)", rec.Code, http.StatusSeeOther)
	}
	loc := rec.Header().Get("Location")
	if loc != "/admin/ui/login" {
		t.Fatalf("Location = %q, want /admin/ui/login", loc)
	}
}

func TestPOSTLogin_success(t *testing.T) {
	tm := testTokenManager()
	token, _, _ := tm.GenerateAccessToken(uuid.New(), "admin")
	authn := &mockAuth{
		loginResult: &auth.AuthResponse{
			Tokens: auth.TokenPair{AccessToken: token},
		},
	}
	h := newTestHandler(t, &mockCatService{}, authn)
	r := routerWith(h)

	form := url.Values{"email": {"admin@test.com"}, "password": {"secret123"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/ui/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/admin/ui/categories" {
		t.Fatalf("Location = %q, want /admin/ui/categories", loc)
	}
	if hx := rec.Header().Get("HX-Redirect"); hx != "/admin/ui/categories" {
		t.Fatalf("HX-Redirect = %q, want /admin/ui/categories", hx)
	}
	// Check Set-Cookie contains admin_session and HttpOnly.
	setCookie := rec.Header().Get("Set-Cookie")
	if !strings.Contains(setCookie, "admin_session=") {
		t.Error("missing admin_session cookie")
	}
	if !strings.Contains(setCookie, "HttpOnly") {
		t.Error("admin_session cookie missing HttpOnly")
	}
}

func TestPOSTLogin_invalidCredentials(t *testing.T) {
	authn := &mockAuth{loginErr: auth.ErrInvalidCredentials}
	h := newTestHandler(t, &mockCatService{}, authn)
	r := routerWith(h)

	form := url.Values{"email": {"wrong@test.com"}, "password": {"bad"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/ui/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Invalid email or password") {
		t.Error("body does not contain generic error message")
	}
	// Must not echo the password.
	if strings.Contains(body, "bad") {
		t.Error("body echoes the submitted password")
	}
	// Must not set a session cookie.
	for _, h := range rec.Result().Cookies() {
		if h.Name == sessionCookieName {
			t.Error("session cookie set on failed login")
		}
	}
}

func TestPOSTCategories_createSuccess(t *testing.T) {
	catID := uuid.New()
	cats := &mockCatService{
		createResult: &categories.CategoryResponse{
			ID: catID, Name: "New Cat", IsActive: true,
		},
	}
	h := newTestHandler(t, cats, &mockAuth{})
	r := routerWith(h)

	csrfToken, csrfCookie := csrfPair(t)
	form := url.Values{"name": {"New Cat"}, "description": {"Desc"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/ui/categories", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", csrfToken)
	req.AddCookie(adminCookie(t))
	req.AddCookie(csrfCookie)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<tr") {
		t.Error("response is not a <tr> fragment")
	}
	if !strings.Contains(body, "New Cat") {
		t.Error("response does not contain category name")
	}
}

func TestPOSTCategories_validationError(t *testing.T) {
	cats := &mockCatService{createErr: categories.ErrValidation}
	h := newTestHandler(t, cats, &mockAuth{})
	r := routerWith(h)

	csrfToken, csrfCookie := csrfPair(t)
	form := url.Values{"name": {""}}
	req := httptest.NewRequest(http.MethodPost, "/admin/ui/categories", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", csrfToken)
	req.AddCookie(adminCookie(t))
	req.AddCookie(csrfCookie)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "validation error") {
		t.Error("response does not contain the validation error")
	}
}

func TestPUTCategories_preservesActiveState(t *testing.T) {
	catID := uuid.New()
	desc := "Old desc"
	cats := &mockCatService{
		getCategoryResult: &categories.CategoryResponse{
			ID: catID, Name: "Old", Description: &desc, IsActive: false,
		},
		updateResult: &categories.CategoryResponse{
			ID: catID, Name: "New Name", IsActive: false,
		},
	}
	h := newTestHandler(t, cats, &mockAuth{})
	r := routerWith(h)

	csrfToken, csrfCookie := csrfPair(t)
	form := url.Values{"name": {"New Name"}, "description": {"New desc"}}
	req := httptest.NewRequest(http.MethodPut, "/admin/ui/categories/"+catID.String(), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", csrfToken)
	req.AddCookie(adminCookie(t))
	req.AddCookie(csrfCookie)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	// Assert the recorded UpdateCategory preserves IsActive == false.
	if cats.updateReq == nil {
		t.Fatal("UpdateCategory was not called")
	}
	if cats.updateReq.IsActive == nil || *cats.updateReq.IsActive != false {
		t.Fatalf("IsActive = %v, want false (preserve inactive state)", cats.updateReq.IsActive)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Activate") {
		t.Error("response does not show Activate affordance for inactive category")
	}
}

func TestXSS_createCategory(t *testing.T) {
	xssName := `<script>alert(1)</script>`
	catID := uuid.New()
	cats := &mockCatService{
		createResult: &categories.CategoryResponse{
			ID: catID, Name: xssName, IsActive: true,
		},
	}
	h := newTestHandler(t, cats, &mockAuth{})
	r := routerWith(h)

	csrfToken, csrfCookie := csrfPair(t)
	form := url.Values{"name": {xssName}}
	req := httptest.NewRequest(http.MethodPost, "/admin/ui/categories", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", csrfToken)
	req.AddCookie(adminCookie(t))
	req.AddCookie(csrfCookie)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	body := rec.Body.String()
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Error("body contains raw <script> tag (XSS)")
	}
	if !strings.Contains(body, "&lt;script&gt;") {
		t.Error("body does not contain escaped &lt;script&gt;")
	}
}

func TestXSS_editRow_attributeContext(t *testing.T) {
	xssName := `<script>alert(1)</script>`
	catID := uuid.New()
	cats := &mockCatService{
		getCategoryResult: &categories.CategoryResponse{
			ID: catID, Name: xssName, IsActive: true,
		},
	}
	h := newTestHandler(t, cats, &mockAuth{})
	r := routerWith(h)

	req := httptest.NewRequest(http.MethodGet, "/admin/ui/categories/"+catID.String()+"/edit", nil)
	req.AddCookie(adminCookie(t))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	body := rec.Body.String()
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Error("edit_row body contains raw <script> tag (XSS)")
	}
	// Verify attribute-context escaping (value="...").
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("edit_row body missing attribute-context escaped form, got:\n%s", body)
	}
}

func TestCSRF_missingToken(t *testing.T) {
	h := newTestHandler(t, &mockCatService{}, &mockAuth{})
	r := routerWith(h)

	form := url.Values{"name": {"Test"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/ui/categories", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(adminCookie(t))
	// No CSRF header or cookie.
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestCSRF_mismatchedToken(t *testing.T) {
	h := newTestHandler(t, &mockCatService{}, &mockAuth{})
	r := routerWith(h)

	_, csrfCookie := csrfPair(t)
	form := url.Values{"name": {"Test"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/ui/categories", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", "wrong-token")
	req.AddCookie(adminCookie(t))
	req.AddCookie(csrfCookie)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestDELETECategory_callsSetActive(t *testing.T) {
	catID := uuid.New()
	cats := &mockCatService{
		setActiveResult: &categories.CategoryResponse{
			ID: catID, Name: "DeactivatedCat", IsActive: false,
		},
	}
	h := newTestHandler(t, cats, &mockAuth{})
	r := routerWith(h)

	csrfToken, csrfCookie := csrfPair(t)
	req := httptest.NewRequest(http.MethodDelete, "/admin/ui/categories/"+catID.String(), nil)
	req.Header.Set("X-CSRF-Token", csrfToken)
	req.AddCookie(adminCookie(t))
	req.AddCookie(csrfCookie)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !cats.setActiveCalled {
		t.Fatal("SetActive was not called")
	}
	if cats.setActiveActive == nil || *cats.setActiveActive != false {
		t.Fatalf("SetActive active = %v, want false", cats.setActiveActive)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Activate") {
		t.Error("body does not show Activate affordance for deactivated row")
	}
}

func TestDELETECategory_notFound(t *testing.T) {
	catID := uuid.New()
	cats := &mockCatService{setActiveErr: categories.ErrNotFound}
	h := newTestHandler(t, cats, &mockAuth{})
	r := routerWith(h)

	csrfToken, csrfCookie := csrfPair(t)
	req := httptest.NewRequest(http.MethodDelete, "/admin/ui/categories/"+catID.String(), nil)
	req.Header.Set("X-CSRF-Token", csrfToken)
	req.AddCookie(adminCookie(t))
	req.AddCookie(csrfCookie)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if rec.Header().Get("HX-Reswap") != "none" {
		t.Error("missing HX-Reswap: none header")
	}
}

func TestEditForm_notFound(t *testing.T) {
	catID := uuid.New()
	cats := &mockCatService{getCategoryErr: categories.ErrNotFound}
	h := newTestHandler(t, cats, &mockAuth{})
	r := routerWith(h)

	req := httptest.NewRequest(http.MethodGet, "/admin/ui/categories/"+catID.String()+"/edit", nil)
	req.AddCookie(adminCookie(t))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if rec.Header().Get("HX-Reswap") != "none" {
		t.Error("missing HX-Reswap: none header")
	}
}

func TestEditForm_malformedID(t *testing.T) {
	h := newTestHandler(t, &mockCatService{}, &mockAuth{})
	r := routerWith(h)

	req := httptest.NewRequest(http.MethodGet, "/admin/ui/categories/not-a-uuid/edit", nil)
	req.AddCookie(adminCookie(t))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if rec.Header().Get("HX-Reswap") != "none" {
		t.Error("missing HX-Reswap: none header")
	}
}

func TestPOSTLogout_clearsCookie(t *testing.T) {
	h := newTestHandler(t, &mockCatService{}, &mockAuth{})
	r := routerWith(h)

	req := httptest.NewRequest(http.MethodPost, "/admin/ui/logout", nil)
	req.AddCookie(adminCookie(t))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/admin/ui/login" {
		t.Fatalf("Location = %q, want /admin/ui/login", loc)
	}

	// Check Set-Cookie clears admin_session with Max-Age=0 and Path=/admin/ui.
	found := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			found = true
			if c.MaxAge != -1 && c.MaxAge != 0 {
				// Go serializes MaxAge: -1 as Max-Age=0 on the wire, so accept both.
				t.Fatalf("MaxAge = %d, want -1 or 0", c.MaxAge)
			}
			if c.Path != cookiePath {
				t.Fatalf("Path = %q, want %q", c.Path, cookiePath)
			}
		}
	}
	if !found {
		t.Error("Set-Cookie for admin_session not found in logout response")
	}
}
