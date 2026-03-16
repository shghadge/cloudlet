package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNoPendingJobs = errors.New("no pending jobs")

// Repository stores worker jobs in Postgres.
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository creates a queue repository.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// EnqueueTx records work in the caller's transaction.
func EnqueueTx(ctx context.Context, tx pgx.Tx, jobType Type, instanceID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO jobs (id, type, instance_id, status)
		VALUES ($1, $2, $3, $4)
	`, newID(), jobType, instanceID, StatusPending)
	return err
}

// Claim marks one due job as running so only one worker handles it.
func (r *Repository) Claim(ctx context.Context) (Job, error) {
	row := r.db.QueryRow(ctx, `
		UPDATE jobs
		SET status = $1,
		    attempts = attempts + 1,
		    updated_at = now()
		WHERE id = (
		    SELECT id
		    FROM jobs
		    WHERE status = $2 AND run_after <= now()
		    ORDER BY created_at ASC
		    FOR UPDATE SKIP LOCKED
		    LIMIT 1
		)
		RETURNING id, type, instance_id, status, attempts, last_error, run_after, created_at, updated_at
	`, StatusRunning, StatusPending)

	var job Job
	if err := scanJob(row, &job); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Job{}, ErrNoPendingJobs
		}
		return Job{}, err
	}
	return job, nil
}

// Succeed marks a claimed job complete.
func (r *Repository) Succeed(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE jobs
		SET status = $2,
		    updated_at = now()
		WHERE id = $1
	`, id, StatusSucceeded)
	return err
}

// Retry marks a job pending again after a processing error.
func (r *Repository) Retry(ctx context.Context, id string, message string, delay time.Duration) error {
	_, err := r.db.Exec(ctx, `
		UPDATE jobs
		SET status = $2,
		    last_error = $3,
		    run_after = now() + ($4 * interval '1 second'),
		    updated_at = now()
		WHERE id = $1
	`, id, StatusPending, message, delay.Seconds())
	return err
}

// Fail marks a job terminal when retrying cannot make progress.
func (r *Repository) Fail(ctx context.Context, id string, message string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE jobs
		SET status = $2,
		    last_error = $3,
		    updated_at = now()
		WHERE id = $1
	`, id, StatusFailed, message)
	return err
}

// scanJob keeps the queue row mapping in one place.
func scanJob(row pgx.Row, job *Job) error {
	return row.Scan(
		&job.ID,
		&job.Type,
		&job.InstanceID,
		&job.Status,
		&job.Attempts,
		&job.LastError,
		&job.RunAfter,
		&job.CreatedAt,
		&job.UpdatedAt,
	)
}

// newID generates a compact random identifier for queued work.
func newID() string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(bytes[:])
}
