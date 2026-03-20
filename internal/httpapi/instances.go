package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/shghadge/cloudlet/internal/instances"
)

// createInstance stores a requested instance and returns its initial state.
func (s *Server) createInstance(w http.ResponseWriter, r *http.Request) {
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" {
		writeError(w, http.StatusBadRequest, "Idempotency-Key header is required")
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "read request body")
		return
	}

	var input instances.CreateInput
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	result, err := s.instances.CreateIdempotent(r.Context(), idempotencyKey, fingerprint(r.Method, r.URL.Path, body), input)
	if err != nil {
		writeInstanceError(w, err)
		return
	}

	writeJSON(w, result.Status, result.Instance)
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
	expectedVersion, err := parseExpectedVersion(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	instance, err := s.instances.Delete(r.Context(), r.PathValue("id"), expectedVersion)
	if err != nil {
		writeInstanceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, instance)
}

// resizeInstance records a requested size change for a running instance.
func (s *Server) resizeInstance(w http.ResponseWriter, r *http.Request) {
	expectedVersion, err := parseExpectedVersion(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var input instances.ResizeInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	instance, err := s.instances.Resize(r.Context(), r.PathValue("id"), input, expectedVersion)
	if err != nil {
		writeInstanceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, instance)
}

// fingerprint binds an idempotency key to the exact request payload.
func fingerprint(method string, path string, body []byte) string {
	hash := sha256.New()
	hash.Write([]byte(method))
	hash.Write([]byte{'\n'})
	hash.Write([]byte(path))
	hash.Write([]byte{'\n'})
	hash.Write(body)
	return hex.EncodeToString(hash.Sum(nil))
}

// parseExpectedVersion reads the optional If-Match version precondition.
func parseExpectedVersion(r *http.Request) (*int, error) {
	value := r.Header.Get("If-Match")
	if value == "" {
		return nil, nil
	}

	version, err := strconv.Atoi(strings.Trim(value, `"`))
	if err != nil {
		return nil, errors.New("If-Match must be an instance version")
	}
	return &version, nil
}

// writeInstanceError maps domain storage errors to HTTP status codes.
func writeInstanceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, instances.ErrNotFound):
		writeError(w, http.StatusNotFound, "instance not found")
	case errors.Is(err, instances.ErrInvalidState):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, instances.ErrIdempotencyConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, instances.ErrVersionConflict):
		writeError(w, http.StatusPreconditionFailed, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// writeError returns a small stable error envelope.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
