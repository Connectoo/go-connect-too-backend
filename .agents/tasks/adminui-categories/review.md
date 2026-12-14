# HTMX category admin panel

Adds a server-rendered admin panel at `/admin/ui` for managing service categories (list, create, inline edit, soft-delete, toggle active) using `html/template` + HTMX, backed entirely by the existing `categories.Service` and the existing `auth.Service.LoginAdmin`. A new cookie-session auth layer (`RequireAdminCookie`) validates a JWT stored in an `HttpOnly` cookie on every protected request and enforces `RoleAdmin`. A double-submit CSRF token guards all mutating routes. The categories module gains three small additive methods (`ListAll`, `GetCategory`, `SetActive`) and the store interface two (`ListAll`, `SetActive`); the JSON API, its auth, and the OpenAPI contract are untouched.

Watch for: nothing blocking. The one thing worth a conscious nod is that session expiry is bound to the hardcoded 15-minute `sessionTTL` constant in `handler.go`, not to `cfg.JWTAccessTTL` — the JWT `exp` remains authoritative so this is a cookie-lifetime cosmetic only, but it diverges from the design's stated `int(cfg.JWTAccessTTL.Seconds())` (possible).

**Verdict**: APPROVED

## High-level view

The cookie-auth middleware is the security spine, and it is implemented correctly: `RequireAdminCookie` reads `admin_session`, calls `tokens.ParseAccessToken` on every request (no server session store, nothing stale to trust), rejects a missing/empty cookie with a redirect, and clears-then-redirects on a parse error (covering expired and malformed tokens) or a non-admin role. Only on a validated admin token does it stash the user id/role and call the next handler. The JSON API's bearer-token auth under `/api/v1` is a separate `middleware.Authenticate` path and is not touched by this change.

Cookie flags match the design: `admin_session` is `HttpOnly`, `SameSite=Lax`, `Path=/admin/ui`, and `Secure` only when `cfg.AppEnv == "production"` (wired as `cfg.AppEnv == "production"` at the mount site). The CSRF cookie mirrors those attributes but is non-`HttpOnly` so the page JS can echo it into the `X-CSRF-Token` header.

CSRF is a working double-submit guard, not just a SameSite claim: every mutating handler calls `requireCSRF`, which constant-time-compares the header token to the `admin_csrf` cookie and returns 403 + `HX-Refresh: true` on absence/mismatch. The token is minted on each authenticated full-page GET.

Reuse is honored. The UI depends on narrow local interfaces satisfied by `*categories.Service` and `*auth.Service`; there is no duplicated CRUD and no second password-verification routine — login goes through `auth.Service.LoginAdmin`. The "delete" calls `SetActive(id, false)` (which returns the refreshed row to render), deliberately not `DeleteCategory`.

Templates render all user data through `html/template` auto-escaping with no `template.HTML`/raw-HTML bypass anywhere; the edit flow preserves `IsActive` by loading the current row and passing it through, so an edit never silently reactivates. HTMX handlers return HTML fragments (`<tr>` on create/toggle/delete, edit-row on edit), never JSON. The `/admin/ui` group is mounted at the root router, so the two route/OpenAPI consistency tests stay green with no spec edits.

<details>
<summary>Issues (1)</summary>

1. **Session TTL hardcoded** — `sessionTTL` is a hardcoded `15 * time.Minute` constant in `handler.go` used for both the session and CSRF cookie `MaxAge`, rather than `cfg.JWTAccessTTL` as the design specified. Non-blocking because the JWT `exp` is authoritative for actual session validity and the default config TTL is also 15m; consider threading the configured TTL through `NewHandler` so the cookie lifetime tracks config if it changes.

</details>

<details>
<summary>Details</summary>

### Cookie-auth middleware validates per request and enforces admin

`RequireAdminCookie` is the right shape. It reads `admin_session`; a missing or empty cookie redirects to `/admin/ui/login` with no cookie-clear (nothing to clear). On a present cookie it always calls `h.tokens.ParseAccessToken(cookie.Value)` — this is real signature/expiry validation on every protected request, not a bare cookie parse — and any parse error (malformed, bad signature, expired) clears the cookie and redirects. A validated token whose `claims.Role != users.RoleAdmin` is also cleared and redirected, which is the defense-in-depth re-check the design asked for: the guard never trusts that the cookie was issued correctly. Only on success does it put `claims.UserID`/`claims.Role` into context under the shared `middleware.ContextKeyUserID`/`ContextKeyRole` keys and call `next`.

The redirect helper branches on `HX-Request: true` to set `HX-Redirect` + `200` for HTMX and `303`/`Location` otherwise, so an expired session mid-interaction navigates cleanly instead of swapping a login page into a table row.

`cookieauth_test.go` exercises this against a real `security.NewTokenManager`: no cookie, empty cookie, garbage, an expired token (minted with a negative-TTL manager), a `customer`-role token, and a valid admin token, plus the two HTMX variants. The valid-admin case asserts the sentinel ran and the context carried the id and role. This is a genuine test of the parse path, not a stub.

### JSON API auth is untouched

The `/api/v1` group still wires `auth.RegisterRoutes(r, authHandler, tokenManager)` and each module's `RegisterRoutes(..., tokenManager)` exactly as before; the adminui mount is a sibling added above the `s.router.Route("/api/v1", ...)` call. The cookie guard lives in the `adminui` package and never touches `middleware.Authenticate`, so the bearer-token JSON auth is unchanged. The `admin_session` cookie's `Path=/admin/ui` also keeps it off the `/api/v1` paths.

### Cookie flags and the Secure gate

`setSessionCookie` sets `HttpOnly: true`, `SameSite: http.SameSiteLaxMode`, `Path: "/admin/ui"`, and `Secure: h.secureCookie`, with `secureCookie` wired from `cfg.AppEnv == "production"` in `server.go`. The CSRF cookie uses the identical attributes except `HttpOnly: false` so the inline `htmx:configRequest` script can read the `<meta name="csrf-token">` value and attach it as `X-CSRF-Token`. Clear helpers reuse the same name/path/flags with `MaxAge: -1`; the logout test confirms `admin_session` is cleared with `Max-Age=0` (Go's wire form of `-1`) and `Path=/admin/ui`.

### CSRF double-submit guard

Every mutating handler (`create`, `update`, `delete`, `toggle`) calls `requireCSRF` first. It pulls `X-CSRF-Token` and the `admin_csrf` cookie, 403s with `HX-Refresh: true` when either is absent or empty, and otherwise compares with `subtle.ConstantTimeCompare`, 403-ing on mismatch. The token is a 32-byte `crypto/rand` value, base64url-encoded, minted in `listPage` and set in both the cookie and the `<meta>` tag so a page load always refreshes it; the 403 recovery forces a reload that re-mints. The login POST is correctly exempt (no session yet). `handler_test.go` covers both the missing-token and mismatched-token 403 cases.

### Reuse of the categories service and auth login

`adminui.Handler` depends on two narrow interfaces — `CategoryService` (`ListAll`, `GetCategory`, `CreateCategory`, `UpdateCategory`, `SetActive`; no `DeleteCategory`) and `AdminAuthenticator` (`LoginAdmin`) — satisfied as-is by `*categories.Service` and `*auth.Service`. There is no duplicated CRUD and no new credential check: `login` builds `auth.LoginRequest` and calls `h.auth.LoginAdmin`, reusing the existing password verification and JWT issuance, then stores `resp.Tokens.AccessToken` in the cookie. Login failures (`ErrInvalidCredentials`/`ErrUserInactive`/`ErrValidation`) collapse to a generic "Invalid email or password" with no password echo, and the test asserts the submitted password does not appear in the body and no session cookie is set.

The three new categories methods are thin and additive: `ListAll`/`GetCategory`/`SetActive` on the service mirror the existing mapping pattern via `toCategoryResponse`, and `Repository.SetActive` uses `UPDATE ... RETURNING` with `sql.ErrNoRows -> ErrNotFound`, matching `Update`'s error mapping. No existing method signature changed.

### Edit preserves active state

`update` loads the current row via `GetCategory` first, then calls `UpdateCategory` with `IsActive: &current.IsActive`. This is the fix for the design's known trap — `UpdateCategory` defaults `IsActive` to `true` when the request's pointer is nil, so a name/description edit on an inactive row would otherwise silently reactivate it. `TestPUTCategories_preservesActiveState` asserts the recorded `UpdateCategory` request carries `IsActive == false` and that the returned `<tr>` renders the "Activate" affordance.

### Template escaping, no raw-HTML bypass

All six templates interpolate user data (`{{.Name}}`, `{{deref .Description}}`) through standard `html/template` actions in text and attribute contexts; the only `FuncMap` entry, `deref`, returns a plain `string` (not `template.HTML`), so its output is still auto-escaped. There is no `template.HTML`/`template.JS`/`template.URL` anywhere, and `.ID` is a `uuid.UUID`. `TestXSS_createCategory` confirms a `<script>` name renders as `&lt;script&gt;`, and `TestXSS_editRow_attributeContext` confirms the escaped form appears inside the `value="..."` attribute of the edit input — attribute-context escaping, not just text-context.

### HTMX fragment contract

`create` and `toggle` return the `row` fragment; `delete` calls `SetActive(id, false)` and returns the now-inactive `row` (with an "Activate" button), never `DeleteCategory` (which returns only an error and nothing to render) — `TestDELETECategory_callsSetActive` asserts `SetActive` was called with `active == false` and the body shows "Activate". `editForm` returns `edit_row`, and its Cancel path (`?cancel=1`) re-renders the plain `row`. Malformed id and `ErrNotFound` on the id-scoped handlers return `400`/`404` with `HX-Reswap: none` so a bad response is not swapped into the row; tests cover edit-form not-found, malformed id, and delete not-found. All handlers emit `text/html`, never JSON.

### Route/OpenAPI consistency

`RegisterRoutes` mounts `r.Route("/admin/ui", ...)` and `server.go` calls it against the root router (`s.router`), a sibling of `/api/v1`, with a comment telling future contributors not to add these routes to `expected_routes.go` or the spec. Because `collectRoutes` only gathers patterns under `/api/v1`, the HTML routes are invisible to `TestMountedRoutesMatchExpected` and `TestOpenAPICoversExpectedRoutes`; `expected_routes.go` contains no `/admin/ui` entries, consistent with the convention. The coder's verification records both tests passing unchanged.

### Verification evidence

`verification.md` records `gofmt -l .` clean, `go build ./...` clean, and `go test ./...` green, with a per-test enumeration for the adminui and categories packages that matches the test files on disk (every named test — the auth/redirect, CSRF, XSS, preserve-active-state, SetActive-not-Delete, not-found, and logout cases — is present and asserts what the summary claims). I did not re-run the suites per the task constraints; the evidence is specific and consistent with the code reviewed.

</details>

<details>
<summary>File map</summary>

New:
- `internal/modules/adminui/render.go` — embed+parse templates, narrow service interfaces, `NewHandler`/`MustNewHandler`, buffered `render`.
- `internal/modules/adminui/cookieauth.go` — session/CSRF cookie helpers, `redirect`, `RequireAdminCookie` guard.
- `internal/modules/adminui/handler.go` — login/logout/list/create/editForm/update/delete/toggle handlers, `requireCSRF`, `parseID`, CSRF token gen.
- `internal/modules/adminui/routes.go` — `/admin/ui` group with guarded mutating subgroup.
- `internal/modules/adminui/templates/{layout,login,categories,_row,_edit_row,_form_errors}.html` — auto-escaped HTMX templates.
- `internal/modules/adminui/{handler_test.go,cookieauth_test.go}` — httptest handler + middleware tests, mocked services, real TokenManager.

Modified:
- `internal/modules/categories/service.go` — add `ListAll`/`GetCategory`/`SetActive`; extend `CategoryStore`.
- `internal/modules/categories/repository.go` — add `Repository.ListAll`.
- `internal/modules/categories/admin_repository.go` — add `Repository.SetActive`.
- `internal/modules/categories/service_test.go` — single-source-of-truth mock + new tests.
- `internal/app/server.go` — build and mount adminui at the root router with the exclusion comment.

Full diff: `git diff main -- internal/modules/adminui internal/modules/categories internal/app/server.go`.

</details>
