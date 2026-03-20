package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/shghadge/cloudlet/internal/instances"
)

// Keep readiness behind a tiny interface so handler tests do not need Postgres.
type databasePinger interface {
	Ping(context.Context) error
}

// instanceStore is the API's view of instance persistence.
type instanceStore interface {
	CreateIdempotent(context.Context, string, string, instances.CreateInput) (instances.IdempotentCreateResult, error)
	List(context.Context) ([]instances.Instance, error)
	Delete(context.Context, string, *int) (instances.Instance, error)
	Resize(context.Context, string, instances.ResizeInput, *int) (instances.Instance, error)
}

// Server owns the HTTP routes and their dependencies.
type Server struct {
	db        databasePinger
	instances instanceStore
}

// NewServer wires HTTP handlers to storage dependencies.
func NewServer(db databasePinger, instances instanceStore) *Server {
	return &Server{db: db, instances: instances}
}

// Handler returns the routing tree for the Cloudlet API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("POST /instances", s.createInstance)
	mux.HandleFunc("GET /instances", s.listInstances)
	mux.HandleFunc("DELETE /instances/{id}", s.deleteInstance)
	mux.HandleFunc("PATCH /instances/{id}/resize", s.resizeInstance)
	return mux
}

// Health only proves the process can answer HTTP; readiness checks dependencies.
func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// readyz reports whether the API can reach its required dependencies.
func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// writeJSON keeps the small foundation handlers consistent.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// Shutdown gives callers one place to close the HTTP server.
func Shutdown(ctx context.Context, server *http.Server) error {
	return server.Shutdown(ctx)
}
