package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
)

// Keep readiness behind a tiny interface so handler tests do not need Postgres.
type databasePinger interface {
	Ping(context.Context) error
}

type Server struct {
	db databasePinger
}

// NewServer wires HTTP handlers to the database dependency.
func NewServer(db databasePinger) *Server {
	return &Server{db: db}
}

// Handler returns the routing tree for the Cloudlet API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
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
func writeJSON(w http.ResponseWriter, status int, body map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// Shutdown gives callers one place to close the HTTP server.
func Shutdown(ctx context.Context, server *http.Server) error {
	return server.Shutdown(ctx)
}
