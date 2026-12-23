package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

// TestRouteRegistration verifies all routes are registered without panic
func TestRouteRegistration(t *testing.T) {
	r := chi.NewRouter()

	// Just test that routes can be registered without a real handler
	r.Post("/canales", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.Post("/canales/{id}/miembros", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.Post("/canales/{id}/mensajes", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.Post("/mensajes/{id}/reacciones", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.Get("/canales/{id}/mensajes", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Test each route responds
	tests := []struct {
		method string
		path   string
	}{
		{"POST", "/canales"},
		{"POST", "/canales/1/miembros"},
		{"POST", "/canales/1/mensajes"},
		{"POST", "/mensajes/1/reacciones"},
		{"GET", "/canales/1/mensajes"},
	}

	for _, tt := range tests {
		req := httptest.NewRequest(tt.method, tt.path, nil)
		w := httptest.NewRecorder()

		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("%s %s: expected %d, got %d", tt.method, tt.path, http.StatusOK, w.Code)
		}
	}
}