# Admin UI — Categories (HTMX server-rendered admin panel)

## 1. Summary

Add a browser-accessible, server-rendered admin panel to the existing Go modular-monolith
backend that lets an admin fully manage service categories: list all categories (active and
inactive) in a table, create a category, edit name/description, delete (soft-deactivate) with
a confirm prompt, and toggle active state. The page uses HTMX so individual interactions swap
HTML **fragments** (a table body, a single `<tr>`, an inline edit form) without full-page
reloads. The new HTML handlers return HTML, never JSON, and perform **all** data work through
the existing `categories.Service`.

This feature introduces two cross-cutting concerns the backend does not have today (it is
JSON-API only):

1. **Server-side HTML rendering** — Go stdlib `html/template`, templates embedded with
   `//go:embed`, HTMX + Pico.css pulled from CDNs.
2. **Cookie-session auth** — a login page that verifies admin credentials via the existing
   `auth.Service.LoginAdmin`, stores the JWT it already issues (via the shared
   `security.TokenManager`) in an `HttpOnly` cookie, and a new cookie-reading middleware that
   guards the HTML routes and requires `RoleAdmin`.

Everything lives in a new module `internal/modules/adminui/`. No microservices, no new
templating/web-framework dependency, no change to the existing JSON API auth.

**Technology stack (locked once approved):** Go stdlib `html/template`; `chi` v5 router
(already in use); `github.com/golang-jwt/jwt/v5` via the existing `security.TokenManager`;
`github.com/google/uuid`; HTMX `1.9.x` and Pico.css `v2` loaded from CDN `<script>`/`<link>`
tags; `embed.FS` for templates. No new Go module dependencies are added.

## 2. Scope / Goals

In scope (single page `/admin/ui/categories` plus a login page):

- `GET /admin/ui/login` — render login form.
- `POST /admin/ui/login` — verify admin credentials, set session cookie, redirect to the list.
- `POST /admin/ui/logout` — clear the cookie, redirect to login.
- `GET /admin/ui/categories` — full page: categories table (all rows) + "add category" form.
- `POST /admin/ui/categories` — create; returns the new `<tr>` fragment (or form with errors).
- `GET  /admin/ui/categories/{id}/edit` — returns the inline edit-form fragment for one row.
- `PUT  /admin/ui/categories/{id}` — update name/description; returns the refreshed `<tr>`.
- `DELETE /admin/ui/categories/{id}` — soft-deactivate; returns the refreshed `<tr>` (now
  marked inactive) so the row stays visible and can be re-activated.
- `POST /admin/ui/categories/{id}/toggle` — flip `is_active`; returns the refreshed `<tr>`.

Out of scope: all other marketplace entities, the map/zone/coord features from earlier in the
conversation, pagination/search on the categories list (the dataset is small; add later if
needed), user management UI, password reset UI, "remember me", refresh-token rotation for the
cookie session (the cookie holds a short-lived access token; admin re-logs in on expiry).

## 3. Reuse — what already exists (do NOT reimplement)

- `internal/modules/categories/`:
  - `model.go` — `Category{ID uuid.UUID, Name string, Description *string, IsActive bool, CreatedAt, UpdatedAt time.Time}`.
  - `dto.go` — `CreateCategoryRequest`, `UpdateCategoryRequest`, `CategoryResponse`.
  - `service.go` — `Service` with `ListActive(ctx) ([]CategoryResponse, error)`,
    `CreateCategory(ctx, CreateCategoryRequest) (*CategoryResponse, error)`,
    `UpdateCategory(ctx, uuid.UUID, UpdateCategoryRequest) (*CategoryResponse, error)`,
    `DeleteCategory(ctx, uuid.UUID) error`. Validation + `now()` live here.
  - `errors.go` — `ErrValidation`, `ErrDuplicateName`, `ErrNotFound`.
  - `repository.go` / `admin_repository.go` — `ListActive`, `Create`, `GetByID`, `Update`
    (upsert of name/description/is_active + updated_at), `Delete` (soft-deactivate),
    `CountActive`. `Delete` sets `is_active = false`; it does not remove the row.
- `internal/modules/auth/` — `Service.LoginAdmin(ctx, LoginRequest) (*AuthResponse, error)`.
  `LoginAdmin` already: looks up the user by email+`RoleAdmin`, verifies the password with
  `security.CheckPassword`, rejects inactive/deactivated users, and on success issues a JWT
  access token via the shared `TokenManager`. `AuthResponse.Tokens.AccessToken` is that JWT.
  Credential failures surface as `auth.ErrInvalidCredentials` / `auth.ErrUserInactive` /
  `auth.ErrValidation`.
- `internal/shared/security/jwt.go` — `TokenManager.ParseAccessToken(string) (*AccessClaims, error)`
  where `AccessClaims{UserID uuid.UUID, Role string, jwt.RegisteredClaims}`; HS256; TTL from config.
- `internal/shared/middleware/auth.go` — `Authenticate` (Bearer), `RequireRole`,
  `ContextKeyUserID`, `ContextKeyRole`. The new cookie middleware mirrors `Authenticate` but
  reads the token from a cookie and redirects instead of writing a JSON 401.
- `internal/modules/users/model.go` — `RoleAdmin = "admin"`.
- `internal/config/config.go` — `Config.AppEnv` (default `"development"`; `"production"` is the
  prod marker already used across the codebase, e.g. docs gating in `server.go`).
- `internal/app/server.go` — module wiring; `categorySvc := categories.NewService(categoryRepo)`
  and `authSvc := auth.NewService(...)` are already constructed here.
- `internal/app/docs.go` — the `//go:embed spec/openapi.yaml` pattern to mirror for templates.

## 4. Minimal additions to the categories module

The admin UI needs two capabilities the current `categories.Service` does not expose. Both are
small, additive, and keep CRUD logic in the categories module (the UI module stays thin and
never talks to the repository or DB directly). Adding them to the existing module — rather than
re-implementing list/get in `adminui` — honors "reuse the data/business layer" and keeps the
`CategoryStore` interface the single contract.

### 4.1 List all categories (incl. inactive)

`ListActive` returns only active rows, but the admin table must show inactive ones too (so they
can be re-activated). Add:

- `categories.Service.ListAll(ctx) ([]CategoryResponse, error)` — mirrors `ListActive` but
  calls a new store method.
- Extend the `CategoryStore` interface with `ListAll(ctx) ([]Category, error)`.
- Implement `Repository.ListAll` in `repository.go`:
  `SELECT <categoryColumns> FROM categories ORDER BY is_active DESC, name ASC`. Return
  `[]Category{}` (not nil) when empty, matching `ListActive`.
- Update the existing `mockCategoryStore` in `categories/service_test.go` to implement
  `ListAll`, so the categories package keeps compiling. **Fix the mock's stale-copy quirk
  while here:** today the mock keeps two inconsistent stores — `active`
  (value copies) and `byName` (pointers) — and `Create` appends to both while `Update`/`Delete`
  mutate only `byName`, so `GetByID` (which scans `active` first) can return a stale copy. The
  new `ListAll`/`SetActive`/`GetByID`-based tests would inherit that flakiness. Make `byName`
  the **single source of truth**: drop the separate `active` slice and derive
  `ListActive`/`ListAll`/`CountActive`/`GetByID` from `byName` (filtering on `IsActive` for the
  active views). This keeps the existing `ListActive`/`Create`/`Delete` tests passing and makes
  the new `SetActive`/`ListAll` cases read consistent state. This is a test-only change; no
  production code depends on the mock.
  **Keep ordered reads deterministic:** Go map iteration
  order is unspecified, so when deriving `ListAll` from the `byName` map the mock MUST collect
  the map's values into a slice and **sort by `is_active DESC, name ASC`** to mirror the real
  `Repository.ListAll` query's `ORDER BY is_active DESC, name ASC` — otherwise `ListAll`-based
  tests would be flaky. `ListActive`/`CountActive` are order-insensitive (`CountActive` returns
  a count; `ListActive` tests assert set membership, not position), so they may iterate the map
  directly; if a test asserts `ListActive` order it must sort the same way.

### 4.2 Toggle active without clobbering other fields

The product requires a one-click active toggle. Reusing `UpdateCategory` for a *toggle* is
wrong: it revalidates and rewrites name+description, so a toggle would need the full current
payload and could fail validation on legacy rows. (Note that `UpdateCategory` is still the
right call for the *edit* flow — name/description changes — but that flow must preserve
`is_active` by passing the current value through; see section 8.4. The toggle, which changes
only the flag, uses the focused method below.) Add a focused method:

- `categories.Service.SetActive(ctx, id uuid.UUID, active bool) (*CategoryResponse, error)` —
  loads the row via the store's `GetByID`, writes only `is_active` + `updated_at`.
- Add `SetActive(ctx, id uuid.UUID, active bool, at time.Time) (*Category, error)` to
  `CategoryStore` and implement it in `admin_repository.go`:
  `UPDATE categories SET is_active = $2, updated_at = $3 WHERE id = $1 RETURNING <categoryColumns>`,
  mapping `sql.ErrNoRows` -> `ErrNotFound`. (`GetByID` is already on the store interface via the
  mock and on `Repository` via `admin_repository.go`.) Update the mock accordingly.
- The toggle handler reads the row (via a new thin `Service.GetCategory`, below), computes
  `!IsActive`, and calls `SetActive`.

### 4.3 Get one category for the edit form

- `categories.Service.GetCategory(ctx, id uuid.UUID) (*CategoryResponse, error)` — calls the
  store's existing `GetByID`, maps `ErrNotFound` straight through. Needed to render the inline
  edit form and to compute the toggle target.

These three additions are the only changes to the categories package. No existing method
signature or behavior changes.

## 5. New module layout: `internal/modules/adminui/`

```
internal/modules/adminui/
  handler.go              // thin HTTP handlers (login, logout, list, create, editForm, update, delete, toggle)
  routes.go               // RegisterRoutes mounts the /admin/ui group with cookie-auth middleware
  cookieauth.go           // cookie-session middleware + cookie read/write/clear helpers
  render.go               // template set construction (embed.FS -> *template.Template) + fragment render helper
  templates/
    layout.html           // full HTML document: <head> with Pico.css + HTMX CDN tags, {{block "content"}}
    login.html            // login form (content block)
    categories.html       // full categories page: table + add form (content block)
    _row.html             // single <tr> fragment (named template "row")
    _edit_row.html        // inline edit form fragment, rendered as a <tr> (named template "edit_row")
    _form_errors.html     // add-form re-render with validation error (named template "add_form")
  handler_test.go         // httptest handler tests with a mocked categories service (no DB)
  cookieauth_test.go      // middleware tests (missing/invalid/non-admin/valid)
```

### 5.1 Dependencies the module declares (interfaces, not structs)

To keep the UI testable without a DB, `adminui.Handler` depends on **narrow interfaces** it
defines locally, satisfied by the concrete services at wiring time:

```go
type CategoryService interface {
    ListAll(ctx context.Context) ([]categories.CategoryResponse, error)
    GetCategory(ctx context.Context, id uuid.UUID) (*categories.CategoryResponse, error)
    CreateCategory(ctx context.Context, req categories.CreateCategoryRequest) (*categories.CategoryResponse, error)
    UpdateCategory(ctx context.Context, id uuid.UUID, req categories.UpdateCategoryRequest) (*categories.CategoryResponse, error)
    SetActive(ctx context.Context, id uuid.UUID, active bool) (*categories.CategoryResponse, error)
}
// NOTE: the UI's "delete" is a soft-deactivate rendered back to the client, so it calls
// SetActive(ctx, id, false) (which returns the refreshed row), NOT categories.Service.DeleteCategory
// (which returns only error). DeleteCategory is therefore intentionally absent from this interface;
// it remains the JSON API's delete path, unchanged. See section 8.4.

type AdminAuthenticator interface {
    LoginAdmin(ctx context.Context, req auth.LoginRequest) (*auth.AuthResponse, error)
}
```

`*categories.Service` and `*auth.Service` satisfy these as-is (after section 4). The handler
also holds `*security.TokenManager`, the `*slog.Logger`, the parsed template set, and a
`secureCookie bool` flag (derived from config). The mocked tests implement the two interfaces
directly.

```go
func NewHandler(cats CategoryService, auth AdminAuthenticator, tokens *security.TokenManager,
    log *slog.Logger, secureCookie bool) (*Handler, error)

func MustNewHandler(cats CategoryService, auth AdminAuthenticator, tokens *security.TokenManager,
    log *slog.Logger, secureCookie bool) *Handler // calls NewHandler, panics on error
```

`NewHandler` parses the embedded templates once (fail fast — return the parse error) and stores
the resulting `*template.Template`. `MustNewHandler` is the panic-wrapping convenience used by
`server.go` (see section 6) so `NewServer`'s error-free signature is preserved; the handler
tests call `NewHandler` directly and assert no parse error.

## 6. Routing and mount point

Mount a **top-level** group at `/admin/ui`, **not** under `/api/v1`. Rationale and the exact
test consequence are in section 10; the short version is that `routes_openapi_test.go` only
inspects routes under the `/api/v1` prefix, so a top-level `/admin/ui` group is invisible to
both the route-count assertion and the OpenAPI-coverage assertion and needs no spec edits.

In `adminui/routes.go`:

```go
func RegisterRoutes(r chi.Router, h *Handler) {
    r.Route("/admin/ui", func(r chi.Router) {
        r.Get("/login", h.loginForm)
        r.Post("/login", h.login)
        r.Post("/logout", h.logout)

        r.Group(func(r chi.Router) {
            r.Use(h.RequireAdminCookie) // cookie-session guard, redirects to /admin/ui/login
            r.Get("/categories", h.listPage)
            r.Post("/categories", h.create)
            r.Get("/categories/{id}/edit", h.editForm)
            r.Put("/categories/{id}", h.update)
            r.Delete("/categories/{id}", h.delete)
            r.Post("/categories/{id}/toggle", h.toggle)
        })
    })
}
```

`NewServer`'s signature is **unchanged**: it still returns only `*Server` (verified in
`server.go` — `func NewServer(cfg, log, db, sqlDB) *Server`, no `error`). The `adminui` module
therefore exposes **two** constructors:

- `NewHandler(cats CategoryService, auth AdminAuthenticator, tokens *security.TokenManager,
  log *slog.Logger, secureCookie bool) (*Handler, error)` — the real, **testable** constructor;
  it parses the embedded templates and returns the parse error if any. Handler tests call this
  form and assert `err == nil`.
- `MustNewHandler(...) *Handler` — a thin wrapper that calls `NewHandler` and `panic`s if it
  returns an error. Because the templates are embedded compile-time constants, a parse failure
  is a build/dev-time bug (caught by the handler test in CI), never a runtime condition in a
  shipped binary, so the panic path is unreachable in production.

In `internal/app/server.go`, after `categorySvc`/`authSvc`/`tokenManager` are built (all three
already exist as locals in `NewServer`), wire the handler with the `Must` form so `NewServer`'s
signature stays the same, then mount it on the **root** router (sibling of the `/api/v1` route,
not inside it):

```go
s.router.Route("/api/v1", func(r chi.Router) { ... }) // existing

// /admin/ui is deliberately mounted outside /api/v1 and excluded from the OpenAPI contract.
adminUIHandler := adminui.MustNewHandler(categorySvc, authSvc, tokenManager, log, cfg.AppEnv == "production")
adminui.RegisterRoutes(s.router, adminUIHandler) // new, top-level /admin/ui
```

There is a single wiring form — `MustNewHandler` — and **no** `return nil, err` in `NewServer`
(it cannot return an error). The admin UI is available in ALL environments (unlike docs, which
are gated) but always behind the cookie-admin guard, per the product decision.

## 7. Cookie-session auth design

### 7.1 Login (`POST /admin/ui/login`)

Form fields `email`, `password` (parsed with `r.ParseForm()`). The handler builds
`auth.LoginRequest{Email, Password}` and calls `authSvc.LoginAdmin(ctx, req)`. This reuses the
existing credential check and JWT issuance — **no new password-verification routine**. On:

- **success:** take `resp.Tokens.AccessToken` (a signed HS256 JWT whose claims already carry
  `Role = admin`), write it into the session cookie (section 7.3), and send the admin to
  `/admin/ui/categories`. Exact response: respond **`303 See Other` with
  `Location: /admin/ui/categories`** so a plain-browser form POST follows the redirect to the
  list, **and additionally set `HX-Redirect: /admin/ui/categories`** so an HTMX-submitted login
  (if the form is wired with `hx-post`) performs a client-side navigation instead — HTMX acts on
  `HX-Redirect` regardless of status code. Both headers are safe to send together: a non-HTMX
  browser ignores `HX-Redirect` and obeys the `303`/`Location`; an HTMX client obeys
  `HX-Redirect`. This mirrors the canonical pattern used by the guard middleware (section 7.3):
  `200` + `HX-Redirect` for HTMX requests, `303` + `Location` otherwise.
- **failure** (`auth.ErrInvalidCredentials`, `auth.ErrUserInactive`, `auth.ErrValidation`):
  re-render the login form with a generic error "Invalid email or password" (do not distinguish
  which field or whether the account exists), HTTP `200`. Never echo the submitted password back
  into the form value.
- **unexpected error:** `log.Error` the internal error (never the credentials), render the login
  form with "Something went wrong", HTTP `500`.

A user who is authenticated but not an admin cannot occur here: `LoginAdmin` only matches
`RoleAdmin` accounts, so a non-admin email yields `ErrInvalidCredentials`.

### 7.2 The cookie

- Name: `admin_session`.
- Value: the JWT access token from `LoginAdmin`.
- `HttpOnly: true` (JS cannot read it; mitigates token theft via XSS).
- `SameSite: http.SameSiteLaxMode`.
- `Secure: secureCookie` — `true` when `cfg.AppEnv == "production"`, `false` otherwise so the
  cookie works over plain HTTP in local dev. Decision: gate on `AppEnv == "production"` to match
  the existing production marker used elsewhere in `server.go`.
- `Path: "/admin/ui"` so the cookie is only sent to the admin UI routes, never to `/api/v1`.
- `MaxAge`: `int(cfg.JWTAccessTTL.Seconds())`. **Unit note:** `cfg.JWTAccessTTL` is a
  `time.Duration` (built as `time.Duration(accessTTLMin) * time.Minute` in `config.go`), while
  `http.Cookie.MaxAge` is an `int` number of **seconds**. Assigning the duration directly would
  pass a nanosecond count (a 15-minute TTL would become `900000000000`), so the explicit
  `.Seconds()` conversion (truncated to `int`) is required. The JWT's own `exp` is the
  authoritative expiry; `MaxAge` just lets the browser drop the cookie at roughly the same time.
  Expiry (not sliding) — when the token expires the guard redirects to login and the admin
  re-authenticates.

### 7.3 Guard middleware (`RequireAdminCookie`)

Lives in `adminui/cookieauth.go` (kept beside the UI because its failure behavior — HTTP
redirect to an HTML login page — is UI-specific and must not leak into the JSON middleware
package). It mirrors `middleware.Authenticate` for validation but differs on failure handling:

1. Read cookie `admin_session`. Missing/empty -> redirect.
2. `tokens.ParseAccessToken(value)`. Error (invalid signature, malformed, **expired**) -> clear
   the cookie and redirect.
3. `claims.Role != users.RoleAdmin` -> clear the cookie and redirect (defense in depth; a
   LoginAdmin-issued token always has the admin role, but any admin-UI route must re-check the
   role on **every** request, never trust that the cookie was set correctly).
4. On success, stash `claims.UserID` and `claims.Role` in the request context using the shared
   `middleware.ContextKeyUserID` / `middleware.ContextKeyRole` keys (so downstream code reads
   them the same way as the JSON API), then call `next`.

"Redirect" = `303 See Other` to `/admin/ui/login` for normal navigations. For HTMX requests
(header `HX-Request: true`) a `303` body swap would be wrong, so instead set
`HX-Redirect: /admin/ui/login` and write `200` with an empty body; HTMX then does a full
client-side navigation to the login page. The middleware detects `HX-Request` and branches.

Validate the JWT on **every** protected request (step 2 runs per request); there is no server
session store, so there is nothing stale to trust.

### 7.4 Logout (`POST /admin/ui/logout`)

Clear the cookie by writing `admin_session` with an empty value and `MaxAge: -1`, reusing the
**same** `Name` (`admin_session`), `Path` (`/admin/ui`), `Secure`, `HttpOnly`, and `SameSite`
attributes as the original — the `Path` in particular must match or the browser keeps the
original cookie. `MaxAge: -1` is the single, canonical way this design clears a cookie (both the
session cookie here and, at logout, any CSRF cookie); Go's `http.Cookie` serializes a negative
`MaxAge` to the wire header `Max-Age=0`, so tests assert `Max-Age=0` (see section 11). Then
redirect to `/admin/ui/login` (`303`, or `HX-Redirect` when HTMX). Stateless logout is
acceptable because the token is
short-lived and not stored server-side; the tradeoff (a copied token stays valid until `exp`
even after logout) is documented here and accepted for an admin-only internal tool.

## 8. Rendering, templates, and HTMX

### 8.1 Template set

`render.go` embeds the `templates/` dir with `//go:embed templates/*.html` (mirroring
`docs.go`'s embed style) and parses it once in `NewHandler`:
`template.New("").Funcs(funcs).ParseFS(embedFS, "templates/*.html")`. The resulting
`*template.Template` is stored on the handler. Rendering a fragment executes a **named**
template (e.g. `tmpl.ExecuteTemplate(buf, "row", data)`); rendering a full page executes
`layout.html` which pulls in the relevant content block.

Render into a `bytes.Buffer` first, then set `Content-Type: text/html; charset=utf-8` and copy
to the `ResponseWriter`. Buffering means a mid-render template error produces a clean `500`
(logged) instead of a half-written response with a stale `200`.

### 8.2 Autoescaping and the no-raw-HTML rule

`html/template` contextually autoescapes all `{{ . }}` interpolations, so category names and
descriptions (user-controlled) are safe in element text, attribute, and URL contexts. **Hard
rule:** no `template.HTML`, `template.JS`, `template.URL`, or any raw-HTML bypass is applied to
any user-supplied value anywhere in these templates. The only raw/trusted strings are the fixed
CDN URLs in `layout.html`. This rule explicitly **includes user data interpolated into HTMX
attributes** — `_row.html` and `_edit_row.html` place `{{.Name}}` into attribute values
(`value="{{.Name}}"` on the edit input) and `{{.ID}}` into element ids and `hx-*` attributes
(`id="cat-{{.ID}}"`, `hx-target`). `.ID` is a `uuid.UUID` (safe), and `html/template`
contextually escapes `{{.Name}}` in *attribute* context too (not only element text), so a name
containing `"` or `>` cannot break out of the attribute. The checklist calls this out because
attribute-context interpolation is exactly where a reviewer looks for stored XSS in an admin
tool. A code-review checklist item plus a handler test that posts a category named
`<script>alert(1)</script>` enforce it: the test asserts the response body contains the escaped
`&lt;script&gt;` and not the raw `<script>` tag, **and** that the escaped form appears inside an
attribute value (e.g. the edit input's `value="..."`) when the edit-row fragment is rendered —
confirming attribute-context escaping, not just text-context.

### 8.3 Assets

HTMX and Pico.css load from CDN `<script>`/`<link>` tags in `layout.html` (per product
decision — no bundling, no new static-file serving). HTMX attributes used:
`hx-get`, `hx-post`, `hx-put`, `hx-delete`, `hx-target`, `hx-swap`, `hx-confirm` (for delete),
and the CSRF header injection in 8.5. Because browsers do not send `PUT`/`DELETE` from forms,
these are issued by HTMX (which can) — the routes genuinely use chi `Put`/`Delete`.

### 8.4 Fragment contract (what each handler returns)

- `listPage` -> full `layout.html` + `categories.html` content: a `<table id="categories">`
  whose `<tbody id="rows">` contains one `_row.html` per category, plus the add-category form
  (`hx-post="/admin/ui/categories" hx-target="#rows" hx-swap="beforeend"`).
- `create` success -> the single new `<tr>` (`"row"`), status `200`; HTMX appends it to
  `#rows`. On validation/duplicate error -> re-render the add form (`"add_form"`) with the
  message, status `200`, targeted to swap the form (`hx-target` on the form, `hx-swap="outerHTML"`),
  so the invalid input and error show without losing the page.
- `editForm` -> parse `{id}`, load the row via `svc.GetCategory(ctx, id)`, and return the
  `_edit_row.html` fragment (an editable `<tr>` with name/description inputs and Save/Cancel),
  status `200`; HTMX replaces the display row (`hx-target="#cat-{id}" hx-swap="outerHTML"`).
  Cancel issues `hx-get` back to a plain row render. Not-found/malformed-id handling is
  specified in the dedicated `editForm` paragraph below and in section 9.
- `update` success -> refreshed `"row"`, status `200`; validation/duplicate error -> re-render
  `"edit_row"` with the message, status `200`.
  **Preserve active state across an edit.** `categories.Service.UpdateCategory` always writes
  `is_active` and defaults it to `true` when the request's `IsActive` is nil (see
  `service.go`), so building `UpdateCategoryRequest{Name, Description}` with `IsActive` left nil
  would silently reactivate an inactive category on a name/description edit. The `update`
  handler therefore MUST first load the current row via `GetCategory(ctx, id)`, then call
  `UpdateCategory` with `UpdateCategoryRequest{Name, Description, IsActive: &current.IsActive}`
  so the edit carries the existing active state through unchanged. (This reuses the service
  as-is; no new service method is needed. The `is_active` flag is changed only via the focused
  `SetActive` method — by the `toggle` handler (flips to `!current`) and the `delete` handler
  (sets `false`); the `edit`/`update` path deliberately preserves it.) If `GetCategory` returns
  `ErrNotFound`, handle it per the `ErrNotFound` row in
  section 9 (the row is gone; `404` + `HX-Reswap: none`).
- `editForm` not-found handling: `editForm` is an `hx-get` that swaps a row via
  `hx-swap="outerHTML"`, so a bare 404/400 body would get swapped **into** the row and wedge it.
  The handler therefore follows the same rules as `update`/`toggle`: on `uuid.Parse` failure it
  returns `400` ("Invalid category id") with `HX-Reswap: none`, and on `GetCategory` returning
  `ErrNotFound` (row deleted out from under the client) it returns `404` with `HX-Reswap: none`,
  so HTMX leaves the existing display row untouched in both cases. (See the `ErrNotFound` row in
  section 9, which explicitly includes `editForm`.)
- `delete` flow (explicit): parse `{id}` (`uuid.Parse` failure -> `400`
  "Invalid category id" + `HX-Reswap: none`). Then **call
  `svc.SetActive(ctx, id, false)`**, not `svc.DeleteCategory`. Rationale: the product's "delete"
  is a soft-deactivate, and the handler must render the now-inactive `<tr>` back to the client,
  but `categories.Service.DeleteCategory(ctx, id) error` returns **only an error** (verified in
  `service.go`; the underlying `Repository.Delete` issues `UPDATE ... SET is_active = false`
  with **no `RETURNING`**), so it hands the handler nothing to render. `SetActive(ctx, id,
  false)` performs the identical soft-deactivate (`UPDATE ... SET is_active=$2, updated_at=$3
  ... RETURNING <columns>`) **and** returns the refreshed `*CategoryResponse` in one round-trip,
  so the handler can render the `"row"` fragment (now showing inactive state + an "Activate"
  button) directly, with no extra `GetCategory` call. On a racing deletion/`ErrNotFound` from
  `SetActive`, return `404` + `HX-Reswap: none` per section 9. `DeleteCategory` is thus **not**
  used by the UI module; it remains the JSON API's delete path, unchanged. (Decision: reuse
  `SetActive` over a `DeleteCategory` + follow-up `GetCategory` pair — one round-trip, no race
  window between the deactivate and the re-fetch, and it returns exactly the row the fragment
  needs.) Delete uses `hx-confirm="Deactivate this category?"` so the browser confirms before
  the request; **a declined `hx-confirm` is handled entirely client-side by HTMX and issues no
  request, so there is no server-side cancel path to design**.
- `toggle` success -> refreshed `"row"` reflecting the new active state, status `200`. The
  toggle handler reads the current row via `GetCategory`, computes `!IsActive`, and calls
  `SetActive(ctx, id, newState)`; `ErrNotFound` at either step -> `404` + `HX-Reswap: none`.

Each `<tr>` has `id="cat-{{.ID}}"` so fragment swaps target the exact row.

### 8.5 CSRF protection

The mutating routes (`POST`/`PUT`/`DELETE`) are protected with a **double-submit cookie**
token, chosen over SameSite-only because this is an auth-touching change and the task calls for
an explicit CSRF stance:

- On every **authenticated full-page GET** — i.e. `GET /admin/ui/categories` (`listPage`) —
  set a non-`HttpOnly` cookie `admin_csrf` with a 32-byte random token (`crypto/rand`,
  base64url). Non-`HttpOnly` so the page JS can read it, which is safe because it is not a
  credential. Issuing it on *every* list render means a page reload always refreshes the token,
  so an expired token has a trivial recovery path (reload the page). The token is **not** issued
  on the login page GET: the login POST is exempt from the CSRF check (there is no session yet),
  so a login-page token would be dead weight. Decision: issue `admin_csrf` only on authenticated
  full-page GETs, not on the login page.
- **Exact cookie attributes**, mirroring the session cookie so the double-submit compare never
  spuriously fails: `Name: "admin_csrf"`, `Value: <token>`, `Path: "/admin/ui"` (so the browser
  returns it on the nested mutation paths `/admin/ui/categories/{id}` and
  `/admin/ui/categories/{id}/toggle` — a narrower default path would make every edit/delete/
  toggle 403), `SameSite: http.SameSiteLaxMode`, `Secure: secureCookie` (same gate as the
  session cookie), `HttpOnly: false`, `MaxAge: int(cfg.JWTAccessTTL.Seconds())` — the **same**
  `MaxAge` as the session cookie (both use `int(cfg.JWTAccessTTL.Seconds())`), issued on the
  same authenticated full-page GET response, so the two cookies expire together and a surviving
  `admin_csrf` cookie never outlives a dead session in a way that matters.
- `layout.html` renders the same token into a `<meta name="csrf-token">` and configures HTMX to
  send it on every request via `htmx:configRequest` adding header `X-CSRF-Token`
  (an inline script in `layout.html`, operating only on the trusted token value).
- A small `requireCSRF` step inside each mutating handler (or a tiny middleware applied to the
  mutating subgroup) compares the `X-CSRF-Token` header to the `admin_csrf` cookie with
  `subtle.ConstantTimeCompare`; mismatch/absent -> `403`. **Recovery:** because the client sees
  the 403 inside an HTMX swap, the handler also sets `HX-Refresh: true` on the `403` response so
  HTMX forces a full page reload, which re-runs `listPage`, re-issues a fresh `admin_csrf`
  cookie + `<meta>` token, and lets the admin retry — rather than leaving the page wedged.
  Logged at info. The login POST is exempt from the token check (no session yet) and relies on
  `SameSite=Lax` plus the credential check itself.

This is belt-and-suspenders alongside `SameSite=Lax`. If a future reviewer prefers to drop the
double-submit token, the fallback stance is: `SameSite=Lax` already blocks cross-site POST form
submissions and the panel is an internal admin-only tool — but we implement the token because
the change touches auth and the cost is low. Decision: implement double-submit CSRF.

## 9. Validation and error handling (per operation)

External inputs and their rules. All form parsing uses `r.ParseForm()`; a parse failure ->
`400` with a short HTML error, logged at info.

| Input | Rules | On failure |
| --- | --- | --- |
| `email` (login) | required, non-empty after trim | handled by `LoginAdmin` -> generic "Invalid email or password", re-render form, `200` |
| `password` (login) | required, non-empty | same as above; never echoed back |
| `name` (create/update) | required, trimmed non-empty, <= 100 runes | `categories.Service` returns `ErrValidation`; handler re-renders the form/edit-row with the message, `200` |
| `description` (create/update) | optional; trimmed; empty -> stored as NULL | handled by service; no error |
| `is_active` toggle | derived server-side (`!current`), never from client body | n/a |
| `{id}` path param | must parse as `uuid.UUID` | `uuid.Parse` error -> `400` short HTML "Invalid category id" |
| `X-CSRF-Token` | must match `admin_csrf` cookie (mutating routes) | `403` short HTML, logged info |

Mapping `categories` service errors to HTTP in the UI handlers (recoverable vs fatal):

- `ErrValidation` — recoverable; caller gets the form fragment re-rendered with the message,
  `200` (HTMX swaps it in). Not logged (expected user error).
- `ErrDuplicateName` — recoverable; "A category with that name already exists", form re-render,
  `200`. Not logged.
- `ErrNotFound` on a missing id — applies to **every** id-scoped handler: `editForm` (the
  `GetCategory` load for the edit form), `update` (the `GetCategory` pre-load and the
  `UpdateCategory` call), `delete` (the `SetActive(ctx, id, false)` call), and `toggle` (the
  `GetCategory` read and the `SetActive` call). In all cases the row is gone; return `404` with
  a short HTML message and `HX-Reswap: none` so HTMX leaves the display row/page untouched (the
  user can refresh). The same `HX-Reswap: none` is set on the `400` ("Invalid category id") from
  a `uuid.Parse` failure on these HTMX-triggered requests, so a malformed id never swaps an
  error body into the row either. Logged at info.
- any other error (DB/unexpected) — fatal to the request; `log.Error` with the wrapped internal
  error (never credentials/JWT), return `500` with a generic "Something went wrong" HTML
  fragment. Internal error text is never rendered to the browser.

Cookie-guard failures: missing/invalid/expired/non-admin -> redirect to login (section 7.3), no
error body, logged at debug (not info/error — an expired session is routine).

Logging rule across the module: never log the password, the JWT, or the cookie value. Login
failures are logged (if at all) without the submitted credentials.

## 10. Keeping tests green (OpenAPI / route-list consistency)

`internal/app/routes_openapi_test.go` has two assertions:

1. `TestMountedRoutesMatchExpected` walks the router but **only collects routes whose pattern
   starts with `/api/v1`** (`collectRoutes(srv.router, "/api/v1")`) and skips `/docs`. The
   `/admin/ui/*` routes are mounted at the **root** (section 6), so `chi.Walk` yields them with
   patterns like `/admin/ui/categories` that do **not** have the `/api/v1` prefix — they are
   filtered out and never compared against `ExpectedAPIRoutes`. No edit to `expected_routes.go`.
2. `TestOpenAPICoversExpectedRoutes` iterates `ExpectedAPIRoutes` (JSON API only) against
   `spec/openapi.yaml`. Since the UI routes are not added to `ExpectedAPIRoutes`, the OpenAPI
   spec needs **no** new paths. The HTML admin UI is intentionally excluded from the JSON-API
   OpenAPI contract — it is server-rendered HTML, not part of the REST API surface.

This is the decisive reason to mount at top-level `/admin/ui` rather than under `/api/v1`:
mounting under `/api/v1` would force every UI route into `ExpectedAPIRoutes` + the OpenAPI spec
(and they would show up in Swagger as JSON endpoints, which they are not). A code comment at the
mount site in `server.go` documents that `/admin/ui` is deliberately outside `/api/v1` and
excluded from the OpenAPI contract, so a future contributor does not "fix" the omission.

If a reviewer insists the test must positively acknowledge the UI routes, the fallback is a
one-line comment block in `expected_routes.go` noting the `/admin/ui` group is tracked here in
the design rather than in the JSON-API list — but no code change is required for green tests.

## 11. Testing strategy

All tests use `net/http/httptest` and the mocked interfaces from section 5.1 — **no live DB**,
no network. New test files:

- `adminui/cookieauth_test.go` — table-driven over `RequireAdminCookie`:
  - no cookie -> `303` to `/admin/ui/login` (and `HX-Redirect` set when `HX-Request: true`).
  - garbage/invalid-signature cookie -> redirect + `Set-Cookie` clearing `admin_session`.
  - expired token (sign one with a past `exp` using a test `TokenManager`) -> redirect + clear.
  - valid non-admin token (role `customer`) -> redirect + clear.
  - valid admin token -> `next` runs (assert a sentinel `200` body) and context carries the
    user id/role.
  Uses a real `security.NewTokenManager(secret, ttl)` to mint tokens, so the test exercises the
  genuine parse path.
- `adminui/handler_test.go`:
  - `GET /admin/ui/categories` with a valid admin cookie and a **mocked** `CategoryService`
    returning two categories (one active, one inactive) -> `200`, `Content-Type` HTML, body
    contains both names, the add form, and `hx-post="/admin/ui/categories"`.
  - unauthenticated `GET /admin/ui/categories` (no cookie) -> `303` to `/admin/ui/login`
    (the redirect test the task requires).
  - `POST /admin/ui/login` with a mocked `AdminAuthenticator` returning a token -> `303`/
    `HX-Redirect` to the list and a `Set-Cookie: admin_session=...; HttpOnly`.
  - `POST /admin/ui/login` with the mock returning `auth.ErrInvalidCredentials` -> `200`,
    body shows the generic error, no `Set-Cookie`, password not echoed.
  - `POST /admin/ui/categories` success (mock returns a `CategoryResponse`) with a valid CSRF
    header/cookie -> `200`, body is a single `<tr>` with the new name.
  - `POST /admin/ui/categories` with mock returning `ErrValidation` -> `200`, body is the add
    form carrying the error.
  - **Edit preserves active state**: `PUT /admin/ui/categories/{id}` on a
    category whose current `IsActive` is `false`. The mocked `CategoryService.GetCategory`
    returns the inactive row; assert the `UpdateCategory` call the handler makes carries
    `IsActive == false` (the mock records the request it received), and that the returned
    `<tr>` fragment still renders the inactive state (an "Activate" affordance, not
    "Deactivate"). This fails if the handler lets `UpdateCategory` default `is_active` to
    `true`.
  - XSS escaping test (section 8.2): create a category named `<script>alert(1)</script>`;
    assert the response contains `&lt;script&gt;` and not the raw tag.
  - CSRF test: a mutating POST with a missing/mismatched `X-CSRF-Token` -> `403`.
  - **Delete renders the inactive row via `SetActive`** (guards the delete flow): `DELETE
    /admin/ui/categories/{id}` with a valid CSRF header/cookie. The mocked `CategoryService`
    records the method invoked and returns a `CategoryResponse` with `IsActive == false` from
    `SetActive(id, false)`; assert the handler called `SetActive` (not `DeleteCategory`) with
    `active == false`, that the response is `200`, and that the returned `<tr>` renders the
    inactive state with an "Activate" affordance (not "Deactivate"). A second case: the mock
    returns `ErrNotFound` from `SetActive` -> `404` with `HX-Reswap: none`.
  - **`editForm` not-found**: `GET /admin/ui/categories/{id}/edit` with the mock returning
    `ErrNotFound` -> `404` + `HX-Reswap: none`; and a malformed id -> `400` + `HX-Reswap: none`.
  - `POST /admin/ui/logout` -> redirect to login + `Set-Cookie` clearing `admin_session`:
    assert the cleared cookie carries `Max-Age=0` (Go's wire output for the `MaxAge: -1` the
    handler sets) and reuses `Path=/admin/ui`.
- `categories/service_test.go` — extend the existing `mockCategoryStore` with `ListAll` and
  `SetActive`, and add table-driven cases for `Service.ListAll` (returns active+inactive),
  `Service.GetCategory` (found / `ErrNotFound`), and `Service.SetActive` (flips state;
  `ErrNotFound` on missing id). These are pure-logic tests, no DB.

What is unit- vs integration-testable: handler fragment output, cookie middleware behavior,
login flow, CSRF, and the new service methods are all unit-tested with mocks/`httptest`. The
real SQL in `Repository.ListAll` / `SetActive` is only exercised against a live Postgres and is
left to the existing DB-backed test lane (if present) or manual verification via `make run`; the
design does not add a DB-dependent unit test, consistent with the task's "no live DB" constraint
for the new tests.

## 12. Verification checklist

- `make fmt` (gofmt) clean on all new/changed files.
- `go build ./...` green (new module compiles; `server.go` wiring compiles).
- `go test ./...` green, specifically:
  - `internal/app/routes_openapi_test.go` unchanged and passing (section 10).
  - `internal/modules/categories/...` passing with the extended mock.
  - new `internal/modules/adminui/...` tests passing.
- Manual smoke (per `AGENTS.md` run steps, DB up): visit `/admin/ui/login`, log in with a seeded
  admin, land on `/admin/ui/categories`, create/edit/toggle/delete a category and confirm each
  interaction swaps only the affected fragment; confirm an unauthenticated hit on
  `/admin/ui/categories` redirects to login; confirm the JSON API auth under `/api/v1` is
  unchanged.
- Confirm no `template.HTML`/raw-HTML bypass on user data; confirm the cookie is `HttpOnly`,
  `SameSite=Lax`, and `Secure` when `APP_ENV=production`.

## 13. Files touched (summary)

New:
- `internal/modules/adminui/{handler.go, routes.go, cookieauth.go, render.go}`
- `internal/modules/adminui/templates/{layout.html, login.html, categories.html, _row.html, _edit_row.html, _form_errors.html}`
- `internal/modules/adminui/{handler_test.go, cookieauth_test.go}`

Modified (minimal, additive):
- `internal/modules/categories/service.go` — add `ListAll`, `GetCategory`, `SetActive`;
  extend `CategoryStore` with `ListAll` and `SetActive`.
- `internal/modules/categories/repository.go` — add `Repository.ListAll`.
- `internal/modules/categories/admin_repository.go` — add `Repository.SetActive`.
- `internal/modules/categories/service_test.go` — extend `mockCategoryStore`; add cases.
- `internal/app/server.go` — build `adminui` handler, mount `/admin/ui` at root (with the
  explanatory comment about `/api/v1` exclusion).

Unchanged on purpose: all existing JSON API routes, their auth, the OpenAPI spec, and
`expected_routes.go`.

## 14. Assumptions

- A seeded admin user exists (role `admin`, active) to log in with; the design does not create
  one. If none exists in a given environment, the operator seeds it via the existing
  registration/seed path.
- `cfg.JWTAccessTTL` is an acceptable admin-UI session length; no separate UI TTL is introduced.
- The categories dataset stays small enough that an unpaginated table is fine for now
  (pagination is explicitly out of scope / future).
- `AppEnv == "production"` is the correct production marker for the `Secure` cookie flag,
  consistent with its existing use in `server.go`.

## 15. Responses to design review (revision pass)

This revision resolves all findings in `design-review.json` / `design-review.md`.

### 15.1 Current revision pass (latest `design-review.json`)

This pass resolves all 7 findings (1 HIGH, 2 MEDIUM, 4 NIT) in the latest review.

- **Finding 1 (HIGH) — delete handler could not render its stated refreshed row; the
  row-refetch step was unspecified.** Resolved. Section 8.4's `delete` bullet now specifies the
  flow explicitly: the handler calls **`svc.SetActive(ctx, id, false)`** (not
  `svc.DeleteCategory`, which returns only an `error` with no row — verified in `service.go` /
  `admin_repository.go`). `SetActive` performs the identical soft-deactivate **and** returns the
  refreshed `*CategoryResponse`, so the handler renders the now-inactive `"row"` fragment
  (with an "Activate" affordance) in a single round-trip. A racing `ErrNotFound` from
  `SetActive` returns `404` + `HX-Reswap: none`. Chosen over `DeleteCategory` +
  follow-up `GetCategory` to avoid the extra round-trip and the race window. Section 9's
  `ErrNotFound` row and the section 11 delete test were updated to match (`DeleteCategory` is no
  longer called by the UI module; it remains the JSON API's delete path, unchanged).

- **Finding 2 (MEDIUM) — server-wiring snippet contradicted itself (returned an error
  `NewServer` cannot return).** Resolved. Section 6 now shows a **single** wiring form:
  `adminUIHandler := adminui.MustNewHandler(...)` followed by
  `adminui.RegisterRoutes(s.router, adminUIHandler)`, with the `adminUIHandler, err := ...;
  return nil, err` block deleted. It states once, unambiguously, that `NewServer`'s signature is
  unchanged (returns only `*Server`, verified), that `NewHandler(...) (*Handler, error)` is the
  testable constructor, and that `MustNewHandler` is the panic-wrapping convenience used at
  wiring time. Section 5.1 lists both constructor signatures.

- **Finding 3 (MEDIUM) — `editForm` flow and not-found handling under-specified.** Resolved.
  Section 8.4 now has a dedicated `editForm` paragraph: `uuid.Parse` failure -> `400` ("Invalid
  category id") with `HX-Reswap: none`; service `ErrNotFound` -> `404` with `HX-Reswap: none`,
  leaving the display row untouched (identical to `update`/`toggle`). Section 9's `ErrNotFound`
  row now explicitly enumerates `editForm` alongside `update`/`delete`/`toggle` and states the
  `HX-Reswap: none` also applies to the `400` on HTMX-triggered GETs. Section 11 adds an
  `editForm` not-found/malformed-id test.

- **Finding 4 (NIT) — login success set both `303` and `HX-Redirect` "unconditionally"; HTMX vs
  non-HTMX status unspelled.** Resolved. Section 7.1 now states the exact response — `303 See
  Other` + `Location: /admin/ui/categories` for a plain form POST, plus `HX-Redirect:
  /admin/ui/categories` for an HTMX submit — explains why both are safe together, and references
  the guard middleware's `200`+`HX-Redirect` / `303` pattern (section 7.3) as canonical.

- **Finding 5 (NIT) — CSRF cookie lifetime described as ">= session" but specified exactly
  equal.** Resolved. Section 8.5 now says the `admin_csrf` cookie uses the **same** `MaxAge` as
  the session cookie (both `int(cfg.JWTAccessTTL.Seconds())`), issued on the same response, so
  they expire together — the ">=" phrasing is removed.

- **Finding 6 (NIT) — delete `hx-confirm` cancel path unstated.** Resolved. Section 8.4's
  `delete` bullet now notes that a declined `hx-confirm` is handled entirely client-side by
  HTMX and issues no request, so no server-side cancel path is needed.

- **Finding 7 (NIT) — mock `ListAll` ordering must stay deterministic after dropping the
  `active` slice.** Resolved. Section 4.1 now instructs the mock's `ListAll` to collect the
  `byName` map's values into a slice and sort by `is_active DESC, name ASC` (mirroring
  `Repository.ListAll`), and notes `ListActive`/`CountActive` are order-insensitive.

All seven findings are addressed in-document; none were backlogged or declined. The resolutions
stay within the original requirements (reuse the categories service and the existing auth
service, cookie-session via the shared `TokenManager`, stdlib `html/template` + HTMX/Pico via
CDN, mount at top-level `/admin/ui`, no change to the JSON API auth).

### 15.2 Prior revision pass (earlier review, retained for history)

- **Prior HIGH — edit flow silently reactivates inactive categories.** Resolved. Section 8.4
  specifies that the `update` handler loads the current row via `GetCategory` and passes its
  `IsActive` through as `UpdateCategoryRequest{Name, Description, IsActive: &current.IsActive}`,
  so an edit never changes the active flag. A handler test (section 11) edits an inactive
  category and asserts both that the recorded `UpdateCategory` request carries
  `IsActive == false` and that the returned row still renders inactive.
- **Prior MEDIUM — CSRF cookie Path/lifetime unspecified.** Resolved. Section 8.5 pins the
  `admin_csrf` cookie attributes and the `HX-Refresh: true` recovery on a `403`.
- **Prior MEDIUM — cookie `MaxAge` unit error.** Resolved. Section 7.2 specifies
  `int(cfg.JWTAccessTTL.Seconds())` with the duration-to-seconds explanation.
- **Prior NIT — attribute-context escaping.** Resolved. Section 8.2 covers HTMX-attribute
  autoescaping and the attribute-context XSS assertion.
- **Prior NIT — mock stale-copy quirk.** Resolved. Section 4.1 makes `byName` the single source
  of truth.
- **Prior NIT — login-page CSRF token redundant.** Resolved. Section 8.5 issues `admin_csrf`
  only on authenticated full-page GETs.
- **Prior NIT — logout cookie-clear phrasing/`Path`.** Resolved. Section 7.4 standardizes on
  `MaxAge: -1` and the matching `Path`.
