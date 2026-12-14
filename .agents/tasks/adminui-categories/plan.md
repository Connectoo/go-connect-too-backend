# Implementation Plan — HTMX Category Admin Panel

Source design: `.agents/tasks/adminui-categories/design.md` (APPROVED, `design-review.json`).
This plan sequences that design faithfully; it does not re-decide architecture.

## Context (verified against the codebase)

- `categories.Service` (internal/modules/categories/service.go) today exposes: `ListActive(ctx) ([]CategoryResponse, error)`, `CreateCategory(ctx, CreateCategoryRequest) (*CategoryResponse, error)`, `UpdateCategory(ctx, uuid.UUID, UpdateCategoryRequest) (*CategoryResponse, error)`, `DeleteCategory(ctx, uuid.UUID) error`. `UpdateCategory` defaults `IsActive` to `true` when `req.IsActive == nil` — the edit flow MUST pass the current value through.
- `CategoryStore` interface methods: `ListActive`, `Create`, `GetByID`, `Update`, `Delete`. `CountActive` is NOT on the interface — it exists only on `*Repository` (admin_repository.go) and as a helper on the mock.
- `categories.CreateCategoryRequest` / `UpdateCategoryRequest`: `{Name string; Description *string; IsActive *bool}`. `CategoryResponse`: `{ID uuid.UUID; Name string; Description *string; IsActive bool; CreatedAt, UpdatedAt string}`.
- `auth.Service.LoginAdmin(ctx, auth.LoginRequest) (*auth.AuthResponse, error)` exists (service.go line 164). `auth.LoginRequest{Email, Password string}`. `AuthResponse.Tokens` is `auth.TokenPair`; the JWT is `AuthResponse.Tokens.AccessToken`. Credential failures surface as `auth.ErrInvalidCredentials` / `auth.ErrUserInactive` / `auth.ErrValidation`.
- `security.TokenManager.ParseAccessToken(string) (*AccessClaims, error)`; `AccessClaims{UserID uuid.UUID; Role string; jwt.RegisteredClaims}`; HS256. Constructor `security.NewTokenManager(secret string, ttl time.Duration)`.
- `middleware.ContextKeyUserID` / `middleware.ContextKeyRole` (unexported `contextKey` type; the constants are exported). The cookie middleware mirrors `middleware.Authenticate` but reads a cookie and redirects.
- `users.RoleAdmin == "admin"` (internal/modules/users/model.go).
- `config.Config` has `AppEnv string` (default `"development"`, prod marker `"production"`), `JWTAccessSecret string`, `JWTAccessTTL time.Duration`.
- `internal/app/server.go`: `NewServer(cfg *config.Config, log *slog.Logger, db Pinger, sqlDB *sql.DB) *Server` returns only `*Server`. Locals `tokenManager`, `categorySvc`, `authSvc` already exist. The `/api/v1` group is mounted via `s.router.Route("/api/v1", ...)`.
- `internal/app/docs.go` uses `//go:embed spec/openapi.yaml` — mirror this embed style for templates.
- OpenAPI/route test (`internal/app/routes_openapi_test.go`): `collectRoutes(srv.router, "/api/v1")` filters to patterns starting with `/api/v1` only, and skips `/docs`. Mounting `/admin/ui` at the ROOT router keeps both `TestMountedRoutesMatchExpected` and `TestOpenAPICoversExpectedRoutes` green with NO edits to `expected_routes.go` or `spec/openapi.yaml`. Do NOT mount `/admin/ui` under `/api/v1`.

Module path prefix: `github.com/MustafaKheda/go-connect-too-backend`.

Build/test commands (from AGENTS.md): `make fmt` (gofmt), `go build ./...`, `go test ./...` (or `make test`). Tests must use `net/http/httptest`, no live DB.

---

# Implementation Plan

- [ ] 1. Add `ListAll` to the categories store + service.
      Add `ListAll(ctx context.Context) ([]Category, error)` to the `CategoryStore` interface in `internal/modules/categories/service.go`, add `Service.ListAll(ctx) ([]CategoryResponse, error)` mirroring `ListActive` (map each `Category` via `toCategoryResponse`), and implement `Repository.ListAll` in `internal/modules/categories/repository.go` as `SELECT ` + `categoryColumns` + ` FROM categories ORDER BY is_active DESC, name ASC`, returning `[]Category{}` (not nil) when empty — matching the existing `ListActive` nil-guard.
      Files: internal/modules/categories/service.go, internal/modules/categories/repository.go
      Verify: `go build ./internal/modules/categories/...` compiles (the mock is updated in step 4, so `go test` for this package comes after step 4).

- [ ] 2. Add `SetActive` to the categories store + service.
      Add `SetActive(ctx context.Context, id uuid.UUID, active bool, at time.Time) (*Category, error)` to the `CategoryStore` interface in `service.go`, add `Service.SetActive(ctx, id uuid.UUID, active bool) (*CategoryResponse, error)` that calls the store with `s.now()` and maps the result via `toCategoryResponse` (pass `ErrNotFound` straight through), and implement `Repository.SetActive` in `internal/modules/categories/admin_repository.go` as `UPDATE categories SET is_active = $2, updated_at = $3 WHERE id = $1 RETURNING ` + `categoryColumns`, scanning via `scanCategory` and mapping `sql.ErrNoRows` -> `ErrNotFound` (follow the existing `Repository.Update` error-mapping pattern).
      Files: internal/modules/categories/service.go, internal/modules/categories/admin_repository.go
      Verify: `go build ./internal/modules/categories/...` compiles.

- [ ] 3. Add `GetCategory` to the service.
      Add `Service.GetCategory(ctx, id uuid.UUID) (*CategoryResponse, error)` to `service.go` that calls the store's existing `GetByID` and maps the result via `toCategoryResponse`, returning `ErrNotFound` unchanged. No interface change (`GetByID` is already on `CategoryStore`).
      Files: internal/modules/categories/service.go
      Verify: `go build ./internal/modules/categories/...` compiles.

- [ ] 4. Update the categories mock store to the new interface and make `byName` the single source of truth.
      In `internal/modules/categories/service_test.go`, refactor `mockCategoryStore` so `byName map[string]*Category` is the ONLY backing store (drop the separate `active []Category` slice). Rewrite `Create` to only write `byName`; make `GetByID` return a copy from `byName`; make `Update`/`Delete`/the new `SetActive` write the mutated value back into `byName` under the name key (so subsequent reads observe the change). Derive `ListActive` (filter `IsActive`), the new `ListAll`, `CountActive` (helper, not interface), and `GetByID` from `byName`. In `ListAll`, collect map values into a slice and sort by `is_active DESC, name ASC` to mirror `Repository.ListAll`'s `ORDER BY` (otherwise map-iteration order makes `ListAll` tests flaky). Implement the new `ListAll` and `SetActive(ctx, id, active, at)` mock methods. Keep the existing `TestService_ListActive`/`CreateCategory`/`duplicateName` tests passing (adjust the `TestService_ListActive` setup that currently assigns `store.active` to seed `byName` instead).
      Files: internal/modules/categories/service_test.go
      Verify: `go test ./internal/modules/categories/...` — all existing tests still pass.

- [ ] 5. Add service-level tests for the three new categories methods.
      In `internal/modules/categories/service_test.go`, add table-driven tests: `Service.ListAll` returns both active and inactive rows (and in `is_active DESC, name ASC` order); `Service.GetCategory` returns the row when found and `ErrNotFound` when missing; `Service.SetActive` flips the flag (true->false and false->true) and returns `ErrNotFound` on a missing id. Pure-logic, no DB.
      Files: internal/modules/categories/service_test.go
      Verify: `go test ./internal/modules/categories/...` — new tests pass.

- [ ] 6. Create the adminui templates.
      Create `internal/modules/adminui/templates/` with: `layout.html` (full HTML document; `<head>` with Pico.css `<link>` + HTMX 1.9.x `<script>` from CDN, a `<meta name="csrf-token" content="{{.CSRFToken}}">`, and an inline `htmx:configRequest` script that adds the `X-CSRF-Token` header from that meta tag; a `{{block "content" .}}{{end}}`); `login.html` (defines `content`: email+password form posting to `/admin/ui/login`, renders an optional `.Error`, never echoes the password); `categories.html` (defines `content`: `<table id="categories">` with `<tbody id="rows">` ranging over `.Categories` and invoking the `row` template per item, plus an add-category form with `hx-post="/admin/ui/categories" hx-target="#rows" hx-swap="beforeend"`); `_row.html` (defines `row`: a `<tr id="cat-{{.ID}}">` showing name/description/active state, with edit (`hx-get="/admin/ui/categories/{{.ID}}/edit" hx-target="#cat-{{.ID}}" hx-swap="outerHTML"`), toggle (`hx-post=".../toggle"`), and delete (`hx-delete="/admin/ui/categories/{{.ID}}" hx-confirm="Deactivate this category?"`) controls; show an "Activate" affordance when inactive, "Deactivate" when active); `_edit_row.html` (defines `edit_row`: an editable `<tr>` with name/description inputs — `value="{{.Name}}"` — Save `hx-put=".../{{.ID}}"` and Cancel `hx-get` back to the plain row); `_form_errors.html` (defines `add_form`: the add form re-rendered with `.Error`). HARD RULE: no `template.HTML`/`template.JS`/`template.URL` on any user value; the only trusted raw strings are the fixed CDN URLs.
      Files: internal/modules/adminui/templates/layout.html, internal/modules/adminui/templates/login.html, internal/modules/adminui/templates/categories.html, internal/modules/adminui/templates/_row.html, internal/modules/adminui/templates/_edit_row.html, internal/modules/adminui/templates/_form_errors.html
      Verify: files exist; parsing is exercised by step 7's `NewHandler` test (`go test ./internal/modules/adminui/...`).

- [ ] 7. Create render.go: embed templates and build the handler + its interfaces.
      In `internal/modules/adminui/render.go`, add `//go:embed templates/*.html` into an `embed.FS` (mirroring docs.go's embed style), parse once with `template.New("").Funcs(funcs).ParseFS(embedFS, "templates/*.html")`, and provide a fragment render helper that executes a named template into a `bytes.Buffer` first, sets `Content-Type: text/html; charset=utf-8`, then copies to the `ResponseWriter` (a mid-render error yields a clean logged 500, not a half-written 200). Define the local narrow interfaces `CategoryService` (methods `ListAll`, `GetCategory`, `CreateCategory`, `UpdateCategory`, `SetActive` — note: NO `DeleteCategory`) and `AdminAuthenticator` (method `LoginAdmin(ctx, auth.LoginRequest) (*auth.AuthResponse, error)`). Define `Handler` holding `cats CategoryService`, `auth AdminAuthenticator`, `tokens *security.TokenManager`, `log *slog.Logger`, parsed `*template.Template`, and `secureCookie bool`. Add `NewHandler(cats, auth, tokens, log, secureCookie) (*Handler, error)` (parses templates, returns parse error) and `MustNewHandler(...) *Handler` (wraps `NewHandler`, panics on error).
      Files: internal/modules/adminui/render.go
      Verify: `go build ./internal/modules/adminui/...` compiles.

- [ ] 8. Create cookieauth.go: the session cookie helpers and the `RequireAdminCookie` guard.
      In `internal/modules/adminui/cookieauth.go` add: cookie write/clear helpers for cookie name `admin_session` — set with `HttpOnly: true`, `SameSite: http.SameSiteLaxMode`, `Secure: h.secureCookie`, `Path: "/admin/ui"`, `MaxAge: int(ttl.Seconds())` (explicit `.Seconds()` conversion — assigning a `time.Duration` directly would be nanoseconds); clear with the SAME name/path/flags and `MaxAge: -1` (Go serializes this to `Max-Age=0`). Add `(h *Handler) RequireAdminCookie(next http.Handler) http.Handler` that: (1) reads `admin_session`, missing/empty -> redirect; (2) `h.tokens.ParseAccessToken(value)`, error (incl. expired) -> clear cookie + redirect; (3) `claims.Role != users.RoleAdmin` -> clear cookie + redirect; (4) on success stash `claims.UserID`/`claims.Role` in context under `middleware.ContextKeyUserID`/`middleware.ContextKeyRole`, call `next`. "Redirect" = if header `HX-Request: true` set `HX-Redirect: /admin/ui/login` and write `200` empty body, else `303 See Other` with `Location: /admin/ui/login`. Log guard failures at debug.
      Files: internal/modules/adminui/cookieauth.go
      Verify: `go build ./internal/modules/adminui/...` compiles.

- [ ] 9. Create handler.go: the HTTP handlers.
      In `internal/modules/adminui/handler.go` implement thin handlers, all returning HTML (never JSON), all data work via `h.cats`/`h.auth`:
      - `loginForm` (GET): render `login.html` layout, no error.
      - `login` (POST): `r.ParseForm()`, build `auth.LoginRequest{Email, Password}`, call `h.auth.LoginAdmin`. Success -> write `admin_session` cookie with `resp.Tokens.AccessToken`, respond `303` + `Location: /admin/ui/categories` AND set `HX-Redirect: /admin/ui/categories`. Failure (`ErrInvalidCredentials`/`ErrUserInactive`/`ErrValidation`) -> re-render login with generic "Invalid email or password", `200`, password not echoed. Unexpected error -> log internal error, render "Something went wrong", `500`.
      - `logout` (POST): clear `admin_session` (MaxAge -1), redirect to `/admin/ui/login` (303 or `HX-Redirect`).
      - `listPage` (GET): generate a 32-byte base64url CSRF token (`crypto/rand`), set non-HttpOnly `admin_csrf` cookie (attributes per step 11), call `h.cats.ListAll`, render full `layout.html`+`categories.html` with the categories and the CSRF token (seeds the first `admin_csrf` so the first mutation is protected).
      - `create` (POST): CSRF check (step 11), `r.ParseForm()`, call `CreateCategory`; success -> render `row` fragment `200`; `ErrValidation`/`ErrDuplicateName` -> render `add_form` with the message `200`.
      - `editForm` (GET): parse `{id}` (`uuid.Parse` fail -> `400` "Invalid category id" + `HX-Reswap: none`), `GetCategory` (`ErrNotFound` -> `404` + `HX-Reswap: none`), render `edit_row` fragment `200`.
      - `update` (PUT): CSRF check, parse `{id}` (fail -> `400`+`HX-Reswap: none`), FIRST `GetCategory` to load current (`ErrNotFound` -> `404`+`HX-Reswap: none`), then `UpdateCategory` with `UpdateCategoryRequest{Name, Description, IsActive: &current.IsActive}` to preserve active state; success -> `row` fragment `200`; validation/duplicate -> `edit_row` with message `200`.
      - `delete` (DELETE): CSRF check, parse `{id}` (fail -> `400`+`HX-Reswap: none`), call `h.cats.SetActive(ctx, id, false)` (NOT a DeleteCategory — the interface has none); success -> render the now-inactive `row` fragment `200`; `ErrNotFound` -> `404`+`HX-Reswap: none`.
      - `toggle` (POST): CSRF check, parse `{id}`, `GetCategory` to read current, call `SetActive(ctx, id, !current.IsActive)`; success -> `row` fragment `200`; `ErrNotFound` at either step -> `404`+`HX-Reswap: none`.
      Error mapping: `ErrValidation`/`ErrDuplicateName` recoverable (form re-render, not logged); id-scoped `ErrNotFound` -> `404`+`HX-Reswap: none` (logged info); any other error -> log wrapped internal error, generic "Something went wrong" `500` (never render internal text/credentials/JWT).
      Files: internal/modules/adminui/handler.go
      Verify: `go build ./internal/modules/adminui/...` compiles.

- [ ] 10. Create routes.go: mount the /admin/ui group.
      In `internal/modules/adminui/routes.go` add `RegisterRoutes(r chi.Router, h *Handler)` that calls `r.Route("/admin/ui", ...)` with: unguarded `GET /login` (loginForm), `POST /login` (login), `POST /logout` (logout); and a guarded `r.Group` using `r.Use(h.RequireAdminCookie)` for `GET /categories` (listPage), `POST /categories` (create), `GET /categories/{id}/edit` (editForm), `PUT /categories/{id}` (update), `DELETE /categories/{id}` (delete), `POST /categories/{id}/toggle` (toggle).
      Files: internal/modules/adminui/routes.go
      Verify: `go build ./internal/modules/adminui/...` compiles.

- [ ] 11. Implement the double-submit CSRF check.
      In the adminui package (a small `requireCSRF` helper on `*Handler`, or a tiny middleware applied to the mutating handlers), compare the `X-CSRF-Token` request header to the `admin_csrf` cookie with `subtle.ConstantTimeCompare`; absent/mismatch -> `403` short HTML + `HX-Refresh: true` (forces an HTMX full reload that re-runs `listPage` and reissues the token), logged at info. The `admin_csrf` cookie (set in `listPage`, step 9) uses: `Name: "admin_csrf"`, `Path: "/admin/ui"`, `SameSite: http.SameSiteLaxMode`, `Secure: h.secureCookie`, `HttpOnly: false`, `MaxAge: int(ttl.Seconds())` (same TTL as the session cookie). The login POST is exempt from the CSRF check.
      Files: internal/modules/adminui/handler.go (and/or cookieauth.go)
      Verify: `go build ./internal/modules/adminui/...` compiles; the CSRF 403 case is asserted by step 13's handler tests.

- [ ] 12. Wire adminui into server.go.
      In `internal/app/server.go`, after `tokenManager`, `categorySvc`, and `authSvc` are built, add `adminUIHandler := adminui.MustNewHandler(categorySvc, authSvc, tokenManager, log, cfg.AppEnv == "production")` and mount it on the ROOT router (sibling of `/api/v1`, not inside it): `adminui.RegisterRoutes(s.router, adminUIHandler)`. Add the `adminui` import. Include a code comment at the mount site stating `/admin/ui` is deliberately outside `/api/v1` and excluded from the OpenAPI contract so a future contributor does not add it to `expected_routes.go`/the spec. `NewServer`'s signature stays `*Server` (no error).
      Files: internal/app/server.go
      Verify: `go build ./...` compiles; `go test ./internal/app/...` — `TestMountedRoutesMatchExpected` and `TestOpenAPICoversExpectedRoutes` still pass with NO change to expected_routes.go or spec/openapi.yaml.

- [ ] 13. Add adminui handler tests (httptest, mocked services, no DB).
      Create `internal/modules/adminui/handler_test.go` with a mock `CategoryService` (records the method invoked and the request/args it received, returns configurable rows/errors) and a mock `AdminAuthenticator`. Call `NewHandler(...)` directly and assert no parse error. Use a real `security.NewTokenManager(secret, ttl)` to mint cookies. Cases: GET /admin/ui/categories with a valid admin cookie + mock returning one active and one inactive category -> `200`, HTML `Content-Type`, body contains both names, the add form, and `hx-post="/admin/ui/categories"`; unauthenticated GET /admin/ui/categories -> `303` to `/admin/ui/login` (the required redirect case); POST /admin/ui/login (mock returns token) -> `303`/`HX-Redirect` to the list + `Set-Cookie: admin_session=...; HttpOnly`; POST /admin/ui/login (mock returns `auth.ErrInvalidCredentials`) -> `200`, generic error, no Set-Cookie, password not echoed; POST /admin/ui/categories success with valid CSRF header+cookie -> `200`, body a single `<tr>` with the new name; POST /admin/ui/categories mock `ErrValidation` -> `200`, add form with the error; PUT /admin/ui/categories/{id} on a category whose current `IsActive` is false (mock `GetCategory` returns inactive) -> assert the recorded `UpdateCategory` request carries `IsActive == false` and the returned `<tr>` renders inactive ("Activate" affordance); XSS test — create a category named `<script>alert(1)</script>` -> body contains `&lt;script&gt;`, not the raw tag, and the escaped form appears inside an attribute value when the edit-row fragment renders; CSRF test — mutating POST with missing/mismatched `X-CSRF-Token` -> `403`; DELETE /admin/ui/categories/{id} with valid CSRF -> asserts the handler called `SetActive` (not DeleteCategory) with `active == false`, `200`, inactive `<tr>` with "Activate"; a second case: `SetActive` returns `ErrNotFound` -> `404` + `HX-Reswap: none`; editForm not-found (`GetCategory` -> `ErrNotFound`) -> `404` + `HX-Reswap: none`, and malformed id -> `400` + `HX-Reswap: none`; POST /admin/ui/logout -> redirect to login + `Set-Cookie` clearing `admin_session` carrying `Max-Age=0` and `Path=/admin/ui`.
      Files: internal/modules/adminui/handler_test.go
      Verify: `go test ./internal/modules/adminui/...` — all handler tests pass.

- [ ] 14. Add adminui cookie-auth middleware tests.
      Create `internal/modules/adminui/cookieauth_test.go`, table-driven over `RequireAdminCookie` using a real `security.NewTokenManager(secret, ttl)` to mint tokens: no cookie -> `303` to `/admin/ui/login` (and `HX-Redirect` set when `HX-Request: true`); garbage/invalid-signature cookie -> redirect + `Set-Cookie` clearing `admin_session`; expired token (sign with a past `exp` via a short/negative TTL manager) -> redirect + clear; valid non-admin token (role `customer`) -> redirect + clear; valid admin token -> `next` runs (assert a sentinel `200` body) and the context carries the user id and role under `middleware.ContextKeyUserID`/`middleware.ContextKeyRole`.
      Files: internal/modules/adminui/cookieauth_test.go
      Verify: `go test ./internal/modules/adminui/...` — all middleware tests pass.

- [ ] 15. Final verification across the repo.
      Run `make fmt` (gofmt clean), `go build ./...`, and `go test ./...`.
      Files: none (verification only)
      Verify: `make fmt` leaves no diff; `go build ./...` green; `go test ./...` green — specifically `internal/app/routes_openapi_test.go` unchanged and passing, `internal/modules/categories/...` passing with the extended mock, and the new `internal/modules/adminui/...` tests passing.

## Notes / assumptions

- `/admin/ui` is mounted at the root router (not under `/api/v1`) so the two OpenAPI/route tests stay green with no edits to `expected_routes.go` or `spec/openapi.yaml` — this is the design's decisive routing decision (design §6, §10), verified against `collectRoutes`'s `/api/v1` prefix filter.
- The UI's "delete" is a soft-deactivate rendered back to the client, so it calls `SetActive(ctx, id, false)` (returns the refreshed row), NOT `categories.Service.DeleteCategory` (returns only `error`). `DeleteCategory` is intentionally absent from the `CategoryService` interface and remains the JSON API's delete path, unchanged.
- Steps 1–3 extend `CategoryStore`, which breaks the mock's compile; step 4 updates the mock in the same change set, so run the categories package tests only after step 4. Order 1→2→3→4 keeps the production code buildable (`go build ./internal/modules/categories/...`) at each step; the package's `go test` becomes green at step 4.
- `cfg.JWTAccessTTL` is a `time.Duration`; cookie `MaxAge` is seconds — always use `int(ttl.Seconds())`.
- No new Go module dependency is added; HTMX + Pico.css load from CDN tags in `layout.html`.
```
