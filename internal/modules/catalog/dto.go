package catalog

import "github.com/google/uuid"

// CatalogResponse is the public catalog payload: categories with nested services.
type CatalogResponse struct {
	Categories []CatalogCategory `json:"categories"`
}

// CatalogCategory is an active category and its bookable services. Services is
// always a non-nil slice so empty categories serialize as "services": [].
type CatalogCategory struct {
	ID          uuid.UUID        `json:"id"`
	Name        string           `json:"name"`
	Description *string          `json:"description,omitempty"`
	Services    []CatalogService `json:"services"`
}

// CatalogService is an active service from an approved employee.
type CatalogService struct {
	ID              uuid.UUID       `json:"id"`
	Title           string          `json:"title"`
	Description     *string         `json:"description,omitempty"`
	Price           float64         `json:"price"`
	DurationMinutes int             `json:"duration_minutes"`
	Provider        CatalogProvider `json:"provider"`
}

// CatalogProvider is the provider summary attached to a service. DisplayName
// defaults to "" when the profile has none so the shape is always stable.
type CatalogProvider struct {
	EmployeeID    uuid.UUID `json:"employee_id"`
	DisplayName   string    `json:"display_name"`
	AverageRating *float64  `json:"average_rating"`
	TotalReviews  int       `json:"total_reviews"`
}
