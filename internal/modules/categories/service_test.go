package categories

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// mockCategoryStore keeps byName as the single source of truth so reads always
// observe the latest mutation.
type mockCategoryStore struct {
	byName map[string]*Category
}

func newMockCategoryStore() *mockCategoryStore {
	return &mockCategoryStore{
		byName: make(map[string]*Category),
	}
}

// seed inserts a category directly into the backing store (test helper).
func (m *mockCategoryStore) seed(categories ...Category) {
	for _, c := range categories {
		copy := c
		m.byName[strings.ToLower(copy.Name)] = &copy
	}
}

func (m *mockCategoryStore) ListActive(_ context.Context) ([]Category, error) {
	out := make([]Category, 0, len(m.byName))
	for _, category := range m.byName {
		if category.IsActive {
			out = append(out, *category)
		}
	}
	return out, nil
}

func (m *mockCategoryStore) ListAll(_ context.Context) ([]Category, error) {
	out := make([]Category, 0, len(m.byName))
	for _, category := range m.byName {
		out = append(out, *category)
	}
	// Mirror Repository.ListAll's ORDER BY is_active DESC, name ASC so tests
	// are deterministic regardless of map-iteration order.
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsActive != out[j].IsActive {
			return out[i].IsActive // active rows first
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (m *mockCategoryStore) Create(_ context.Context, category *Category) (*Category, error) {
	key := strings.ToLower(category.Name)
	if _, exists := m.byName[key]; exists {
		return nil, ErrDuplicateName
	}

	copy := *category
	m.byName[key] = &copy
	result := copy
	return &result, nil
}

func (m *mockCategoryStore) GetByID(_ context.Context, id uuid.UUID) (*Category, error) {
	for _, category := range m.byName {
		if category.ID == id {
			copy := *category
			return &copy, nil
		}
	}
	return nil, ErrNotFound
}

func (m *mockCategoryStore) find(id uuid.UUID) (string, *Category) {
	for key, category := range m.byName {
		if category.ID == id {
			return key, category
		}
	}
	return "", nil
}

func (m *mockCategoryStore) Update(_ context.Context, id uuid.UUID, category *Category, at time.Time) (*Category, error) {
	key, existing := m.find(id)
	if existing == nil {
		return nil, ErrNotFound
	}
	updated := *existing
	updated.Name = category.Name
	updated.Description = category.Description
	updated.IsActive = category.IsActive
	updated.UpdatedAt = at
	delete(m.byName, key)
	m.byName[strings.ToLower(updated.Name)] = &updated
	result := updated
	return &result, nil
}

func (m *mockCategoryStore) SetActive(_ context.Context, id uuid.UUID, active bool, at time.Time) (*Category, error) {
	_, existing := m.find(id)
	if existing == nil {
		return nil, ErrNotFound
	}
	existing.IsActive = active
	existing.UpdatedAt = at
	result := *existing
	return &result, nil
}

func (m *mockCategoryStore) Delete(_ context.Context, id uuid.UUID, at time.Time) error {
	_, existing := m.find(id)
	if existing == nil {
		return ErrNotFound
	}
	existing.IsActive = false
	existing.UpdatedAt = at
	return nil
}

func (m *mockCategoryStore) CountActive(_ context.Context) (int, error) {
	count := 0
	for _, category := range m.byName {
		if category.IsActive {
			count++
		}
	}
	return count, nil
}

func TestService_ListActive(t *testing.T) {
	store := newMockCategoryStore()
	store.seed(
		Category{ID: uuid.New(), Name: "Plumbing", IsActive: true, CreatedAt: time.Now(), UpdatedAt: time.Now()},
		Category{ID: uuid.New(), Name: "Inactive", IsActive: false, CreatedAt: time.Now(), UpdatedAt: time.Now()},
	)

	svc := NewService(store)
	items, err := svc.ListActive(context.Background())
	if err != nil {
		t.Fatalf("ListActive() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("ListActive() len = %d, want 1 active category", len(items))
	}
	if items[0].Name != "Plumbing" {
		t.Fatalf("Name = %q, want Plumbing", items[0].Name)
	}
}

func TestService_CreateCategory_validation(t *testing.T) {
	svc := NewService(newMockCategoryStore())

	_, err := svc.CreateCategory(context.Background(), CreateCategoryRequest{Name: "   "})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("CreateCategory() error = %v, want ErrValidation", err)
	}
}

func TestService_CreateCategory_success(t *testing.T) {
	store := newMockCategoryStore()
	svc := NewService(store)
	svc.now = func() time.Time { return time.Date(2026, 5, 25, 12, 0, 0, 0, time.UTC) }

	desc := "Home plumbing services"
	active := true
	res, err := svc.CreateCategory(context.Background(), CreateCategoryRequest{
		Name:        "Plumbing",
		Description: &desc,
		IsActive:    &active,
	})
	if err != nil {
		t.Fatalf("CreateCategory() error = %v", err)
	}
	if res.Name != "Plumbing" {
		t.Fatalf("Name = %q, want Plumbing", res.Name)
	}
	if res.Description == nil || *res.Description != desc {
		t.Fatalf("Description = %v, want %q", res.Description, desc)
	}
	if !res.IsActive {
		t.Fatal("IsActive = false, want true")
	}
}

func TestService_CreateCategory_duplicateName(t *testing.T) {
	store := newMockCategoryStore()
	svc := NewService(store)

	_, err := svc.CreateCategory(context.Background(), CreateCategoryRequest{Name: "Cleaning"})
	if err != nil {
		t.Fatalf("first CreateCategory() error = %v", err)
	}

	_, err = svc.CreateCategory(context.Background(), CreateCategoryRequest{Name: "cleaning"})
	if !errors.Is(err, ErrDuplicateName) {
		t.Fatalf("second CreateCategory() error = %v, want ErrDuplicateName", err)
	}
}

func TestService_ListAll(t *testing.T) {
	store := newMockCategoryStore()
	store.seed(
		Category{ID: uuid.New(), Name: "Zebra", IsActive: true, CreatedAt: time.Now(), UpdatedAt: time.Now()},
		Category{ID: uuid.New(), Name: "Apple", IsActive: true, CreatedAt: time.Now(), UpdatedAt: time.Now()},
		Category{ID: uuid.New(), Name: "Inactive", IsActive: false, CreatedAt: time.Now(), UpdatedAt: time.Now()},
	)

	svc := NewService(store)
	items, err := svc.ListAll(context.Background())
	if err != nil {
		t.Fatalf("ListAll() error = %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("ListAll() len = %d, want 3", len(items))
	}
	// Expect is_active DESC, name ASC: Apple, Zebra, then Inactive.
	wantOrder := []string{"Apple", "Zebra", "Inactive"}
	for i, want := range wantOrder {
		if items[i].Name != want {
			t.Fatalf("ListAll()[%d] = %q, want %q", i, items[i].Name, want)
		}
	}
}

func TestService_GetCategory(t *testing.T) {
	store := newMockCategoryStore()
	id := uuid.New()
	store.seed(Category{ID: id, Name: "Plumbing", IsActive: true, CreatedAt: time.Now(), UpdatedAt: time.Now()})

	svc := NewService(store)

	got, err := svc.GetCategory(context.Background(), id)
	if err != nil {
		t.Fatalf("GetCategory() error = %v", err)
	}
	if got.Name != "Plumbing" {
		t.Fatalf("Name = %q, want Plumbing", got.Name)
	}

	_, err = svc.GetCategory(context.Background(), uuid.New())
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetCategory(missing) error = %v, want ErrNotFound", err)
	}
}

func TestService_SetActive(t *testing.T) {
	store := newMockCategoryStore()
	id := uuid.New()
	store.seed(Category{ID: id, Name: "Plumbing", IsActive: true, CreatedAt: time.Now(), UpdatedAt: time.Now()})

	svc := NewService(store)

	// true -> false
	got, err := svc.SetActive(context.Background(), id, false)
	if err != nil {
		t.Fatalf("SetActive(false) error = %v", err)
	}
	if got.IsActive {
		t.Fatal("IsActive = true, want false")
	}

	// false -> true
	got, err = svc.SetActive(context.Background(), id, true)
	if err != nil {
		t.Fatalf("SetActive(true) error = %v", err)
	}
	if !got.IsActive {
		t.Fatal("IsActive = false, want true")
	}

	// missing id
	_, err = svc.SetActive(context.Background(), uuid.New(), false)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetActive(missing) error = %v, want ErrNotFound", err)
	}
}
