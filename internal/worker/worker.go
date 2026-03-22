package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/shghadge/cloudlet/internal/instances"
	"github.com/shghadge/cloudlet/internal/jobs"
	"github.com/shghadge/cloudlet/internal/observability"
)

// jobQueue is the worker's view of queued jobs.
type jobQueue interface {
	Claim(context.Context) (jobs.Job, error)
	Succeed(context.Context, string) error
	Retry(context.Context, string, string, time.Duration) error
	Fail(context.Context, string, string) error
}

// lifecycleStore is the worker's view of instance state.
type lifecycleStore interface {
	Get(context.Context, string) (instances.Instance, error)
	Advance(context.Context, string, instances.Status) (instances.Instance, error)
}

// Worker processes queued lifecycle jobs.
type Worker struct {
	jobs      jobQueue
	instances lifecycleStore
	logger    *slog.Logger
}

// New creates a worker for queued instance lifecycle jobs.
func New(jobs jobQueue, instances lifecycleStore, logger *slog.Logger) *Worker {
	return &Worker{jobs: jobs, instances: instances, logger: logger}
}

// Run polls for work until the context is canceled.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		if err := w.ProcessOne(ctx); err != nil && !errors.Is(err, jobs.ErrNoPendingJobs) {
			w.logger.Error("process job", "error", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ProcessOne claims and handles a single due job.
func (w *Worker) ProcessOne(ctx context.Context) error {
	start := time.Now()
	job, err := w.jobs.Claim(ctx)
	if err != nil {
		return err
	}

	w.logger.Info("worker job claimed", "job_id", job.ID, "type", job.Type, "instance_id", job.InstanceID)
	if err := w.process(ctx, job); err != nil {
		if errors.Is(err, errUnknownJobType) {
			if failErr := w.jobs.Fail(ctx, job.ID, err.Error()); failErr != nil {
				observability.RecordWorkerJob(string(job.Type), "fail_error", time.Since(start))
				return failErr
			}
			observability.RecordWorkerJob(string(job.Type), "failed", time.Since(start))
			w.logger.Error("worker job failed", "job_id", job.ID, "type", job.Type, "error", err)
			return nil
		}
		if retryErr := w.jobs.Retry(ctx, job.ID, err.Error(), time.Second); retryErr != nil {
			observability.RecordWorkerJob(string(job.Type), "retry_error", time.Since(start))
			return retryErr
		}
		observability.RecordWorkerJob(string(job.Type), "retried", time.Since(start))
		w.logger.Error("worker job retrying", "job_id", job.ID, "type", job.Type, "error", err)
		return err
	}

	if err := w.jobs.Succeed(ctx, job.ID); err != nil {
		observability.RecordWorkerJob(string(job.Type), "succeed_error", time.Since(start))
		return err
	}
	observability.RecordWorkerJob(string(job.Type), "succeeded", time.Since(start))
	w.logger.Info("worker job succeeded", "job_id", job.ID, "type", job.Type, "instance_id", job.InstanceID)
	return nil
}

var errUnknownJobType = errors.New("unknown job type")

// process routes a claimed job to its lifecycle action.
func (w *Worker) process(ctx context.Context, job jobs.Job) error {
	switch job.Type {
	case jobs.TypeProvisionInstance:
		return w.provision(ctx, job.InstanceID)
	case jobs.TypeTerminateInstance:
		return w.terminate(ctx, job.InstanceID)
	case jobs.TypeResizeInstance:
		return w.finishResize(ctx, job.InstanceID)
	default:
		return fmt.Errorf("%w: %s", errUnknownJobType, job.Type)
	}
}

// provision advances a new instance to RUNNING and tolerates retries.
func (w *Worker) provision(ctx context.Context, id string) error {
	instance, err := w.instances.Get(ctx, id)
	if err != nil {
		return err
	}

	switch instance.Status {
	case instances.StatusPending:
		if _, err := w.instances.Advance(ctx, id, instances.StatusProvisioning); err != nil {
			return err
		}
		_, err = w.instances.Advance(ctx, id, instances.StatusRunning)
		return err
	case instances.StatusProvisioning:
		_, err = w.instances.Advance(ctx, id, instances.StatusRunning)
		return err
	case instances.StatusRunning:
		return nil
	default:
		return fmt.Errorf("provision instance %s from %s", id, instance.Status)
	}
}

// terminate advances a terminating instance to DELETED and tolerates retries.
func (w *Worker) terminate(ctx context.Context, id string) error {
	instance, err := w.instances.Get(ctx, id)
	if err != nil {
		return err
	}

	switch instance.Status {
	case instances.StatusTerminating:
		_, err = w.instances.Advance(ctx, id, instances.StatusDeleted)
		return err
	case instances.StatusDeleted:
		return nil
	default:
		return fmt.Errorf("terminate instance %s from %s", id, instance.Status)
	}
}

// finishResize marks a resize complete after the requested shape is stored.
func (w *Worker) finishResize(ctx context.Context, id string) error {
	instance, err := w.instances.Get(ctx, id)
	if err != nil {
		return err
	}

	switch instance.Status {
	case instances.StatusResizing:
		_, err = w.instances.Advance(ctx, id, instances.StatusRunning)
		return err
	case instances.StatusRunning:
		return nil
	default:
		return fmt.Errorf("resize instance %s from %s", id, instance.Status)
	}
}
