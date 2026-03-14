package instances

import "fmt"

// CanTransition reports whether the lifecycle state change is allowed.
func CanTransition(from Status, to Status) bool {
	switch from {
	case StatusPending:
		return to == StatusProvisioning || to == StatusTerminating || to == StatusFailed
	case StatusProvisioning:
		return to == StatusRunning || to == StatusFailed || to == StatusTerminating
	case StatusRunning:
		return to == StatusResizing || to == StatusTerminating || to == StatusFailed
	case StatusResizing:
		return to == StatusRunning || to == StatusFailed || to == StatusTerminating
	case StatusTerminating:
		return to == StatusDeleted || to == StatusFailed
	case StatusDeleted, StatusFailed:
		return false
	default:
		return false
	}
}

// ValidateTransition returns a useful error for invalid lifecycle changes.
func ValidateTransition(from Status, to Status) error {
	if CanTransition(from, to) {
		return nil
	}
	return fmt.Errorf("invalid instance transition %s -> %s", from, to)
}

// ValidateCreateInput checks the minimum fields needed to create an instance.
func ValidateCreateInput(input CreateInput) error {
	if input.Name == "" {
		return fmt.Errorf("name is required")
	}
	if input.CPU <= 0 {
		return fmt.Errorf("cpu must be greater than zero")
	}
	if input.MemoryMB <= 0 {
		return fmt.Errorf("memory_mb must be greater than zero")
	}
	if input.Image == "" {
		return fmt.Errorf("image is required")
	}
	return nil
}

// ValidateResizeInput checks the requested shape before changing state.
func ValidateResizeInput(input ResizeInput) error {
	if input.CPU <= 0 {
		return fmt.Errorf("cpu must be greater than zero")
	}
	if input.MemoryMB <= 0 {
		return fmt.Errorf("memory_mb must be greater than zero")
	}
	return nil
}
