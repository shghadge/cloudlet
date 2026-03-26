package outbox

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

// fakeEventStore records how the outbox worker finishes a claimed event.
type fakeEventStore struct {
	event     Event
	succeeded bool
	retried   bool
}

// Claim returns the one event configured for the test.
func (s *fakeEventStore) Claim(context.Context) (Event, error) {
	if s.event.ID == "" {
		return Event{}, ErrNoPendingEvents
	}
	return s.event, nil
}

// Succeed records that the worker processed the event.
func (s *fakeEventStore) Succeed(context.Context, string) error {
	s.succeeded = true
	return nil
}

// Retry records that the worker asked to retry the event.
func (s *fakeEventStore) Retry(context.Context, string, string, time.Duration) error {
	s.retried = true
	return nil
}

// testLogger discards logs while keeping the worker path active.
func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// TestProcessOneMarksHandledEventProcessed covers the outbox happy path.
func TestProcessOneMarksHandledEventProcessed(t *testing.T) {
	store := &fakeEventStore{event: Event{ID: "event_1", Type: Type("instance.created"), AggregateID: "inst_1"}}
	worker := NewWorker(store, func(context.Context, Event) error { return nil }, testLogger())

	if err := worker.ProcessOne(context.Background()); err != nil {
		t.Fatal(err)
	}

	if !store.succeeded {
		t.Fatal("expected event to be marked processed")
	}
	if store.retried {
		t.Fatal("processed event should not be retried")
	}
}

// TestProcessOneRetriesHandlerFailure covers retry-safe event processing.
func TestProcessOneRetriesHandlerFailure(t *testing.T) {
	store := &fakeEventStore{event: Event{ID: "event_1", Type: Type("instance.created"), AggregateID: "inst_1"}}
	worker := NewWorker(store, func(context.Context, Event) error { return errors.New("delivery failed") }, testLogger())

	if err := worker.ProcessOne(context.Background()); err == nil {
		t.Fatal("expected handler error")
	}

	if !store.retried {
		t.Fatal("expected event to be retried")
	}
	if store.succeeded {
		t.Fatal("failed event should not be marked processed")
	}
}
