package catalog

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/MustafaKheda/go-connect-too-backend/internal/modules/employees"
)

// Repository reads the public catalog from PostgreSQL.
type Repository struct {
	db *sql.DB
}

// NewRepository creates a catalog repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// catalogSelect joins categories with their active services and the approved
// employees that own them. The approved-employee gate lives in the
// employee_profiles ON clause (mirroring services.publicServiceJoin); the
// (es.id IS NULL OR ep.id IS NOT NULL) guard then drops services owned by a
// non-approved employee while still keeping genuinely empty categories.
const catalogSelect = `
	SELECT
		c.id                AS category_id,
		c.name              AS category_name,
		c.description       AS category_description,
		es.id               AS service_id,
		es.title            AS service_title,
		es.description      AS service_description,
		es.price            AS service_price,
		es.duration_minutes AS service_duration_minutes,
		ep.id               AS employee_id,
		ep.display_name     AS provider_display_name,
		ep.average_rating   AS provider_average_rating,
		ep.total_reviews    AS provider_total_reviews
	FROM categories c
	LEFT JOIN employee_services es
		   ON es.category_id = c.id
		  AND es.is_active = true
	LEFT JOIN employee_profiles ep
		   ON ep.id = es.employee_id
		  AND ep.verification_status = $1
	WHERE c.is_active = true
	  AND (es.id IS NULL OR ep.id IS NOT NULL)
	ORDER BY c.name ASC, es.created_at DESC NULLS LAST`

// ListCatalog returns the full catalog as flat rows in category order.
//
// The filter arg is accepted but intentionally not applied yet: future
// zone/coords filtering (zone via filter.Pincode/filter.ZoneID, coords via
// filter.Lat/filter.Lng/filter.RadiusKm) will slot in as additional AND-ed
// WHERE clauses here, driven by these already-parsed-and-validated params.
func (r *Repository) ListCatalog(ctx context.Context, filter CatalogFilter) ([]CatalogRow, error) {
	_ = filter // deferred: zone/coords filtering wires in here

	rows, err := r.db.QueryContext(ctx, catalogSelect, employees.VerificationApproved)
	if err != nil {
		return nil, fmt.Errorf("list catalog: %w", err)
	}
	defer rows.Close()

	var out []CatalogRow
	for rows.Next() {
		var row CatalogRow
		if err := rows.Scan(
			&row.CategoryID,
			&row.CategoryName,
			&row.CategoryDescription,
			&row.ServiceID,
			&row.ServiceTitle,
			&row.ServiceDescription,
			&row.ServicePrice,
			&row.ServiceDurationMinutes,
			&row.ProviderEmployeeID,
			&row.ProviderDisplayName,
			&row.ProviderAverageRating,
			&row.ProviderTotalReviews,
		); err != nil {
			return nil, fmt.Errorf("scan catalog row: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate catalog rows: %w", err)
	}
	if out == nil {
		out = []CatalogRow{}
	}
	return out, nil
}
