package jobs

import "time"

// Type names the work a job performs.
type Type string

// Status is the current queue state of a job.
type Status string

const (
	TypeProvisionInstance Type = "provision_instance"
	TypeTerminateInstance Type = "terminate_instance"
	TypeResizeInstance    Type = "resize_instance"

	StatusPending   Status = "PENDING"
	StatusRunning   Status = "RUNNING"
	StatusSucceeded Status = "SUCCEEDED"
	StatusFailed    Status = "FAILED"
)

// Job is one queued unit of lifecycle work.
type Job struct {
	ID         string
	Type       Type
	InstanceID string
	Status     Status
	Attempts   int
	LastError  *string
	RunAfter   time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
