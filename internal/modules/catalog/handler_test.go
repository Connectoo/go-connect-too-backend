package catalog

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func newTestHandler() http.Handler {
	svc := NewService(&mockCatalogStore{rows: []CatalogRow{}})
	h := NewHandler(svc, nil)
	r := chi.NewRouter()
	RegisterRoutes(r, h)
	return r
}

func TestHandler_getCatalog_params(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantCode   string
	}{
		{name: "no params returns full catalog", query: "", wantStatus: http.StatusOK},
		{name: "valid lat/lng returns ok", query: "?lat=12.9&lng=77.5", wantStatus: http.StatusOK},
		{name: "valid zone_id returns ok", query: "?zone_id=" + "11111111-1111-1111-1111-111111111111", wantStatus: http.StatusOK},
		{name: "malformed lat returns 400", query: "?lat=abc", wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{name: "malformed zone_id returns 400", query: "?zone_id=not-a-uuid", wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{name: "malformed radius_km returns 400", query: "?lat=1&lng=2&radius_km=xx", wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
	}

	handler := newTestHandler()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/catalog"+tt.query, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}

			var body struct {
				Success bool   `json:"success"`
				Error   string `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode body: %v", err)
			}

			if tt.wantCode != "" && body.Error != tt.wantCode {
				t.Fatalf("error code = %q, want %q", body.Error, tt.wantCode)
			}
			if tt.wantStatus == http.StatusOK && !body.Success {
				t.Fatalf("success = false, want true")
			}
		})
	}
}
