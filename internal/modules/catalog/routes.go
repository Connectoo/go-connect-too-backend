package catalog

import "github.com/go-chi/chi/v5"

// RegisterRoutes mounts the public catalog endpoint on the router.
func RegisterRoutes(r chi.Router, h *Handler) {
	r.Get("/catalog", h.getCatalog)
}
