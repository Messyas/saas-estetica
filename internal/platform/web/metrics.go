package web

import (
	"fmt"
	"net/http"
	"sync/atomic"

	"estetica/internal/platform/fault"
)

var total, failures, micros, rejected atomic.Uint64
var workerCycles, workerErrors, outboxProcessed atomic.Uint64

// RecordWorkerCycle updates low-cardinality worker metrics without IDs or PII.
func RecordWorkerCycle(processed int, hadError bool) {
	workerCycles.Add(1)
	if processed > 0 {
		outboxProcessed.Add(uint64(processed))
	}
	if hadError {
		workerErrors.Add(1)
	}
}

func Metrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, err := fmt.Fprintf(
		w,
		"studio_requests_total %d\nstudio_errors_total %d\nstudio_request_seconds_total %f\nstudio_login_rejections_total %d\nstudio_worker_cycles_total %d\nstudio_worker_errors_total %d\nstudio_outbox_processed_total %d\n",
		total.Load(), failures.Load(), float64(micros.Load())/1e6, rejected.Load(),
		workerCycles.Load(), workerErrors.Load(), outboxProcessed.Load(),
	)
	if err != nil {
		report(w, fault.New(fault.CodeMetricsWriteFailed, "metrics.write", 503, err))
	}
}
