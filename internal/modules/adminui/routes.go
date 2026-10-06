package adminui

import "github.com/go-chi/chi/v5"

// RegisterRoutes mounts the /admin/ui HTML admin panel.
func RegisterRoutes(r chi.Router, h *Handler) {
	r.Route("/admin/ui", func(r chi.Router) {
		r.Get("/login", h.loginForm)
		r.Post("/login", h.login)
		r.Post("/logout", h.logout)

		r.Group(func(r chi.Router) {
			r.Use(h.RequireAdminCookie)
			r.Get("/categories", h.listPage)
			r.Post("/categories", h.create)
			r.Get("/categories/{id}/edit", h.editForm)
			r.Put("/categories/{id}", h.update)
			r.Delete("/categories/{id}", h.delete)
			r.Post("/categories/{id}/toggle", h.toggle)
		})
	})
}
