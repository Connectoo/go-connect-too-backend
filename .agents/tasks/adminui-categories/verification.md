# Verification — HTMX Category Admin Panel

All commands run from the repo root `/Users/mustafa/Desktop/projects/go-connect-too-backend`.
No live DB was used; all new tests use `net/http/httptest` with mocked service interfaces.

## 1. gofmt clean

```
$ make fmt        # runs: gofmt -w .
$ gofmt -l .
(no output)
```

Result: PASS — `gofmt -l .` reports no files needing formatting.

## 2. go build

```
$ go build ./...
(no output)
```

Result: PASS — the whole module compiles, including the new `internal/modules/adminui`
package and the `server.go` wiring.

## 3. go test ./... (full suite)

```
$ go test ./...
ok  github.com/MustafaKheda/go-connect-too-backend/internal/app              1.775s
ok  github.com/MustafaKheda/go-connect-too-backend/internal/modules/adminui  (cached)
ok  github.com/MustafaKheda/go-connect-too-backend/internal/modules/categories (cached)
... (all other packages ok, no FAIL)
```

Result: PASS — every package passes.

### 3a. Route / OpenAPI consistency (unchanged)

`internal/app/routes_openapi_test.go` stays green with NO edits to
`internal/app/expected_routes.go` or `internal/app/spec/openapi.yaml`. The `/admin/ui/*`
routes are mounted on the ROOT router (sibling of `/api/v1`), and `collectRoutes` only
collects routes under the `/api/v1` prefix, so the HTML admin routes are invisible to both
`TestMountedRoutesMatchExpected` and `TestOpenAPICoversExpectedRoutes` — exactly the design's
routing decision.

```
$ go test ./internal/app/...
ok  github.com/MustafaKheda/go-connect-too-backend/internal/app  0.718s
```

## 4. New focused tests

### internal/modules/categories/service_test.go
- `mockCategoryStore` refactored so `byName` is the single source of truth; added `ListAll`
  (sorted `is_active DESC, name ASC`) and `SetActive` mock methods.
- `TestService_ListAll` — returns active + inactive in the correct order.
- `TestService_GetCategory` — found and `ErrNotFound`.
- `TestService_SetActive` — flips true->false and false->true, `ErrNotFound` on missing id.
- Existing `TestService_ListActive` / `CreateCategory` / `duplicateName` still pass.

### internal/modules/adminui/cookieauth_test.go
`TestRequireAdminCookie` (table-driven, real `security.NewTokenManager`):
- no cookie -> 303 to `/admin/ui/login`
- empty cookie -> 303
- garbage cookie -> 303 + clears `admin_session`
- expired token (negative-TTL manager) -> 303 + clear
- customer role token -> 303 + clear
- valid admin token -> next runs (200, context carries user id + role)
- no cookie + `HX-Request: true` -> 200 + `HX-Redirect: /admin/ui/login`
- garbage cookie + HTMX -> 200 + `HX-Redirect` + clear

### internal/modules/adminui/handler_test.go
- `TestNewHandler_parsesTemplates` — no parse error.
- `TestGETCategories_authenticated` — 200, HTML Content-Type, body contains both category
  names, the add form, and `hx-post="/admin/ui/categories"`.
- `TestGETCategories_unauthenticated_redirects` — 303 to `/admin/ui/login`.
- `TestPOSTLogin_success` — 303 + `HX-Redirect` to list + `Set-Cookie: admin_session; HttpOnly`.
- `TestPOSTLogin_invalidCredentials` — 200, generic error, no Set-Cookie, password not echoed.
- `TestPOSTCategories_createSuccess` — 200, single `<tr>` with the new name.
- `TestPOSTCategories_validationError` — 200, add form with the error.
- `TestPUTCategories_preservesActiveState` — asserts the recorded `UpdateCategory` carries
  `IsActive == false` and the returned `<tr>` shows the "Activate" affordance.
- `TestXSS_createCategory` — body contains `&lt;script&gt;`, not the raw tag.
- `TestXSS_editRow_attributeContext` — escaped form appears in the `value="..."` attribute.
- `TestCSRF_missingToken` / `TestCSRF_mismatchedToken` — 403.
- `TestDELETECategory_callsSetActive` — handler calls `SetActive(active=false)` (not
  DeleteCategory), 200, inactive `<tr>` with "Activate".
- `TestDELETECategory_notFound` — `SetActive` returns `ErrNotFound` -> 404 + `HX-Reswap: none`.
- `TestEditForm_notFound` — 404 + `HX-Reswap: none`.
- `TestEditForm_malformedID` — 400 + `HX-Reswap: none`.
- `TestPOSTLogout_clearsCookie` — 303 to login + `Set-Cookie` clearing `admin_session`
  (`Max-Age=0`, `Path=/admin/ui`).

```
$ go test ./internal/modules/adminui/... -v
--- PASS: TestRequireAdminCookie (0.00s)   [8 subtests]
--- PASS: TestNewHandler_parsesTemplates
--- PASS: TestGETCategories_authenticated
--- PASS: TestGETCategories_unauthenticated_redirects
--- PASS: TestPOSTLogin_success
--- PASS: TestPOSTLogin_invalidCredentials
--- PASS: TestPOSTCategories_createSuccess
--- PASS: TestPOSTCategories_validationError
--- PASS: TestPUTCategories_preservesActiveState
--- PASS: TestXSS_createCategory
--- PASS: TestXSS_editRow_attributeContext
--- PASS: TestCSRF_missingToken
--- PASS: TestCSRF_mismatchedToken
--- PASS: TestDELETECategory_callsSetActive
--- PASS: TestDELETECategory_notFound
--- PASS: TestEditForm_notFound
--- PASS: TestEditForm_malformedID
--- PASS: TestPOSTLogout_clearsCookie
PASS
ok  github.com/MustafaKheda/go-connect-too-backend/internal/modules/adminui
```

## Notes

- Cookie: `admin_session` is `HttpOnly`, `SameSite=Lax`, `Path=/admin/ui`, `Secure` only when
  `cfg.AppEnv == "production"`. The JWT is issued via the shared `TokenManager` by the existing
  `auth.Service.LoginAdmin` and validated on every protected request with role check for
  `users.RoleAdmin`.
- CSRF: double-submit cookie (`admin_csrf`, non-HttpOnly, same attributes) compared with
  `subtle.ConstantTimeCompare`; a mismatch returns 403 + `HX-Refresh: true`. The login POST is
  exempt.
- All user data is rendered through `html/template` auto-escaping; no `template.HTML`/raw-HTML
  bypass is applied to any user value.
- The existing JSON API auth under `/api/v1` is unchanged.
- Cookie `MaxAge` uses `int(ttl.Seconds())`; the session TTL default (15m) mirrors the config
  default `JWT_ACCESS_TTL_MINUTES=15`, and the JWT `exp` is authoritative for session expiry.
