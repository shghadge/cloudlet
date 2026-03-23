package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shghadge/cloudlet/internal/instances"
)

// fakePinger avoids a real database in handler tests.
type fakePinger struct {
	err error
}

// Ping returns the configured error so readiness tests stay local.
func (p fakePinger) Ping(context.Context) error {
	return p.err
}

// fakeInstanceStore gives tests a small in-memory instance dependency.
type fakeInstanceStore struct {
	items        []instances.Instance
	err          error
	fingerprints map[string]string
	created      map[string]instances.Instance
}

// testLogger discards logs while keeping middleware active.
func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// CreateIdempotent records one response per key so retry tests stay local.
func (s *fakeInstanceStore) CreateIdempotent(_ context.Context, key string, fingerprint string, input instances.CreateInput) (instances.IdempotentCreateResult, error) {
	if s.err != nil {
		return instances.IdempotentCreateResult{}, s.err
	}
	if s.fingerprints == nil {
		s.fingerprints = make(map[string]string)
		s.created = make(map[string]instances.Instance)
	}
	if existing, ok := s.fingerprints[key]; ok {
		if existing != fingerprint {
			return instances.IdempotentCreateResult{}, instances.ErrIdempotencyConflict
		}
		return instances.IdempotentCreateResult{Instance: s.created[key], Status: http.StatusOK}, nil
	}

	instance := instances.Instance{
		ID:       "inst_1",
		Name:     input.Name,
		Status:   instances.StatusPending,
		CPU:      input.CPU,
		MemoryMB: input.MemoryMB,
		Image:    input.Image,
	}
	s.items = append(s.items, instance)
	s.fingerprints[key] = fingerprint
	s.created[key] = instance
	return instances.IdempotentCreateResult{Instance: instance, Status: http.StatusCreated}, nil
}

// List returns the fake store contents.
func (s *fakeInstanceStore) List(context.Context) ([]instances.Instance, error) {
	return s.items, s.err
}

// Delete returns a terminating instance unless an error is configured.
func (s *fakeInstanceStore) Delete(context.Context, string, *int) (instances.Instance, error) {
	if s.err != nil {
		return instances.Instance{}, s.err
	}
	return instances.Instance{ID: "inst_1", Status: instances.StatusTerminating}, nil
}

// Resize returns a resizing instance unless an error is configured.
func (s *fakeInstanceStore) Resize(context.Context, string, instances.ResizeInput, *int) (instances.Instance, error) {
	if s.err != nil {
		return instances.Instance{}, s.err
	}
	return instances.Instance{ID: "inst_1", Status: instances.StatusResizing}, nil
}

// TestRequestLoggingMiddlewareWritesOneLine covers structured request logs.
func TestRequestLoggingMiddlewareWritesOneLine(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	server := NewServer(fakePinger{}, &fakeInstanceStore{}, logger)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)

	server.Handler().ServeHTTP(recorder, request)

	if !strings.Contains(logs.String(), "msg=\"http request\"") {
		t.Fatal("expected request log line")
	}
}

// TestHealthzReturnsOK covers the process-level health response.
func TestHealthzReturnsOK(t *testing.T) {
	server := NewServer(fakePinger{}, &fakeInstanceStore{}, testLogger())
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, recorder.Code)
	}
}

// TestMetricsEndpointExposesRequestMetrics covers the Prometheus route.
func TestMetricsEndpointExposesRequestMetrics(t *testing.T) {
	server := NewServer(fakePinger{}, &fakeInstanceStore{}, testLogger())
	server.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "cloudlet_http_requests_total") {
		t.Fatal("expected request metric to be exposed")
	}
}

// TestReadyzReturnsUnavailableWhenDatabasePingFails covers dependency failure.
func TestReadyzReturnsUnavailableWhenDatabasePingFails(t *testing.T) {
	server := NewServer(fakePinger{err: errors.New("database down")}, &fakeInstanceStore{}, testLogger())
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/readyz", nil)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status %d, got %d", http.StatusServiceUnavailable, recorder.Code)
	}
}

// TestCreateInstanceReturnsPending covers the first lifecycle API response.
func TestCreateInstanceReturnsPending(t *testing.T) {
	server := NewServer(fakePinger{}, &fakeInstanceStore{}, testLogger())
	body := bytes.NewBufferString(`{"name":"test","cpu":2,"memory_mb":1024,"image":"ubuntu"}`)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/instances", body)
	request.Header.Set("Idempotency-Key", "test-key")

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("expected status %d, got %d", http.StatusCreated, recorder.Code)
	}

	var response instances.Instance
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.Status != instances.StatusPending {
		t.Fatalf("expected status %s, got %s", instances.StatusPending, response.Status)
	}
}

// TestCreateInstanceReplaysIdempotencyKey covers safe client retries.
func TestCreateInstanceReplaysIdempotencyKey(t *testing.T) {
	store := &fakeInstanceStore{}
	server := NewServer(fakePinger{}, store, testLogger())
	body := `{"name":"test","cpu":2,"memory_mb":1024,"image":"ubuntu"}`

	first := httptest.NewRecorder()
	firstRequest := httptest.NewRequest(http.MethodPost, "/instances", bytes.NewBufferString(body))
	firstRequest.Header.Set("Idempotency-Key", "test-key")
	server.Handler().ServeHTTP(first, firstRequest)

	second := httptest.NewRecorder()
	secondRequest := httptest.NewRequest(http.MethodPost, "/instances", bytes.NewBufferString(body))
	secondRequest.Header.Set("Idempotency-Key", "test-key")
	server.Handler().ServeHTTP(second, secondRequest)

	if first.Code != http.StatusCreated {
		t.Fatalf("expected first status %d, got %d", http.StatusCreated, first.Code)
	}
	if second.Code != http.StatusOK {
		t.Fatalf("expected replay status %d, got %d", http.StatusOK, second.Code)
	}
	if len(store.items) != 1 {
		t.Fatalf("expected one stored instance, got %d", len(store.items))
	}
}

// TestCreateInstanceRejectsIdempotencyPayloadChange covers key reuse mistakes.
func TestCreateInstanceRejectsIdempotencyPayloadChange(t *testing.T) {
	store := &fakeInstanceStore{}
	server := NewServer(fakePinger{}, store, testLogger())

	first := httptest.NewRecorder()
	firstRequest := httptest.NewRequest(http.MethodPost, "/instances", bytes.NewBufferString(`{"name":"test","cpu":2,"memory_mb":1024,"image":"ubuntu"}`))
	firstRequest.Header.Set("Idempotency-Key", "test-key")
	server.Handler().ServeHTTP(first, firstRequest)

	second := httptest.NewRecorder()
	secondRequest := httptest.NewRequest(http.MethodPost, "/instances", bytes.NewBufferString(`{"name":"test","cpu":4,"memory_mb":1024,"image":"ubuntu"}`))
	secondRequest.Header.Set("Idempotency-Key", "test-key")
	server.Handler().ServeHTTP(second, secondRequest)

	if first.Code != http.StatusCreated {
		t.Fatalf("expected first status %d, got %d", http.StatusCreated, first.Code)
	}
	if second.Code != http.StatusConflict {
		t.Fatalf("expected conflict status %d, got %d", http.StatusConflict, second.Code)
	}
}

// TestCreateInstanceRequiresIdempotencyKey covers safe retry requirements.
func TestCreateInstanceRequiresIdempotencyKey(t *testing.T) {
	server := NewServer(fakePinger{}, &fakeInstanceStore{}, testLogger())
	body := bytes.NewBufferString(`{"name":"test","cpu":2,"memory_mb":1024,"image":"ubuntu"}`)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/instances", body)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, recorder.Code)
	}
}

// TestResizeInstanceMapsInvalidStateToConflict covers lifecycle rejection at the API boundary.
func TestResizeInstanceMapsInvalidStateToConflict(t *testing.T) {
	store := &fakeInstanceStore{err: instances.ErrInvalidState}
	server := NewServer(fakePinger{}, store, testLogger())
	body := bytes.NewBufferString(`{"cpu":4,"memory_mb":2048}`)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPatch, "/instances/inst_1/resize", body)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, recorder.Code)
	}
}

// TestResizeInstanceMapsVersionConflict covers stale clients.
func TestResizeInstanceMapsVersionConflict(t *testing.T) {
	store := &fakeInstanceStore{err: instances.ErrVersionConflict}
	server := NewServer(fakePinger{}, store, testLogger())
	body := bytes.NewBufferString(`{"cpu":4,"memory_mb":2048}`)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPatch, "/instances/inst_1/resize", body)
	request.Header.Set("If-Match", `"1"`)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusPreconditionFailed {
		t.Fatalf("expected status %d, got %d", http.StatusPreconditionFailed, recorder.Code)
	}
}
