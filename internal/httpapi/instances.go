package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/shghadge/cloudlet/internal/instances"
)

// createInstance stores a requested instance and returns its initial state.
func (s *Server) createInstance(w http.ResponseWriter, r *http.Request) {
	var input instances.CreateInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	instance, err := s.instances.Create(r.Context(), input)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, instance)
}

// listInstances returns non-deleted instances.
func (s *Server) listInstances(w http.ResponseWriter, r *http.Request) {
	items, err := s.instances.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list instances")
		return
	}

	writeJSON(w, http.StatusOK, map[string][]instances.Instance{"instances": items})
}

// deleteInstance marks an instance for termination.
func (s *Server) deleteInstance(w http.ResponseWriter, r *http.Request) {
	instance, err := s.instances.Delete(r.Context(), r.PathValue("id"))
	if err != nil {
		writeInstanceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, instance)
}

// resizeInstance records a requested size change for a running instance.
func (s *Server) resizeInstance(w http.ResponseWriter, r *http.Request) {
	var input instances.ResizeInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	instance, err := s.instances.Resize(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeInstanceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, instance)
}

// writeInstanceError maps domain storage errors to HTTP status codes.
func writeInstanceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, instances.ErrNotFound):
		writeError(w, http.StatusNotFound, "instance not found")
	case errors.Is(err, instances.ErrInvalidState):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// writeError returns a small stable error envelope.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
