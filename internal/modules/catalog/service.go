package catalog

import (
	"context"

	"github.com/google/uuid"
)

// CatalogStore reads flat catalog rows.
type CatalogStore interface {
	ListCatalog(ctx context.Context, filter CatalogFilter) ([]CatalogRow, error)
}

// Service builds the nested catalog response from flat rows.
type Service struct {
	store CatalogStore
}

// NewService creates a catalog service.
func NewService(store CatalogStore) *Service {
	return &Service{store: store}
}

// GetCatalog returns active categories with their nested active services from
// approved employees. The filter is passed through unchanged (not applied yet).
func (s *Service) GetCatalog(ctx context.Context, filter CatalogFilter) (*CatalogResponse, error) {
	rows, err := s.store.ListCatalog(ctx, filter)
	if err != nil {
		return nil, err
	}
	return groupRows(rows), nil
}

// groupRows collapses the flat row set into the nested DTO, preserving the
// category order from the query. Each distinct category gets exactly one entry
// with Services initialized to an empty (non-nil) slice; a row with a service id
// appends a service with its nested provider summary.
func groupRows(rows []CatalogRow) *CatalogResponse {
	res := &CatalogResponse{Categories: []CatalogCategory{}}
	indexByCategory := make(map[uuid.UUID]int)

	for _, row := range rows {
		idx, ok := indexByCategory[row.CategoryID]
		if !ok {
			res.Categories = append(res.Categories, CatalogCategory{
				ID:          row.CategoryID,
				Name:        row.CategoryName,
				Description: row.CategoryDescription,
				Services:    []CatalogService{},
			})
			idx = len(res.Categories) - 1
			indexByCategory[row.CategoryID] = idx
		}

		if row.ServiceID == nil {
			continue
		}

		res.Categories[idx].Services = append(res.Categories[idx].Services, buildService(row))
	}

	return res
}

func buildService(row CatalogRow) CatalogService {
	svc := CatalogService{
		ID:          *row.ServiceID,
		Description: row.ServiceDescription,
		Provider: CatalogProvider{
			AverageRating: row.ProviderAverageRating,
		},
	}
	if row.ServiceTitle != nil {
		svc.Title = *row.ServiceTitle
	}
	if row.ServicePrice != nil {
		svc.Price = *row.ServicePrice
	}
	if row.ServiceDurationMinutes != nil {
		svc.DurationMinutes = *row.ServiceDurationMinutes
	}
	if row.ProviderEmployeeID != nil {
		svc.Provider.EmployeeID = *row.ProviderEmployeeID
	}
	if row.ProviderDisplayName != nil {
		svc.Provider.DisplayName = *row.ProviderDisplayName
	}
	if row.ProviderTotalReviews != nil {
		svc.Provider.TotalReviews = *row.ProviderTotalReviews
	}
	return svc
}
