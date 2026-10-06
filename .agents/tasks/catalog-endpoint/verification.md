# Verification: Public `GET /api/v1/catalog`

## What was implemented

New self-contained module `internal/modules/catalog/` (thin handler -> service -> repository),
mounted as a PUBLIC route (no auth middleware) alongside the existing public routes.

Files created:
- `internal/modules/catalog/model.go` — `CatalogFilter`, flat `CatalogRow`.
- `internal/modules/catalog/dto.go` — nested `CatalogResponse` / `CatalogCategory` / `CatalogService` / `CatalogProvider` (snake_case).
- `internal/modules/catalog/errors.go` — `ErrValidation`.
- `internal/modules/catalog/repository.go` — single JOIN query (no N+1); mirrors the approved-employee + active-service gate from `services/browse_repository.go`, binds `$1` to `employees.VerificationApproved` (constant, not a literal). Future zone/coords filter slot is marked in `ListCatalog`.
- `internal/modules/catalog/service.go` — `CatalogStore` interface + grouping of flat rows into the nested DTO.
- `internal/modules/catalog/handler.go` — thin handler; parses & validates `lat`, `lng`, `radius_km` (float), `zone_id` (uuid), `pincode` (string); malformed -> HTTP 400 `VALIDATION_ERROR`; `radius_km` defaults to 10 when lat/lng present. Params parsed but NOT applied (deferred).
- `internal/modules/catalog/routes.go` — `r.Get("/catalog", h.getCatalog)` public.
- `internal/modules/catalog/service_test.go`, `handler_test.go` — table-driven tests.

Files modified:
- `internal/app/server.go` — import + repo/svc/handler wiring + `catalog.RegisterRoutes(r, catalogHandler)` next to `public.RegisterRoutes`.
- `internal/app/expected_routes.go` — added `"GET /catalog"`.
- `internal/app/spec/openapi.yaml` — added `/catalog` get operation (200 SuccessEnvelope, 400 ValidationError, 500 InternalError).

## Design decisions followed from plan.md

- Empty categories INCLUDED with `services: []` (LEFT JOIN + slice initialized to non-nil).
- Provider `display_name` is `string` defaulting to `""` for a stable shape; `average_rating` is `*float64` (nil -> JSON null).
- Location params are deferred no-ops; the exact slot for future filtering is commented in `catalog.Repository.ListCatalog`.

## Commands run (from repo root)

- `gofmt -l .` -> no output (clean). PASS
- `go build ./...` -> success. PASS
- `go test ./internal/modules/catalog/...` -> ok (grouping, empty-store, and handler param tests all pass). PASS
- `go test ./internal/app/...` -> ok (`TestMountedRoutesMatchExpected` and `TestOpenAPICoversExpectedRoutes` pass). PASS
- `go test ./...` -> all packages pass EXCEPT one PRE-EXISTING, UNRELATED failure:
  `internal/shared/middleware` fails to build with `cors_test.go:26: undefined: originAllowed`.
  This package was not touched by this task (confirmed via `git status`); the test references a
  function `originAllowed` that does not exist in the non-test source. Not introduced by the catalog change.

No live DB was required: the repository is not exercised by tests (service layer tests mock `CatalogStore`;
handler tests use an in-memory mock store). The openapi/routes tests and all pure-logic tests pass.
