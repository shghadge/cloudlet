package outbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNoPendingEvents = errors.New("no pending outbox events")

// Repository stores outbox events in Postgres.
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository creates an outbox event repository.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// EnqueueTx stores an event in the caller's transaction.
func EnqueueTx(ctx context.Context, tx pgx.Tx, aggregateType string, aggregateID string, eventType Type, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO outbox_events (id, aggregate_type, aggregate_id, event_type, payload, status)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, newID(), aggregateType, aggregateID, eventType, body, StatusPending)
	return err
}

// Claim marks one due event as running so one worker processes it.
func (r *Repository) Claim(ctx context.Context) (Event, error) {
	row := r.db.QueryRow(ctx, `
		UPDATE outbox_events
		SET status = $1,
		    attempts = attempts + 1,
		    updated_at = now()
		WHERE id = (
		    SELECT id
		    FROM outbox_events
		    WHERE status = $2 AND run_after <= now()
		    ORDER BY created_at ASC
		    FOR UPDATE SKIP LOCKED
		    LIMIT 1
		)
		RETURNING id, aggregate_type, aggregate_id, event_type, payload, status, attempts, last_error, run_after, processed_at, created_at, updated_at
	`, StatusRunning, StatusPending)

	var event Event
	if err := scanEvent(row, &event); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Event{}, ErrNoPendingEvents
		}
		return Event{}, err
	}
	return event, nil
}

// Succeed marks a claimed event as processed.
func (r *Repository) Succeed(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE outbox_events
		SET status = $2,
		    processed_at = now(),
		    updated_at = now()
		WHERE id = $1
	`, id, StatusProcessed)
	return err
}

// Retry returns an event to the pending queue after a processing error.
func (r *Repository) Retry(ctx context.Context, id string, message string, delay time.Duration) error {
	_, err := r.db.Exec(ctx, `
		UPDATE outbox_events
		SET status = $2,
		    last_error = $3,
		    run_after = now() + ($4 * interval '1 second'),
		    updated_at = now()
		WHERE id = $1
	`, id, StatusPending, message, delay.Seconds())
	return err
}

// Fail marks an event terminal when retrying cannot make progress.
func (r *Repository) Fail(ctx context.Context, id string, message string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE outbox_events
		SET status = $2,
		    last_error = $3,
		    updated_at = now()
		WHERE id = $1
	`, id, StatusFailed, message)
	return err
}

// scanEvent keeps the outbox row mapping in one place.
func scanEvent(row pgx.Row, event *Event) error {
	return row.Scan(
		&event.ID,
		&event.AggregateType,
		&event.AggregateID,
		&event.Type,
		&event.Payload,
		&event.Status,
		&event.Attempts,
		&event.LastError,
		&event.RunAfter,
		&event.ProcessedAt,
		&event.CreatedAt,
		&event.UpdatedAt,
	)
}

// newID generates a compact random identifier for outbox events.
func newID() string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(bytes[:])
}
