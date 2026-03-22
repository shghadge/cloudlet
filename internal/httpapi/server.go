package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/shghadge/cloudlet/internal/instances"
	"github.com/shghadge/cloudlet/internal/observability"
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
	logger    *slog.Logger
}

// NewServer wires HTTP handlers to storage dependencies.
func NewServer(db databasePinger, instances instanceStore, logger *slog.Logger) *Server {
	return &Server{db: db, instances: instances, logger: logger}
}

// Handler returns the routing tree for the Cloudlet API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", observability.MetricsHandler())
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("POST /instances", s.createInstance)
	mux.HandleFunc("GET /instances", s.listInstances)
	mux.HandleFunc("DELETE /instances/{id}", s.deleteInstance)
	mux.HandleFunc("PATCH /instances/{id}/resize", s.resizeInstance)
	return s.logRequests(mux)
}

// statusRecorder captures the status code for logs and metrics.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// WriteHeader records the final status before sending it.
func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// logRequests records one structured line and metric per request.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(recorder, r)

		path := r.Pattern
		if path == "" {
			path = r.URL.Path
		}
		duration := time.Since(start)
		observability.RecordHTTPRequest(r.Method, path, recorder.status, duration)
		s.logger.Info(
			"http request",
			"method", r.Method,
			"path", path,
			"status", recorder.status,
			"duration_ms", duration.Milliseconds(),
			"request_id", r.Header.Get("X-Request-Id"),
		)
	})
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
