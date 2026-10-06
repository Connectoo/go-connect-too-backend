# Design Review — Admin UI Categories (HTMX server-rendered panel)

Reviewed: `/.agents/tasks/adminui-categories/design.md`
Reviewer: design-review subagent (fresh context, source-verified)

## Verdict

APPROVED — no HIGH or MEDIUM findings. Three NITs below are optional polish; none block
implementation. The design is a second revision pass and the targeted concerns from the task
prompt all check out against the actual source.

## Task-prompt concerns — point-by-point

1. **Cookie-auth middleware validates JWT with TokenManager every request + enforces RoleAdmin,
   mirroring Authenticate+RequireRole but cookie-sourced.** CONFIRMED. Section 7.3 reads the
   `admin_session` cookie, calls `tokens.ParseAccessToken(value)` on every request (step 2), and
   rejects `claims.Role != users.RoleAdmin` (step 3). This mirrors
   `middleware.Authenticate` (`internal/shared/middleware/auth.go`, which does
   `tokens.ParseAccessToken` then stashes `ContextKeyUserID`/`ContextKeyRole`) and
   `RequireRole(users.RoleAdmin)`. The design reuses the exact same context keys (step 4), so
   downstream reads match the JSON API. There is no server session store to go stale — validation
   is genuinely per-request.

2. **Cookie flags (HttpOnly, SameSite=Lax, Secure gated on APP_ENV).** CONFIRMED. Section 7.2:
   `HttpOnly: true`, `SameSite: http.SameSiteLaxMode`, `Secure: secureCookie` where
   `secureCookie = cfg.AppEnv == "production"`. `config.go` sets `AppEnv` default `"development"`
   (verified) and `"production"` is the marker already used in `server.go` (verified — e.g. OTP
   provider gating and docs gating). `MaxAge: int(cfg.JWTAccessTTL.Seconds())` with the correct
   duration-to-seconds note; `cfg.JWTAccessTTL` is indeed a `time.Duration`
   (`time.Duration(accessTTLMin) * time.Minute`, verified in `config.go`).

3. **CSRF on mutating routes, or explicit tradeoff.** CONFIRMED. Section 8.5 implements a
   double-submit cookie (`admin_csrf`, non-HttpOnly, `crypto/rand` 32-byte base64url token,
   `subtle.ConstantTimeCompare`), injected into HTMX requests via `htmx:configRequest` as
   `X-CSRF-Token`, with the login POST explicitly exempt (no session yet) and relying on
   SameSite=Lax. The fallback stance (SameSite-only) is stated and consciously rejected. The
   cookie `Path: "/admin/ui"` is correctly justified so it is returned on nested mutation paths.

4. **Reuses existing categories Service and auth credential-check rather than reimplementing.**
   CONFIRMED. Login calls `authSvc.LoginAdmin` (verified: `login(ctx, req, users.RoleAdmin)` does
   `GetByEmailAndRole` + `security.CheckPassword` + active/deactivated checks + `issueTokens`), so
   no new password verification. CRUD goes through `categories.Service`
   (`CreateCategory`/`UpdateCategory`/`GetCategory`/`SetActive`/`ListAll`). The three new service
   methods (section 4) are additive and keep CRUD in the categories module.

5. **Does not weaken existing JSON API auth.** CONFIRMED. `categories/routes.go` keeps
   `Authenticate`+`RequireRole(RoleAdmin)` on `/api/v1/admin/categories`. The admin UI mounts at
   a separate top-level `/admin/ui` group in `server.go` (sibling of `/api/v1`), touches no
   existing route, and `middleware.Authenticate`/`RequireRole` are unchanged. No path collision
   (`/api/v1/admin/categories` vs `/admin/ui/categories`).

6. **Templates auto-escape user data, no raw-HTML bypass.** CONFIRMED as a design rule. Section
   8.2 forbids `template.HTML`/`template.JS`/`template.URL` on any user value, calls out
   attribute-context escaping for `{{.Name}}` in `value="..."` and `hx-*` attributes, and backs
   it with a handler test asserting `&lt;script&gt;` appears (incl. inside an attribute value) and
   the raw tag does not. `.ID` is `uuid.UUID` (safe). This is enforceable only by the stated code
   review + test, which the design includes.

7. **Addresses routes_openapi_test consistency.** CONFIRMED. `routes_openapi_test.go` verified:
   `collectRoutes(srv.router, "/api/v1")` filters by the `/api/v1` prefix, and
   `TestOpenAPICoversExpectedRoutes` iterates `ExpectedAPIRoutes` only. A top-level `/admin/ui`
   group is invisible to both assertions, so no `expected_routes.go` or `openapi.yaml` edit is
   needed. Section 10 states this correctly and the mount-site comment prevents a future "fix".

## Findings

1. NIT — `CountActive` mischaracterized as part of the store contract.
   Section 3 says the repository has `CountActive` (true — it is on `*Repository` in
   `admin_repository.go`), and section 4.1 instructs the mock to "derive
   `ListActive`/`ListAll`/`CountActive`/`GetByID` from `byName`." But `CountActive` is NOT a method
   on the `CategoryStore` interface (verified in `service.go`: the interface is
   `ListActive, Create, GetByID, Update, Delete`). It exists on the mock only as an extra,
   interface-unrelated method and is not called by `categories.Service`.
   Impact: none functionally — the instruction to make `byName` the single source of truth is
   still correct; just do not imply `CountActive` is a store-contract method.
   Fix: reword section 4.1 to "derive `ListActive`/`ListAll`/`GetByID` (and the mock's helper
   `CountActive`) from `byName`," and in section 3 note `CountActive` is a `*Repository` method
   not on the `CategoryStore` interface.

2. NIT — mock `GetByID` dual-store scan description vs. the as-written fix.
   Section 4.1 accurately describes the current mock quirk (verified: `GetByID` scans the `active`
   value-copy slice first, then `byName` pointers, so it can return a stale copy; `Update`/`Delete`
   mutate only `byName`). The prescribed fix (drop `active`, derive everything from `byName`) is
   correct, but the design does not state that `Delete`'s current implementation mutates the
   `*Category` returned by `GetByID` (verified: `existing.IsActive = false` on the pointer) — after
   the refactor `GetByID` must return a copy while `Delete`/`Update` must write back into the map,
   or the existing `Delete` test behavior changes.
   Impact: low — an implementer following "single source of truth = `byName`" will likely get this
   right, but the write-back semantics are left implicit.
   Fix: add one sentence to section 4.1: "After the refactor, `GetByID` returns a copy from
   `byName`; `Update`/`Delete`/`SetActive` write the mutated value back into `byName` under the
   name key so subsequent reads observe the change."

3. NIT — login redirect depends on the CSRF cookie being set by the subsequent GET, not stated.
   The CSRF cookie `admin_csrf` is issued only on authenticated full-page GETs (section 8.5). The
   login POST (section 7.1) redirects to `GET /admin/ui/categories`, which issues the cookie, so
   the first mutation is protected. This chain is correct but implicit.
   Fix: add a sentence to section 8.5 noting the post-login redirect to `listPage` is what seeds
   the first `admin_csrf` cookie, so no mutation can occur before a token exists.

## Verified assumptions

- `categories.Service` methods and signatures (`ListActive`, `CreateCategory`, `UpdateCategory`,
  `DeleteCategory`) match `service.go`. `DeleteCategory(ctx, id) error` returns only an error, and
  `Repository.Delete` issues `UPDATE ... SET is_active=false` with no `RETURNING` — confirming the
  design's rationale (section 8.4) for using `SetActive` instead so the delete handler has a row
  to render.
- `UpdateCategory` defaults `is_active` to `true` when `req.IsActive == nil` (verified in
  `service.go`), confirming the design's requirement (section 8.4) that `update` must pass
  `IsActive: &current.IsActive` to avoid silently reactivating an inactive row.
- `CategoryStore` already includes `GetByID` (verified) — so section 4.2's claim that `GetByID` is
  on the store interface is correct; only `ListAll` and `SetActive` are genuinely new.
- `admin_repository.go` already has `Repository.GetByID` and `Repository.CountActive`; adding
  `Repository.SetActive` with `UPDATE ... RETURNING <categoryColumns>` mapping `sql.ErrNoRows` ->
  `ErrNotFound` is consistent with the existing `Update`/`GetByID` error mapping.
- `security.TokenManager.ParseAccessToken` returns `*AccessClaims{UserID, Role, RegisteredClaims}`,
  HS256-only, and returns an error on expired/invalid tokens (verified in `jwt.go`) — the guard
  middleware's parse-and-reject flow is sound.
- `auth.Service.LoginAdmin` exists and reuses `security.CheckPassword`; `AuthResponse.Tokens.AccessToken`
  is the signed JWT with `Role` claim (verified via `issueTokens` -> `GenerateAccessToken(user.ID, user.Role)`).
- Auth error vars `ErrInvalidCredentials`, `ErrUserInactive`, `ErrValidation` exist (`auth/errors.go`).
- `users.RoleAdmin == "admin"` (verified `users/model.go`).
- `config.Config` has `AppEnv` (default `"development"`) and `JWTAccessTTL` as a `time.Duration`
  (`accessTTLMin * time.Minute`) — the `.Seconds()` conversion for `MaxAge` is required and correct.
- `server.go` constructs `categorySvc`, `authSvc`, and `tokenManager` as locals in `NewServer`, and
  `NewServer` returns only `*Server` (no error) — so `MustNewHandler` wiring preserves the signature.
- `docs.go` uses `//go:embed spec/openapi.yaml`; the templates `//go:embed templates/*.html` mirrors
  this pattern and is valid.
- `routes_openapi_test.go`: both assertions scope to `/api/v1` / `ExpectedAPIRoutes`; a top-level
  `/admin/ui` group is correctly invisible to them.
- `categories/routes.go` existing admin routes keep `Authenticate` + `RequireRole(RoleAdmin)`;
  nothing in the design modifies them.

## Unverified / wrong assumptions

- WRONG (minor): `CountActive` is NOT a `CategoryStore` interface method (Finding 1). The design's
  section 4.1 phrasing implies it is part of the store contract to be derived; it is a
  `*Repository`-only method plus an extra mock method.
- UNVERIFIED (acceptable, design-acknowledged): a seeded active admin user exists to log in with
  (section 14 explicitly makes this an operator responsibility, not part of this change).
- UNVERIFIED (out of scope): the actual SQL for `Repository.ListAll` / `Repository.SetActive`
  against live Postgres is not DB-tested by the new tests (section 11 defers this to the existing
  DB lane / manual smoke, consistent with the "no live DB in new tests" constraint). The query
  shapes mirror existing verified queries, so this is low risk.
- UNVERIFIED (external): HTMX `1.9.x` and Pico.css `v2` CDN availability and the
  `htmx:configRequest` header-injection API behavior are assumed from the ecosystem; standard and
  low risk, but not source-verifiable here.
