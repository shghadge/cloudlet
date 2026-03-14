package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
	items []instances.Instance
	err   error
}

// Create records the create input as a pending instance.
func (s *fakeInstanceStore) Create(_ context.Context, input instances.CreateInput) (instances.Instance, error) {
	if s.err != nil {
		return instances.Instance{}, s.err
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
	return instance, nil
}

// List returns the fake store contents.
func (s *fakeInstanceStore) List(context.Context) ([]instances.Instance, error) {
	return s.items, s.err
}

// Delete returns a terminating instance unless an error is configured.
func (s *fakeInstanceStore) Delete(context.Context, string) (instances.Instance, error) {
	if s.err != nil {
		return instances.Instance{}, s.err
	}
	return instances.Instance{ID: "inst_1", Status: instances.StatusTerminating}, nil
}

// Resize returns a resizing instance unless an error is configured.
func (s *fakeInstanceStore) Resize(context.Context, string, instances.ResizeInput) (instances.Instance, error) {
	if s.err != nil {
		return instances.Instance{}, s.err
	}
	return instances.Instance{ID: "inst_1", Status: instances.StatusResizing}, nil
}

// TestHealthzReturnsOK covers the process-level health response.
func TestHealthzReturnsOK(t *testing.T) {
	server := NewServer(fakePinger{}, &fakeInstanceStore{})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, recorder.Code)
	}
}

// TestReadyzReturnsUnavailableWhenDatabasePingFails covers dependency failure.
func TestReadyzReturnsUnavailableWhenDatabasePingFails(t *testing.T) {
	server := NewServer(fakePinger{err: errors.New("database down")}, &fakeInstanceStore{})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/readyz", nil)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status %d, got %d", http.StatusServiceUnavailable, recorder.Code)
	}
}

// TestCreateInstanceReturnsPending covers the first lifecycle API response.
func TestCreateInstanceReturnsPending(t *testing.T) {
	server := NewServer(fakePinger{}, &fakeInstanceStore{})
	body := bytes.NewBufferString(`{"name":"test","cpu":2,"memory_mb":1024,"image":"ubuntu"}`)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/instances", body)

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

// TestResizeInstanceMapsInvalidStateToConflict covers lifecycle rejection at the API boundary.
func TestResizeInstanceMapsInvalidStateToConflict(t *testing.T) {
	store := &fakeInstanceStore{err: instances.ErrInvalidState}
	server := NewServer(fakePinger{}, store)
	body := bytes.NewBufferString(`{"cpu":4,"memory_mb":2048}`)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPatch, "/instances/inst_1/resize", body)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, recorder.Code)
	}
}
