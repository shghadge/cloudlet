package outbox

import (
	"context"
	"time"
)

// Type names a durable event produced by the control plane.
type Type string

// Status is the processing state of an outbox event.
type Status string

const (
	StatusPending   Status = "PENDING"
	StatusRunning   Status = "RUNNING"
	StatusProcessed Status = "PROCESSED"
	StatusFailed    Status = "FAILED"
)

// Event is one durable message waiting for internal processing.
type Event struct {
	ID            string
	AggregateType string
	AggregateID   string
	Type          Type
	Payload       []byte
	Status        Status
	Attempts      int
	LastError     *string
	RunAfter      time.Time
	ProcessedAt   *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Handler processes one claimed outbox event.
type Handler func(context.Context, Event) error
