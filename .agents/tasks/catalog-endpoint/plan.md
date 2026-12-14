# Implementation Plan: Public Catalog Endpoint (`GET /api/v1/catalog`)

## Goal

Add one public, unauthenticated endpoint that returns the FULL catalog customers can
book: all active categories, each with its nested active services (only from APPROVED
employees), and a provider summary on each service. It backs a mobile
"select location -> browse" screen. Location filtering is DEFERRED: the endpoint
accepts optional filter params now but ignores them (no-op), so the response shape
never changes when real filtering lands later.

## Design decisions (with rationale)

### 1. Placement: new dedicated module `internal/modules/catalog/`

Create a new module rather than extending `categories` or `services`.
- The endpoint joins THREE domains (categories + employee_services + employee_profiles)
  and produces a composite nested DTO that is not the natural response of any single
  existing module. Putting it in `categories` would make the categories repo depend on
  services/employees; putting it in `services` inverts the natural ownership (the top
  level is categories, not services).
- A thin, self-contained module keeps the existing modules' layering clean and mirrors
  the precedent already set by the `public` module, which is itself a composite/read-only
  module that aggregates categories + providers + services for the website. `catalog` is
  the mobile analogue of `public`.
- Reuse (do NOT duplicate): the gating logic — active services owned by APPROVED
  employees — is exactly the JOIN/filter in
  `internal/modules/services/browse_repository.go` (`publicServiceJoin`:
  `employee_services es INNER JOIN employee_profiles ep ON ep.id = es.employee_id
  WHERE es.is_active = true AND ep.verification_status = $1`). The catalog repo copies
  that same JOIN shape and the `employees.VerificationApproved` constant (never hardcode
  `'approved'`). This is an intentional SQL mirror in a new query, not shared code, since
  the catalog query additionally joins `categories` and selects provider summary columns.

### 2. Empty categories: INCLUDE them with an empty `services: []` array

A category with zero matching services is still returned, with `services: []`. Rationale:
the screen is a browse/landing surface where showing the full category taxonomy is
expected, and the task says to default to including them. Implemented with a LEFT JOIN
from `categories` (see SQL below) plus service-layer grouping that always emits a
`services` array (never null). Documented here as the chosen judgment call.

### 3. Query params: PARSE + VALIDATE, but DO NOT filter (no-op)

- `lat` (float), `lng` (float), `radius_km` (float, default 10 when lat/lng present) — future coords mode.
- `pincode` (string) OR `zone_id` (uuid) — future zone mode.
Handler parses them; malformed values (lat/lng/radius_km not a float, zone_id not a UUID)
return HTTP 400 with `response.Error(w, http.StatusBadRequest, "<msg>", sharederrors.CodeValidationError)`,
matching `services.Handler.listPublic`. Absent or valid params -> return the full catalog.
Parsed values are collected into a `CatalogFilter` struct and passed to the service, which
ignores them for now (keeps the signature stable for when filtering is wired in).

### 4. Single SQL query (no N+1)

The repository runs ONE query joining the three tables and returns a flat row set
(category fields + optional service fields + optional provider fields). The service layer
groups the flat rows into the nested DTO in memory. No per-category or per-service follow-up
queries.

Exact SQL (repository `ListCatalog`):

```sql
SELECT
    c.id              AS category_id,
    c.name            AS category_name,
    c.description     AS category_description,
    es.id             AS service_id,
    es.title          AS service_title,
    es.description    AS service_description,
    es.price          AS service_price,
    es.duration_minutes AS service_duration_minutes,
    ep.id             AS employee_id,
    ep.display_name   AS provider_display_name,
    ep.average_rating AS provider_average_rating,
    ep.total_reviews  AS provider_total_reviews
FROM categories c
LEFT JOIN employee_services es
       ON es.category_id = c.id
      AND es.is_active = true
LEFT JOIN employee_profiles ep
       ON ep.id = es.employee_id
      AND ep.verification_status = $1
WHERE c.is_active = true
  AND (es.id IS NULL OR ep.id IS NOT NULL)   -- drop services whose employee is not approved
ORDER BY c.name ASC, es.created_at DESC NULLS LAST;
```

Notes:
- `$1` is bound to `employees.VerificationApproved` (constant, not a literal).
- LEFT JOIN keeps categories with no qualifying services (empty-category decision).
- The `(es.id IS NULL OR ep.id IS NOT NULL)` guard: because the approved-employee filter
  sits in the `employee_profiles` JOIN's ON clause, a service owned by a non-approved
  employee yields a row where `es.id` is set but `ep.id` is NULL; that guard discards it
  while still preserving genuinely empty categories (where `es.id` itself is NULL).
- Scan optional service/provider columns into `sql.Null*` / pointer types (service_id,
  provider_average_rating are nullable). `average_rating` maps to `*float64` exactly like
  `employees.Profile.AverageRating`.

### 5. DTO shape (snake_case, matches existing DTO conventions)

Response data payload (wrapped by the standard `response.JSON` envelope as `data`):

```json
{
  "categories": [
    {
      "id": "<uuid>", "name": "...", "description": "...",
      "services": [
        {
          "id": "<uuid>", "title": "...", "description": "...",
          "price": 123.45, "duration_minutes": 60,
          "provider": {
            "employee_id": "<uuid>", "display_name": "...",
            "average_rating": 4.5, "total_reviews": 12
          }
        }
      ]
    }
  ]
}
```

Go DTOs in `internal/modules/catalog/dto.go`:
- `CatalogResponse{ Categories []CatalogCategory `json:"categories"` }`
- `CatalogCategory{ ID uuid.UUID `json:"id"`; Name string `json:"name"`;
  Description *string `json:"description,omitempty"`; Services []CatalogService `json:"services"` }`
- `CatalogService{ ID uuid.UUID `json:"id"`; Title string `json:"title"`;
  Description *string `json:"description,omitempty"`; Price float64 `json:"price"`;
  DurationMinutes int `json:"duration_minutes"`; Provider CatalogProvider `json:"provider"` }`
- `CatalogProvider{ EmployeeID uuid.UUID `json:"employee_id"`; DisplayName string `json:"display_name"`;
  AverageRating *float64 `json:"average_rating"`; TotalReviews int `json:"total_reviews"` }`
  (`DisplayName` is `*string` on the model; when nil, emit "" — mirror how `public` treats it, or keep it `*string` with `omitempty`. Choose `string` defaulting to "" so `provider` always has a stable shape; document in code.)

`Services` is tagged WITHOUT `omitempty` so empty categories serialize `"services": []`,
never `null` — enforced by initializing the slice to `[]CatalogService{}` in grouping.

## Where the future zone/coords filter slots in (one line)

In `catalog.Repository.ListCatalog`: add `AND`-ed WHERE clauses driven by the already-parsed
`CatalogFilter` fields — zone mode via `pincode`/`zone_id`, coords mode via `lat`/`lng`/`radius_km`
using `internal/modules/location.DistanceKm` (or PostGIS) — passed through unchanged from
`catalog.Service.GetCatalog`, which already receives the parsed-and-validated filter today.

---

## Ordered implementation steps

- [ ] 1. Create the catalog module skeleton: model, DTOs, and errors.
      Define `CatalogFilter` (Lat, Lng, RadiusKm `*float64`; Pincode `*string`; ZoneID `*uuid.UUID`)
      in model.go; the response DTOs from the "DTO shape" section in dto.go; and
      `ErrValidation = errors.New("validation error")` in errors.go (mirror
      `internal/modules/services/errors.go`). No behavior yet.
      Files: `internal/modules/catalog/model.go`, `internal/modules/catalog/dto.go`, `internal/modules/catalog/errors.go`
      Verify: `go build ./...` from repo root succeeds.

- [ ] 2. Create the repository with the single JOIN query.
      Add `catalog.Repository` with `NewRepository(db *sql.DB)` and
      `ListCatalog(ctx, filter CatalogFilter) ([]CatalogRow, error)` running the exact SQL
      above, binding `$1` to `employees.VerificationApproved`, scanning nullable
      service/provider columns into pointer/`sql.Null*` types, and returning a flat
      `[]CatalogRow` (internal row struct: category fields always set, service/provider
      fields optional). Mirror scan/`rows.Err()`/nil-slice handling from
      `services/browse_repository.go`. The `filter` arg is accepted but unused in the WHERE
      clause for now (no-op), leaving the slot described above.
      Files: `internal/modules/catalog/repository.go`
      Verify: `go build ./...` succeeds.

- [ ] 3. Create the service layer with grouping logic.
      Add `catalog.Service` with a `CatalogStore` interface (`ListCatalog(ctx, CatalogFilter)
      ([]CatalogRow, error)`) so it is mockable, `NewService(store CatalogStore)`, and
      `GetCatalog(ctx, filter CatalogFilter) (*CatalogResponse, error)`. GetCatalog calls the
      store, then groups flat rows into `CatalogResponse`: preserve category order from the
      query, create one `CatalogCategory` per distinct category (init `Services` to
      `[]CatalogService{}`), and append a `CatalogService` (with nested `CatalogProvider`)
      for every row that has a non-nil service id. Rows with nil service id contribute an
      empty-services category only. The filter is passed through unchanged (ignored for now).
      Files: `internal/modules/catalog/service.go`
      Verify: `go build ./...` succeeds.

- [ ] 4. Create the thin handler that parses + validates query params.
      Add `catalog.Handler` with `NewHandler(svc *Service, log *slog.Logger)` and a
      `getCatalog` method. Parse `lat`,`lng`,`radius_km` with `strconv.ParseFloat`, `zone_id`
      with `uuid.Parse`, `pincode` as string; on any malformed value call
      `response.Error(w, http.StatusBadRequest, "Invalid <param>", sharederrors.CodeValidationError)`
      and return (match `services.Handler.listPublic`). Default `radius_km` to 10 when lat/lng
      present and radius absent. Build `CatalogFilter`, call `svc.GetCatalog`, and on success
      `response.JSON(w, http.StatusOK, "Catalog loaded", res)`. Add a `writeServiceError`
      helper mirroring other handlers (default 500 with `CodeInternalError`, log via `h.log`).
      Files: `internal/modules/catalog/handler.go`
      Verify: `go build ./...` succeeds.

- [ ] 5. Add the public route registration.
      Add `RegisterRoutes(r chi.Router, h *Handler)` mounting `r.Get("/catalog", h.getCatalog)`
      — PUBLIC, no auth middleware (signature matches `public.RegisterRoutes`, which also takes
      no `*security.TokenManager`).
      Files: `internal/modules/catalog/routes.go`
      Verify: `go build ./...` succeeds.

- [ ] 6. Wire the module into the server.
      In `internal/app/server.go`, add the import, construct
      `catalogRepo := catalog.NewRepository(sqlDB)`, `catalogSvc := catalog.NewService(catalogRepo)`,
      `catalogHandler := catalog.NewHandler(catalogSvc, log)` near the other repo/svc/handler
      wiring, and inside the `s.router.Route("/api/v1", ...)` block add
      `catalog.RegisterRoutes(r, catalogHandler)` (place it next to `public.RegisterRoutes`).
      Files: `internal/app/server.go`
      Verify: `go build ./...` succeeds.

- [ ] 7. Register the route in the expected-routes list and OpenAPI spec.
      Add `"GET /catalog"` to `ExpectedAPIRoutes` in `internal/app/expected_routes.go`.
      Add a `/catalog` path with a `get` operation to `internal/app/spec/openapi.yaml`,
      modeled on the existing `/services` entry (tag `API`, summary `GET /catalog`, `200`
      SuccessEnvelope, `400` ValidationError, `500` InternalError).
      Files: `internal/app/expected_routes.go`, `internal/app/spec/openapi.yaml`
      Verify: `go test ./internal/app/...` — `TestMountedRoutesMatchExpected` and
      `TestOpenAPICoversExpectedRoutes` pass (both assert the new route end-to-end).

- [ ] 8. Add table-driven service-layer unit tests (mock the store, no live DB).
      In `internal/modules/catalog/service_test.go` add a `mockCatalogStore` implementing
      `CatalogStore` (returns a canned `[]CatalogRow`), following the `services/service_test.go`
      mock style. Cover: (a) categories group correctly with their nested services and provider
      summary; (b) a category with no rows / only nil-service rows yields `services: []` (empty,
      not nil) — the empty-category decision; (c) multiple categories keep query order; (d) a
      provider with nil `average_rating` serializes correctly. Add a handler-level param test
      (httptest) asserting malformed `lat` and malformed `zone_id` each produce HTTP 400 with
      `VALIDATION_ERROR`, and that absent params return 200 (store can be a mock returning empty).
      Files: `internal/modules/catalog/service_test.go` (and optionally `handler_test.go` for the param cases)
      Verify: `go test ./internal/modules/catalog/...` — all new tests pass.

- [ ] 9. Final verification across the repo.
      Files: none (verification only)
      Verify, from repo root: `gofmt -l .` prints nothing (all files formatted),
      `go build ./...` succeeds, and `go test ./...` passes.

## Files summary

Create:
- `internal/modules/catalog/model.go`
- `internal/modules/catalog/dto.go`
- `internal/modules/catalog/errors.go`
- `internal/modules/catalog/repository.go`
- `internal/modules/catalog/service.go`
- `internal/modules/catalog/handler.go`
- `internal/modules/catalog/routes.go`
- `internal/modules/catalog/service_test.go` (+ optional `handler_test.go`)

Modify:
- `internal/app/server.go` (import + wiring + route registration)
- `internal/app/expected_routes.go` (add `"GET /catalog"`)
- `internal/app/spec/openapi.yaml` (add `/catalog` get operation)

## Reused existing code (do not duplicate)

- Approved-employee + active-service JOIN/filter pattern: `internal/modules/services/browse_repository.go` (`publicServiceJoin`).
- `employees.VerificationApproved` constant and `employees.Profile` fields (`DisplayName`, `AverageRating *float64`, `TotalReviews`): `internal/modules/employees/model.go`.
- Public composite module precedent + no-auth route signature: `internal/modules/public/`.
- Param-parse + validation-error response pattern: `internal/modules/services/handler.go` (`listPublic`).
- Response envelope helpers: `internal/shared/response` (`JSON`, `Error`) and `internal/shared/errors` (`CodeValidationError`, `CodeInternalError`).
- Mock-store test style: `internal/modules/services/service_test.go`.
- Future coords helper (NOT used yet): `internal/modules/location/geo.go` (`DistanceKm`).
