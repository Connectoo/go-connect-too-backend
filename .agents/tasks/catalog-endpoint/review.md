# Public catalog endpoint: active categories with nested approved-provider services

Adds a new self-contained `catalog` module exposing `GET /api/v1/catalog` as a public, unauthenticated endpoint. It returns every active category, each with its nested active services, where a service appears only if its owning employee is `VerificationApproved`. The data comes from a single `categories → employee_services → employee_profiles` JOIN (no N+1); the service layer groups the flat rows into the nested `{ categories: [ { ..., services: [ { ..., provider } ] } ] }` DTO. Optional `lat`/`lng`/`radius_km`/`pincode`/`zone_id` params are parsed and validated (400 on malformed) but deliberately not applied — location filtering is deferred and the response shape is fixed now so it won't change when filtering lands.

Watch for: nothing blocking. The approved-employee gate correctly uses the `employees.VerificationApproved` constant (confirmed), empty categories are intentionally included with `services: []` (confirmed, documented), and the filter params are genuine no-ops at every layer (confirmed). One pre-existing, unrelated test failure in `internal/shared/middleware` is noted in the verification evidence and is out of scope for this change (confirmed via the diff touching no middleware files).

**Verdict**: APPROVED

## High-level view

The module mirrors the existing `public` module precedent: a composite read-only aggregator mounted at the `/api/v1` root with no `TokenManager`, so it inherits no auth middleware. Layering is clean — the handler only parses/validates and delegates, the service does the grouping, and the repository owns the one SQL statement.

The gating is a faithful mirror of `services/browse_repository.go`: the active-service filter sits in the `employee_services` ON clause and the approved-employee filter in the `employee_profiles` ON clause, bound to `employees.VerificationApproved` rather than a literal. A LEFT JOIN plus a `(es.id IS NULL OR ep.id IS NOT NULL)` guard keeps genuinely empty categories while dropping services whose employee isn't approved.

The DTO is snake_case and matches the conventions already used in `employees` (`display_name`, `average_rating`, `total_reviews`). `average_rating` is `*float64` so a null rating serializes as JSON `null`, and `services` is tagged without `omitempty` and initialized to a non-nil slice so empty categories always emit `[]`.

Param validation matches `services.Handler.listPublic`: float parsing for lat/lng/radius_km, UUID parsing for zone_id, `response.Error(..., CodeValidationError)` on failure, and a `radius_km` default of 10 applied only when both lat and lng are present. The parsed filter is threaded through the service into the repository, where it is explicitly discarded with a comment marking the future filtering slot.

Both `expected_routes.go` and `openapi.yaml` gained the `GET /catalog` entry, so the route-coverage and spec-coverage tests exercise the endpoint end to end.

<details>
<summary>Issues (1)</summary>

1. **Pre-existing unrelated test failure** — `internal/shared/middleware` fails to build (`cors_test.go: undefined: originAllowed`) per the verification evidence; it is not touched by this diff and is out of scope. No action required for this change, but worth tracking separately.

</details>

<details>
<summary>Details</summary>

## Layering and module placement

Handler parses/validates and delegates, service grouping lives in `groupRows`/`buildService`, and the single SQL statement lives in the repository — matching the plan's three-layer split. Placing this in a new `catalog` module rather than extending `categories` or `services` matches the stated rationale (the response joins three domains and is the natural output of none) and mirrors the `public` read-only aggregator.

## Approved-employee + active gating

The repository SQL reproduces the `services/browse_repository.go` gate exactly:

```sql
LEFT JOIN employee_services es
       ON es.category_id = c.id
      AND es.is_active = true
LEFT JOIN employee_profiles ep
       ON ep.id = es.employee_id
      AND ep.verification_status = $1
WHERE c.is_active = true
  AND (es.id IS NULL OR ep.id IS NOT NULL)
```

`$1` binds to `employees.VerificationApproved` (confirmed `"approved"` in `employees/model.go`), not a hardcoded string. The correctness-critical interaction: because the approval predicate sits in the `ep` ON clause, a service owned by a non-approved employee yields a row with `es.id` set but `ep.id` NULL, and the `(es.id IS NULL OR ep.id IS NOT NULL)` guard discards exactly those rows while preserving rows where `es.id` is itself NULL (a category with no qualifying service). All referenced columns — `categories.is_active`, `employee_services.category_id/is_active/created_at`, `employee_profiles.display_name/average_rating/total_reviews` — exist in the migrations.

## Empty-category decision

Enforced in two places that agree: the LEFT JOIN keeps the category row in SQL, and `groupRows` initializes `Services` to `[]CatalogService{}` and only appends when `row.ServiceID != nil`. The `CatalogCategory.Services` JSON tag omits `omitempty`, so the field serializes as `[]` rather than `null`. Plan, verification doc, and code state the decision consistently.

## DTO shape and nil handling

Field names are snake_case and consistent with `employees/dto.go` (`display_name`, `average_rating`, `total_reviews`, `employee_id`, `duration_minutes`). `AverageRating` is `*float64`, so a NULL `average_rating` from the DB flows through the pointer scan into the row and serializes as JSON `null` — the service test asserts this with a nil-rating service. `DisplayName` is a plain `string` defaulting to `""` for a stable provider shape, matching the documented decision.

`buildService` guards every optional field with a nil check even though the SQL guarantees these are non-NULL whenever `service_id` is present (the columns are `NOT NULL` on `employee_services`). Defensive rather than necessary, but it avoids a panic if the query ever changes.

## Param validation and deferred filtering

Validation mirrors `services.Handler.listPublic`: `strconv.ParseFloat` for lat/lng/radius_km, `uuid.Parse` for zone_id, each failure returning `response.Error(w, http.StatusBadRequest, "Invalid <param>", sharederrors.CodeValidationError)`. Empty params are skipped (treated as absent), and `radius_km` defaults to 10 only when both lat and lng are present — matching the plan. The handler test covers malformed lat, malformed zone_id, malformed radius_km (all 400 `VALIDATION_ERROR`), plus valid and absent-param 200 cases.

The filter is a true no-op end to end: the service passes it to the store unchanged, and `ListCatalog` discards it with `_ = filter` and a comment marking where zone/coords clauses will slot in. The SQL binds only `$1` (the approval status), so no filter value can influence the result set today.

## Routing and auth posture

`RegisterRoutes` takes only `(chi.Router, *Handler)` — no `*security.TokenManager` — identical to `public.RegisterRoutes`, and in `server.go` it is mounted directly inside the `/api/v1` block next to `public.RegisterRoutes`, outside any authenticated sub-router, so the endpoint is reachable without a token. For a read-only catalog of already-public data this is the intended posture, and no credentials or trust-boundary surfaces are touched. chi flattens the registration to `GET /catalog`, matching the `ExpectedAPIRoutes` entry.

## Route and spec coverage

`expected_routes.go` adds `"GET /catalog"` and `openapi.yaml` adds a `/catalog` GET operation (tag `API`, 200 `SuccessEnvelope`, 400 `ValidationError`, 500 `InternalError`), modeled on the existing `/services` entry. Per the verification evidence, `TestMountedRoutesMatchExpected` and `TestOpenAPICoversExpectedRoutes` both pass, which means the route is actually mounted and documented, not just listed.

## Test coverage

The service test covers the behaviors that matter for grouping: multiple categories keep query order, services nest under the right category with correct provider mapping, a nil `average_rating` stays nil, and an empty category yields a non-nil empty slice. The handler test covers param validation and the happy path. Verification evidence reports `gofmt -l .` clean, `go build ./...` success, and the catalog + app test packages passing.

Not tested: the repository SQL itself is never exercised (no live-DB or sqlmock test), so the JOIN/guard logic and the pointer scans are validated only by reading, not by execution. This is consistent with the rest of the codebase's mock-store testing style and acceptable, but the empty-category guard and the non-approved-employee drop are correctness-critical and currently rest on review alone.

</details>

<details>
<summary>File map</summary>

- `internal/modules/catalog/model.go` — `CatalogFilter` and flat `CatalogRow` with pointer-typed optional service/provider fields.
- `internal/modules/catalog/dto.go` — nested snake_case response DTOs; `services` non-omitempty, `average_rating` as `*float64`.
- `internal/modules/catalog/errors.go` — `ErrValidation` sentinel.
- `internal/modules/catalog/repository.go` — single JOIN query, approval gate bound to the constant, filter accepted but discarded.
- `internal/modules/catalog/service.go` — `CatalogStore` interface + `groupRows`/`buildService` grouping.
- `internal/modules/catalog/handler.go` — thin handler, param parse/validate, radius default, error writer.
- `internal/modules/catalog/routes.go` — public `r.Get("/catalog", ...)`, no auth.
- `internal/modules/catalog/service_test.go`, `handler_test.go` — grouping, empty-store, and param tests.
- `internal/app/server.go` — module wiring + public route registration next to `public`.
- `internal/app/expected_routes.go` — adds `GET /catalog`.
- `internal/app/spec/openapi.yaml` — adds `/catalog` GET operation.

Full diff: `git show d9859bf`.

</details>
