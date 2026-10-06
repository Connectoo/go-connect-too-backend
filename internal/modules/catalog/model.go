package catalog

import "github.com/google/uuid"

// CatalogFilter carries the optional location filter params. They are parsed and
// validated by the handler today but not yet applied (location filtering is deferred).
type CatalogFilter struct {
	Lat      *float64
	Lng      *float64
	RadiusKm *float64
	Pincode  *string
	ZoneID   *uuid.UUID
}

// CatalogRow is one flat row from the single catalog JOIN query. Category fields
// are always set; service and provider fields are set only when the category has a
// qualifying service (active service owned by an approved employee).
type CatalogRow struct {
	CategoryID          uuid.UUID
	CategoryName        string
	CategoryDescription *string

	ServiceID              *uuid.UUID
	ServiceTitle           *string
	ServiceDescription     *string
	ServicePrice           *float64
	ServiceDurationMinutes *int

	ProviderEmployeeID    *uuid.UUID
	ProviderDisplayName   *string
	ProviderAverageRating *float64
	ProviderTotalReviews  *int
}
