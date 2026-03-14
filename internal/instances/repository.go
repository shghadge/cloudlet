package instances

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("instance not found")
var ErrInvalidState = errors.New("instance state does not allow this operation")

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

	instance := Instance{
		ID:       newID(),
		Name:     input.Name,
		Status:   StatusPending,
		CPU:      input.CPU,
		MemoryMB: input.MemoryMB,
		Image:    input.Image,
	}

	row := r.db.QueryRow(ctx, `
		INSERT INTO instances (id, name, status, cpu, memory_mb, image)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, name, status, cpu, memory_mb, image, version, created_at, updated_at, deleted_at
	`, instance.ID, instance.Name, instance.Status, instance.CPU, instance.MemoryMB, instance.Image)

	if err := scanInstance(row, &instance); err != nil {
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

// Delete moves an instance into TERMINATING so a later worker can finish cleanup.
func (r *Repository) Delete(ctx context.Context, id string) (Instance, error) {
	return r.transition(ctx, id, StatusTerminating, nil)
}

// Resize records the new shape and moves a RUNNING instance into RESIZING.
func (r *Repository) Resize(ctx context.Context, id string, input ResizeInput) (Instance, error) {
	if err := ValidateResizeInput(input); err != nil {
		return Instance{}, err
	}
	return r.transition(ctx, id, StatusResizing, &input)
}

// transition validates and writes one lifecycle change under a row lock.
func (r *Repository) transition(ctx context.Context, id string, next Status, resize *ResizeInput) (Instance, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Instance{}, err
	}
	defer tx.Rollback(ctx)

	var current Instance
	row := tx.QueryRow(ctx, `
		SELECT id, name, status, cpu, memory_mb, image, version, created_at, updated_at, deleted_at
		FROM instances
		WHERE id = $1
		FOR UPDATE
	`, id)
	if err := scanInstance(row, &current); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Instance{}, ErrNotFound
		}
		return Instance{}, err
	}

	if err := ValidateTransition(current.Status, next); err != nil {
		return Instance{}, fmt.Errorf("%w: %v", ErrInvalidState, err)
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
		    updated_at = now()
		WHERE id = $1
		RETURNING id, name, status, cpu, memory_mb, image, version, created_at, updated_at, deleted_at
	`, id, next, cpu, memoryMB)
	if err := scanInstance(row, &updated); err != nil {
		return Instance{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Instance{}, err
	}
	return updated, nil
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
