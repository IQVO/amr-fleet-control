package httpobs

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/riandyrn/otelchi"
	otelchimetric "github.com/riandyrn/otelchi/metric"
)

// quietPaths are the probes: no span, no metric, no access-log line.
var quietPaths = map[string]bool{"/healthz": true, "/readyz": true}

// UseObservability installs the fleet chain on r: RequestID, otelchi server
// span, request duration and in-flight requests, access log, recoverer. Call it
// after telemetry.Setup and before registering routes.
func UseObservability(r chi.Router, serviceName string, logger *slog.Logger, recoverer func(http.Handler) http.Handler) {
	cfg := otelchimetric.NewBaseConfig(serviceName)
	r.Use(
		middleware.RequestID,
		otelchi.Middleware(serviceName, otelchi.WithChiRoutes(r),
			otelchi.WithFilter(func(r *http.Request) bool { return !quietPaths[r.URL.Path] })),
		skipProbes(otelchimetric.NewServerRequestDuration(cfg)),
		skipProbes(otelchimetric.NewServerActiveRequests(cfg)),
		skipProbes(RequestLogger(logger)),
		recoverer,
	)
}

// skipProbes applies mw to every request except the probes.
func skipProbes(mw func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		wrapped := mw(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if quietPaths[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}
			wrapped.ServeHTTP(w, r)
		})
	}
}
