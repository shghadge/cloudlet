package instances

import "testing"

// TestValidateTransitionAllowsExpectedLifecycleStep covers the core happy path.
func TestValidateTransitionAllowsExpectedLifecycleStep(t *testing.T) {
	if err := ValidateTransition(StatusPending, StatusProvisioning); err != nil {
		t.Fatalf("expected transition to be allowed: %v", err)
	}
}

// TestValidateTransitionRejectsInvalidLifecycleStep covers guarded state changes.
func TestValidateTransitionRejectsInvalidLifecycleStep(t *testing.T) {
	if err := ValidateTransition(StatusPending, StatusResizing); err == nil {
		t.Fatal("expected transition to be rejected")
	}
}

// TestValidateResizeInputRejectsInvalidShape covers basic resize validation.
func TestValidateResizeInputRejectsInvalidShape(t *testing.T) {
	if err := ValidateResizeInput(ResizeInput{CPU: 0, MemoryMB: 1024}); err == nil {
		t.Fatal("expected resize validation to fail")
	}
}
