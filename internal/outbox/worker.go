package outbox

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// eventStore is the worker's view of durable events.
type eventStore interface {
	Claim(context.Context) (Event, error)
	Succeed(context.Context, string) error
	Retry(context.Context, string, string, time.Duration) error
}

// Worker drains outbox events through a handler.
type Worker struct {
	events  eventStore
	handler Handler
	logger  *slog.Logger
}

// NewWorker creates an outbox worker for retry-safe event processing.
func NewWorker(events eventStore, handler Handler, logger *slog.Logger) *Worker {
	return &Worker{events: events, handler: handler, logger: logger}
}

// Run polls for outbox events until the context is canceled.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		if err := w.ProcessOne(ctx); err != nil && !errors.Is(err, ErrNoPendingEvents) {
			w.logger.Error("process outbox event", "error", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ProcessOne claims and handles a single due outbox event.
func (w *Worker) ProcessOne(ctx context.Context) error {
	event, err := w.events.Claim(ctx)
	if err != nil {
		return err
	}

	w.logger.Info("outbox event claimed", "event_id", event.ID, "event_type", event.Type, "aggregate_id", event.AggregateID)
	if err := w.handler(ctx, event); err != nil {
		if retryErr := w.events.Retry(ctx, event.ID, err.Error(), time.Second); retryErr != nil {
			return retryErr
		}
		w.logger.Error("outbox event retrying", "event_id", event.ID, "event_type", event.Type, "error", err)
		return err
	}

	if err := w.events.Succeed(ctx, event.ID); err != nil {
		return err
	}
	w.logger.Info("outbox event processed", "event_id", event.ID, "event_type", event.Type, "aggregate_id", event.AggregateID)
	return nil
}

// LogHandler records outbox events until external delivery is added.
func LogHandler(logger *slog.Logger) Handler {
	return func(_ context.Context, event Event) error {
		logger.Info("outbox event", "event_id", event.ID, "event_type", event.Type, "aggregate_id", event.AggregateID)
		return nil
	}
}
