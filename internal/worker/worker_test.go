package worker

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/shghadge/cloudlet/internal/instances"
	"github.com/shghadge/cloudlet/internal/jobs"
)

// fakeQueue records how the worker finishes a claimed job.
type fakeQueue struct {
	job       jobs.Job
	succeeded bool
	failed    bool
	retried   bool
}

// Claim returns the one job configured for the test.
func (q *fakeQueue) Claim(context.Context) (jobs.Job, error) {
	if q.job.ID == "" {
		return jobs.Job{}, jobs.ErrNoPendingJobs
	}
	return q.job, nil
}

// Succeed records that the worker completed the job.
func (q *fakeQueue) Succeed(context.Context, string) error {
	q.succeeded = true
	return nil
}

// Retry records that the worker asked to retry the job.
func (q *fakeQueue) Retry(context.Context, string, string, time.Duration) error {
	q.retried = true
	return nil
}

// Fail records that the worker marked the job terminal.
func (q *fakeQueue) Fail(context.Context, string, string) error {
	q.failed = true
	return nil
}

// fakeLifecycle records instance state changes for worker tests.
type fakeLifecycle struct {
	status     instances.Status
	advanced   []instances.Status
	advanceErr error
}

// Get returns the current fake instance state.
func (l *fakeLifecycle) Get(context.Context, string) (instances.Instance, error) {
	return instances.Instance{ID: "inst_1", Status: l.status}, nil
}

// Advance records each state change and updates the fake state.
func (l *fakeLifecycle) Advance(_ context.Context, _ string, status instances.Status) (instances.Instance, error) {
	if l.advanceErr != nil {
		return instances.Instance{}, l.advanceErr
	}
	l.status = status
	l.advanced = append(l.advanced, status)
	return instances.Instance{ID: "inst_1", Status: status}, nil
}

// TestProcessOneProvisionJobMovesPendingInstanceToRunning covers the first worker path.
func TestProcessOneProvisionJobMovesPendingInstanceToRunning(t *testing.T) {
	queue := &fakeQueue{job: jobs.Job{ID: "job_1", Type: jobs.TypeProvisionInstance, InstanceID: "inst_1"}}
	lifecycle := &fakeLifecycle{status: instances.StatusPending}
	worker := New(queue, lifecycle, slog.Default())

	if err := worker.ProcessOne(context.Background()); err != nil {
		t.Fatal(err)
	}

	if !queue.succeeded {
		t.Fatal("expected job to succeed")
	}
	if lifecycle.status != instances.StatusRunning {
		t.Fatalf("expected status %s, got %s", instances.StatusRunning, lifecycle.status)
	}
}

// TestProcessOneRetriesWhenLifecycleAdvanceFails covers worker retry behavior.
func TestProcessOneRetriesWhenLifecycleAdvanceFails(t *testing.T) {
	queue := &fakeQueue{job: jobs.Job{ID: "job_1", Type: jobs.TypeProvisionInstance, InstanceID: "inst_1"}}
	lifecycle := &fakeLifecycle{status: instances.StatusPending, advanceErr: instances.ErrInvalidState}
	worker := New(queue, lifecycle, slog.Default())

	if err := worker.ProcessOne(context.Background()); err == nil {
		t.Fatal("expected worker to return the retryable error")
	}

	if !queue.retried {
		t.Fatal("expected job to be retried")
	}
	if queue.succeeded {
		t.Fatal("retryable job should not succeed")
	}
	if queue.failed {
		t.Fatal("retryable job should not fail terminally")
	}
}

// TestProcessOneUnknownJobTypeFailsJob covers terminal queue errors.
func TestProcessOneUnknownJobTypeFailsJob(t *testing.T) {
	queue := &fakeQueue{job: jobs.Job{ID: "job_1", Type: jobs.Type("unknown"), InstanceID: "inst_1"}}
	worker := New(queue, &fakeLifecycle{status: instances.StatusPending}, slog.Default())

	if err := worker.ProcessOne(context.Background()); err != nil {
		t.Fatal(err)
	}

	if !queue.failed {
		t.Fatal("expected job to fail")
	}
	if queue.retried {
		t.Fatal("unknown job type should not be retried")
	}
}
