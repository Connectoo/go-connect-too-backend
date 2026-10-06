package catalog

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

type mockCatalogStore struct {
	rows []CatalogRow
	err  error
}

func (m *mockCatalogStore) ListCatalog(_ context.Context, _ CatalogFilter) ([]CatalogRow, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.rows, nil
}

func strPtr(s string) *string        { return &s }
func floatPtr(f float64) *float64    { return &f }
func intPtr(i int) *int              { return &i }
func uuidPtr(u uuid.UUID) *uuid.UUID { return &u }

func TestService_GetCatalog_grouping(t *testing.T) {
	catA := uuid.New()
	catB := uuid.New()
	catEmpty := uuid.New()

	svc1 := uuid.New()
	svc2 := uuid.New()
	svc3 := uuid.New()

	emp1 := uuid.New()
	emp2 := uuid.New()

	rating := 4.5

	// Query order: catA (name asc) then catB then catEmpty.
	rows := []CatalogRow{
		{
			CategoryID:   catA,
			CategoryName: "Cleaning",
			ServiceID:    uuidPtr(svc1), ServiceTitle: strPtr("Deep Clean"),
			ServiceDescription: strPtr("desc1"), ServicePrice: floatPtr(1200),
			ServiceDurationMinutes: intPtr(90),
			ProviderEmployeeID:     uuidPtr(emp1), ProviderDisplayName: strPtr("Alice"),
			ProviderAverageRating: floatPtr(rating), ProviderTotalReviews: intPtr(12),
		},
		{
			CategoryID:   catA,
			CategoryName: "Cleaning",
			ServiceID:    uuidPtr(svc2), ServiceTitle: strPtr("Window Clean"),
			ServicePrice: floatPtr(500), ServiceDurationMinutes: intPtr(30),
			ProviderEmployeeID: uuidPtr(emp2), ProviderDisplayName: strPtr("Bob"),
			// nil average_rating -> should serialize as null (nil pointer).
			ProviderAverageRating: nil, ProviderTotalReviews: intPtr(0),
		},
		{
			CategoryID:   catB,
			CategoryName: "Plumbing",
			ServiceID:    uuidPtr(svc3), ServiceTitle: strPtr("Leak Fix"),
			ServicePrice: floatPtr(800), ServiceDurationMinutes: intPtr(60),
			ProviderEmployeeID: uuidPtr(emp1), ProviderDisplayName: strPtr("Alice"),
			ProviderAverageRating: floatPtr(rating), ProviderTotalReviews: intPtr(12),
		},
		{
			// Empty category: no service id.
			CategoryID:   catEmpty,
			CategoryName: "Painting",
		},
	}

	svc := NewService(&mockCatalogStore{rows: rows})
	res, err := svc.GetCatalog(context.Background(), CatalogFilter{})
	if err != nil {
		t.Fatalf("GetCatalog() error = %v", err)
	}

	if len(res.Categories) != 3 {
		t.Fatalf("categories = %d, want 3", len(res.Categories))
	}

	// (c) query order preserved.
	if res.Categories[0].ID != catA || res.Categories[1].ID != catB || res.Categories[2].ID != catEmpty {
		t.Fatalf("category order not preserved: %v", res.Categories)
	}

	// (a) categories group their nested services.
	if len(res.Categories[0].Services) != 2 {
		t.Fatalf("catA services = %d, want 2", len(res.Categories[0].Services))
	}
	if len(res.Categories[1].Services) != 1 {
		t.Fatalf("catB services = %d, want 1", len(res.Categories[1].Services))
	}

	first := res.Categories[0].Services[0]
	if first.ID != svc1 || first.Title != "Deep Clean" || first.Price != 1200 || first.DurationMinutes != 90 {
		t.Fatalf("service mapping wrong: %+v", first)
	}
	if first.Provider.EmployeeID != emp1 || first.Provider.DisplayName != "Alice" {
		t.Fatalf("provider mapping wrong: %+v", first.Provider)
	}
	if first.Provider.AverageRating == nil || *first.Provider.AverageRating != rating {
		t.Fatalf("average_rating = %v, want %v", first.Provider.AverageRating, rating)
	}

	// (d) nil average_rating stays nil.
	if res.Categories[0].Services[1].Provider.AverageRating != nil {
		t.Fatalf("expected nil average_rating for second service")
	}

	// (b) empty category yields empty (non-nil) slice.
	if res.Categories[2].Services == nil {
		t.Fatal("empty category Services is nil, want empty slice")
	}
	if len(res.Categories[2].Services) != 0 {
		t.Fatalf("empty category services = %d, want 0", len(res.Categories[2].Services))
	}
}

func TestService_GetCatalog_emptyStore(t *testing.T) {
	svc := NewService(&mockCatalogStore{rows: []CatalogRow{}})
	res, err := svc.GetCatalog(context.Background(), CatalogFilter{})
	if err != nil {
		t.Fatalf("GetCatalog() error = %v", err)
	}
	if res.Categories == nil {
		t.Fatal("Categories is nil, want empty slice")
	}
	if len(res.Categories) != 0 {
		t.Fatalf("categories = %d, want 0", len(res.Categories))
	}
}
