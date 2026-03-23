package instances

import "testing"

// TestValidateTransitionAllowsExpectedLifecycleSteps covers the core happy paths.
func TestValidateTransitionAllowsExpectedLifecycleSteps(t *testing.T) {
	tests := []struct {
		from Status
		to   Status
	}{
		{StatusPending, StatusProvisioning},
		{StatusProvisioning, StatusRunning},
		{StatusRunning, StatusResizing},
		{StatusRunning, StatusTerminating},
		{StatusResizing, StatusRunning},
		{StatusTerminating, StatusDeleted},
	}

	for _, test := range tests {
		if err := ValidateTransition(test.from, test.to); err != nil {
			t.Fatalf("expected transition %s to %s to be allowed: %v", test.from, test.to, err)
		}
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
