package observability

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var httpRequests = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "cloudlet_http_requests_total",
	Help: "Total HTTP requests handled by Cloudlet.",
}, []string{"method", "path", "status"})

var httpDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name: "cloudlet_http_request_duration_seconds",
	Help: "HTTP request duration in seconds.",
}, []string{"method", "path", "status"})

var workerJobs = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "cloudlet_worker_jobs_total",
	Help: "Total worker jobs processed by Cloudlet.",
}, []string{"type", "outcome"})

var workerDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name: "cloudlet_worker_job_duration_seconds",
	Help: "Worker job duration in seconds.",
}, []string{"type", "outcome"})

// MetricsHandler exposes Prometheus metrics.
func MetricsHandler() http.Handler {
	return promhttp.Handler()
}

// RecordHTTPRequest stores the status and latency for one HTTP request.
func RecordHTTPRequest(method string, path string, status int, duration time.Duration) {
	statusCode := strconv.Itoa(status)
	httpRequests.WithLabelValues(method, path, statusCode).Inc()
	httpDuration.WithLabelValues(method, path, statusCode).Observe(duration.Seconds())
}

// RecordWorkerJob stores the outcome and duration for one worker job.
func RecordWorkerJob(jobType string, outcome string, duration time.Duration) {
	workerJobs.WithLabelValues(jobType, outcome).Inc()
	workerDuration.WithLabelValues(jobType, outcome).Observe(duration.Seconds())
}
