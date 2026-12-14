package catalog

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	sharederrors "github.com/MustafaKheda/go-connect-too-backend/internal/shared/errors"
	"github.com/MustafaKheda/go-connect-too-backend/internal/shared/response"
)

// defaultRadiusKm is applied when lat/lng are present but radius_km is omitted.
const defaultRadiusKm = 10

// Handler serves the public catalog HTTP endpoint.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler creates a catalog handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

func (h *Handler) getCatalog(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	var filter CatalogFilter

	if raw := query.Get("lat"); raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			response.Error(w, http.StatusBadRequest, "Invalid lat", sharederrors.CodeValidationError)
			return
		}
		filter.Lat = &value
	}
	if raw := query.Get("lng"); raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			response.Error(w, http.StatusBadRequest, "Invalid lng", sharederrors.CodeValidationError)
			return
		}
		filter.Lng = &value
	}
	if raw := query.Get("radius_km"); raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			response.Error(w, http.StatusBadRequest, "Invalid radius_km", sharederrors.CodeValidationError)
			return
		}
		filter.RadiusKm = &value
	}
	if raw := query.Get("zone_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			response.Error(w, http.StatusBadRequest, "Invalid zone_id", sharederrors.CodeValidationError)
			return
		}
		filter.ZoneID = &id
	}
	if raw := query.Get("pincode"); raw != "" {
		filter.Pincode = &raw
	}

	// Default radius for coords mode when lat/lng present but radius omitted.
	if filter.Lat != nil && filter.Lng != nil && filter.RadiusKm == nil {
		radius := float64(defaultRadiusKm)
		filter.RadiusKm = &radius
	}

	res, err := h.svc.GetCatalog(r.Context(), filter)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}

	response.JSON(w, http.StatusOK, "Catalog loaded", res)
}

func (h *Handler) writeServiceError(w http.ResponseWriter, err error) {
	if h.log != nil {
		h.log.Error("catalog request failed", slog.String("error", err.Error()))
	}
	response.Error(w, http.StatusInternalServerError, "Something went wrong", sharederrors.CodeInternalError)
}
