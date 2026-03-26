package instances

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shghadge/cloudlet/internal/jobs"
	"github.com/shghadge/cloudlet/internal/outbox"
)

var ErrNotFound = errors.New("instance not found")
var ErrInvalidState = errors.New("instance state does not allow this operation")
var ErrIdempotencyConflict = errors.New("idempotency key reused with different payload")
var ErrVersionConflict = errors.New("instance version conflict")

// lifecycleEventPayload is the outbox shape for instance lifecycle events.
type lifecycleEventPayload struct {
	InstanceID string `json:"instance_id"`
	From       Status `json:"from,omitempty"`
	To         Status `json:"to"`
	CPU        int    `json:"cpu"`
	MemoryMB   int    `json:"memory_mb"`
	Image      string `json:"image"`
	Version    int    `json:"version"`
}

// Repository stores and updates instances in Postgres.
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository stores instance state in Postgres.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// Create persists a new instance in PENDING state.
func (r *Repository) Create(ctx context.Context, input CreateInput) (Instance, error) {
	if err := ValidateCreateInput(input); err != nil {
		return Instance{}, err
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Instance{}, err
	}
	defer tx.Rollback(ctx)

	instance, err := r.createTx(ctx, tx, input)
	if err != nil {
		return Instance{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Instance{}, err
	}
	return instance, nil
}

// CreateIdempotent returns the saved create response for repeated requests.
func (r *Repository) CreateIdempotent(ctx context.Context, key string, fingerprint string, input CreateInput) (IdempotentCreateResult, error) {
	if err := ValidateCreateInput(input); err != nil {
		return IdempotentCreateResult{}, err
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return IdempotentCreateResult{}, err
	}
	defer tx.Rollback(ctx)

	inserted, err := reserveIdempotencyKey(ctx, tx, key, fingerprint)
	if err != nil {
		return IdempotentCreateResult{}, err
	}
	if !inserted {
		result, err := readIdempotencyResult(ctx, tx, key, fingerprint)
		if err != nil {
			return IdempotentCreateResult{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return IdempotentCreateResult{}, err
		}
		return result, nil
	}

	instance, err := r.createTx(ctx, tx, input)
	if err != nil {
		return IdempotentCreateResult{}, err
	}
	responseBody, err := json.Marshal(instance)
	if err != nil {
		return IdempotentCreateResult{}, err
	}
	if err := saveIdempotencyResult(ctx, tx, key, 201, responseBody); err != nil {
		return IdempotentCreateResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return IdempotentCreateResult{}, err
	}
	return IdempotentCreateResult{Instance: instance, Status: 201}, nil
}

// createTx stores an instance and its first worker job together.
func (r *Repository) createTx(ctx context.Context, tx pgx.Tx, input CreateInput) (Instance, error) {
	instance := Instance{
		ID:       newID(),
		Name:     input.Name,
		Status:   StatusPending,
		CPU:      input.CPU,
		MemoryMB: input.MemoryMB,
		Image:    input.Image,
	}

	row := tx.QueryRow(ctx, `
		INSERT INTO instances (id, name, status, cpu, memory_mb, image)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, name, status, cpu, memory_mb, image, version, created_at, updated_at, deleted_at
	`, instance.ID, instance.Name, instance.Status, instance.CPU, instance.MemoryMB, instance.Image)

	if err := scanInstance(row, &instance); err != nil {
		return Instance{}, err
	}
	if err := jobs.EnqueueTx(ctx, tx, jobs.TypeProvisionInstance, instance.ID); err != nil {
		return Instance{}, err
	}
	if err := auditTx(ctx, tx, instance.ID, "instance.create_requested", "", instance.Status); err != nil {
		return Instance{}, err
	}
	if err := outboxTx(ctx, tx, "instance.create_requested", nil, instance); err != nil {
		return Instance{}, err
	}
	return instance, nil
}

// List returns active instances in creation order.
func (r *Repository) List(ctx context.Context) ([]Instance, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, name, status, cpu, memory_mb, image, version, created_at, updated_at, deleted_at
		FROM instances
		WHERE status <> $1
		ORDER BY created_at ASC
	`, StatusDeleted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	instances := make([]Instance, 0)
	for rows.Next() {
		var instance Instance
		if err := scanInstance(rows, &instance); err != nil {
			return nil, err
		}
		instances = append(instances, instance)
	}
	return instances, rows.Err()
}

// Get returns one instance by ID.
func (r *Repository) Get(ctx context.Context, id string) (Instance, error) {
	var instance Instance
	row := r.db.QueryRow(ctx, `
		SELECT id, name, status, cpu, memory_mb, image, version, created_at, updated_at, deleted_at
		FROM instances
		WHERE id = $1
	`, id)
	if err := scanInstance(row, &instance); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Instance{}, ErrNotFound
		}
		return Instance{}, err
	}
	return instance, nil
}

// Delete moves an instance into TERMINATING so a later worker can finish cleanup.
func (r *Repository) Delete(ctx context.Context, id string, expectedVersion *int) (Instance, error) {
	return r.transition(ctx, id, StatusTerminating, nil, jobs.TypeTerminateInstance, expectedVersion)
}

// Resize records the new shape and moves a RUNNING instance into RESIZING.
func (r *Repository) Resize(ctx context.Context, id string, input ResizeInput, expectedVersion *int) (Instance, error) {
	if err := ValidateResizeInput(input); err != nil {
		return Instance{}, err
	}
	return r.transition(ctx, id, StatusResizing, &input, jobs.TypeResizeInstance, expectedVersion)
}

// transition validates and writes one lifecycle change under a row lock.
func (r *Repository) transition(ctx context.Context, id string, next Status, resize *ResizeInput, jobType jobs.Type, expectedVersion *int) (Instance, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Instance{}, err
	}
	defer tx.Rollback(ctx)

	previous, updated, err := r.transitionTx(ctx, tx, id, next, resize, expectedVersion)
	if err != nil {
		return Instance{}, err
	}
	if err := jobs.EnqueueTx(ctx, tx, jobType, id); err != nil {
		return Instance{}, err
	}
	if err := auditTx(ctx, tx, id, eventForJob(jobType), previous.Status, updated.Status); err != nil {
		return Instance{}, err
	}
	if err := outboxTx(ctx, tx, eventForJob(jobType), &previous, updated); err != nil {
		return Instance{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Instance{}, err
	}
	return updated, nil
}

// Advance moves an instance between states without enqueueing another job.
func (r *Repository) Advance(ctx context.Context, id string, next Status) (Instance, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Instance{}, err
	}
	defer tx.Rollback(ctx)

	previous, updated, err := r.transitionTx(ctx, tx, id, next, nil, nil)
	if err != nil {
		return Instance{}, err
	}
	if err := auditTx(ctx, tx, id, "instance.status_changed", previous.Status, updated.Status); err != nil {
		return Instance{}, err
	}
	if err := outboxTx(ctx, tx, "instance.status_changed", &previous, updated); err != nil {
		return Instance{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Instance{}, err
	}
	return updated, nil
}

// transitionTx validates and writes one lifecycle change under a row lock.
func (r *Repository) transitionTx(ctx context.Context, tx pgx.Tx, id string, next Status, resize *ResizeInput, expectedVersion *int) (Instance, Instance, error) {
	var current Instance
	row := tx.QueryRow(ctx, `
		SELECT id, name, status, cpu, memory_mb, image, version, created_at, updated_at, deleted_at
		FROM instances
		WHERE id = $1
		FOR UPDATE
	`, id)
	if err := scanInstance(row, &current); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Instance{}, Instance{}, ErrNotFound
		}
		return Instance{}, Instance{}, err
	}

	if expectedVersion != nil && current.Version != *expectedVersion {
		return Instance{}, Instance{}, ErrVersionConflict
	}

	if err := ValidateTransition(current.Status, next); err != nil {
		return Instance{}, Instance{}, fmt.Errorf("%w: %v", ErrInvalidState, err)
	}

	cpu := current.CPU
	memoryMB := current.MemoryMB
	if resize != nil {
		cpu = resize.CPU
		memoryMB = resize.MemoryMB
	}

	var updated Instance
	row = tx.QueryRow(ctx, `
		UPDATE instances
		SET status = $2,
		    cpu = $3,
		    memory_mb = $4,
		    version = version + 1,
		    updated_at = now(),
		    deleted_at = CASE WHEN $2 = $5 THEN now() ELSE deleted_at END
		WHERE id = $1
		RETURNING id, name, status, cpu, memory_mb, image, version, created_at, updated_at, deleted_at
	`, id, next, cpu, memoryMB, StatusDeleted)
	if err := scanInstance(row, &updated); err != nil {
		return Instance{}, Instance{}, err
	}
	return current, updated, nil
}

// reserveIdempotencyKey claims a key for the request that will create the response.
func reserveIdempotencyKey(ctx context.Context, tx pgx.Tx, key string, fingerprint string) (bool, error) {
	tag, err := tx.Exec(ctx, `
		INSERT INTO idempotency_keys (key, request_fingerprint, response_status, response_body)
		VALUES ($1, $2, 0, '{}'::jsonb)
		ON CONFLICT DO NOTHING
	`, key, fingerprint)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// readIdempotencyResult returns the saved response or a payload conflict.
func readIdempotencyResult(ctx context.Context, tx pgx.Tx, key string, fingerprint string) (IdempotentCreateResult, error) {
	var storedFingerprint string
	var status int
	var responseBody []byte
	row := tx.QueryRow(ctx, `
		SELECT request_fingerprint, response_status, response_body
		FROM idempotency_keys
		WHERE key = $1
		FOR UPDATE
	`, key)
	if err := row.Scan(&storedFingerprint, &status, &responseBody); err != nil {
		return IdempotentCreateResult{}, err
	}
	if storedFingerprint != fingerprint {
		return IdempotentCreateResult{}, ErrIdempotencyConflict
	}

	var instance Instance
	if err := json.Unmarshal(responseBody, &instance); err != nil {
		return IdempotentCreateResult{}, err
	}
	return IdempotentCreateResult{Instance: instance, Status: status, Replayed: true}, nil
}

// saveIdempotencyResult stores the response that future retries should replay.
func saveIdempotencyResult(ctx context.Context, tx pgx.Tx, key string, status int, responseBody []byte) error {
	_, err := tx.Exec(ctx, `
		UPDATE idempotency_keys
		SET response_status = $2,
		    response_body = $3,
		    updated_at = now()
		WHERE key = $1
	`, key, status, responseBody)
	return err
}

// auditTx writes one lifecycle event inside the current transaction.

// outboxTx writes one lifecycle event for later internal processing.
func outboxTx(ctx context.Context, tx pgx.Tx, eventType string, previous *Instance, current Instance) error {
	payload := lifecycleEventPayload{
		InstanceID: current.ID,
		To:         current.Status,
		CPU:        current.CPU,
		MemoryMB:   current.MemoryMB,
		Image:      current.Image,
		Version:    current.Version,
	}
	if previous != nil {
		payload.From = previous.Status
	}
	return outbox.EnqueueTx(ctx, tx, "instance", current.ID, outbox.Type(eventType), payload)
}

func auditTx(ctx context.Context, tx pgx.Tx, instanceID string, eventType string, from Status, to Status) error {
	if from == "" {
		_, err := tx.Exec(ctx, `
			INSERT INTO audit_logs (instance_id, event_type, metadata)
			VALUES ($1, $2, jsonb_build_object('to', $3::text))
		`, instanceID, eventType, to)
		return err
	}

	_, err := tx.Exec(ctx, `
		INSERT INTO audit_logs (instance_id, event_type, metadata)
		VALUES ($1, $2, jsonb_build_object('from', $3::text, 'to', $4::text))
	`, instanceID, eventType, from, to)
	return err
}

// eventForJob names the audit event for a user-requested lifecycle change.
func eventForJob(jobType jobs.Type) string {
	switch jobType {
	case jobs.TypeTerminateInstance:
		return "instance.delete_requested"
	case jobs.TypeResizeInstance:
		return "instance.resize_requested"
	default:
		return "instance.status_change_requested"
	}
}

// scanInstance keeps SELECT lists explicit while sharing the row mapping.
func scanInstance(row pgx.Row, instance *Instance) error {
	return row.Scan(
		&instance.ID,
		&instance.Name,
		&instance.Status,
		&instance.CPU,
		&instance.MemoryMB,
		&instance.Image,
		&instance.Version,
		&instance.CreatedAt,
		&instance.UpdatedAt,
		&instance.DeletedAt,
	)
}

// newID generates a compact random identifier for demo resources.
func newID() string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(bytes[:])
}
