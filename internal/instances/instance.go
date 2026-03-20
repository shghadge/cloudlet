package instances

import "time"

// Status is the current lifecycle state of an instance.
type Status string

const (
	StatusPending      Status = "PENDING"
	StatusProvisioning Status = "PROVISIONING"
	StatusRunning      Status = "RUNNING"
	StatusResizing     Status = "RESIZING"
	StatusTerminating  Status = "TERMINATING"
	StatusDeleted      Status = "DELETED"
	StatusFailed       Status = "FAILED"
)

// Instance is the compute resource Cloudlet manages.
type Instance struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Status    Status     `json:"status"`
	CPU       int        `json:"cpu"`
	MemoryMB  int        `json:"memory_mb"`
	Image     string     `json:"image"`
	Version   int        `json:"version"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DeletedAt *time.Time `json:"-"`
}

// CreateInput is the request body for a new instance.
type CreateInput struct {
	Name     string `json:"name"`
	CPU      int    `json:"cpu"`
	MemoryMB int    `json:"memory_mb"`
	Image    string `json:"image"`
}

// ResizeInput is the request body for changing instance size.
type ResizeInput struct {
	CPU      int `json:"cpu"`
	MemoryMB int `json:"memory_mb"`
}

// IdempotentCreateResult includes replay details for a create request.
type IdempotentCreateResult struct {
	Instance Instance
	Status   int
	Replayed bool
}
