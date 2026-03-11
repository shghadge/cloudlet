package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakePinger struct {
	err error
}

// Ping returns the configured error so readiness tests stay local.
func (p fakePinger) Ping(context.Context) error {
	return p.err
}

// TestHealthzReturnsOK covers the process-level health response.
func TestHealthzReturnsOK(t *testing.T) {
	server := NewServer(fakePinger{})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, recorder.Code)
	}
	if recorder.Body.String() != "{\"status\":\"ok\"}\n" {
		t.Fatalf("unexpected body: %s", recorder.Body.String())
	}
}

// TestReadyzReturnsReadyWhenDatabasePings covers dependency success.
func TestReadyzReturnsReadyWhenDatabasePings(t *testing.T) {
	server := NewServer(fakePinger{})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/readyz", nil)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, recorder.Code)
	}
	if recorder.Body.String() != "{\"status\":\"ready\"}\n" {
		t.Fatalf("unexpected body: %s", recorder.Body.String())
	}
}

// TestReadyzReturnsUnavailableWhenDatabasePingFails covers dependency failure.
func TestReadyzReturnsUnavailableWhenDatabasePingFails(t *testing.T) {
	server := NewServer(fakePinger{err: errors.New("database down")})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/readyz", nil)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status %d, got %d", http.StatusServiceUnavailable, recorder.Code)
	}
	if recorder.Body.String() != "{\"status\":\"unavailable\"}\n" {
		t.Fatalf("unexpected body: %s", recorder.Body.String())
	}
}
