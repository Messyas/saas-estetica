package web

import (
	"fmt"
	"net/http"
	"sync/atomic"

	"estetica/internal/platform/fault"
)

var total, failures, micros, rejected atomic.Uint64

func Metrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, err := fmt.Fprintf(w, "studio_requests_total %d\nstudio_errors_total %d\nstudio_request_seconds_total %f\nstudio_login_rejections_total %d\n", total.Load(), failures.Load(), float64(micros.Load())/1e6, rejected.Load())
	if err != nil {
		report(w, fault.New(fault.CodeMetricsWriteFailed, "metrics.write", 503, err))
	}
}
