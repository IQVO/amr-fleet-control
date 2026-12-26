package httpobs_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/IQVO/amr-fleet-control/internal/adapters/httpobs"
)

func TestProbesLeaveNoSpanAndNoLogLine(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr)))
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })
	var buf bytes.Buffer
	r := chi.NewRouter()
	httpobs.UseObservability(r, "svc", slog.New(slog.NewJSONHandler(&buf, nil)), middleware.Recoverer)
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	for _, p := range []string{"/healthz", "/readyz", "/fleets/{id}"} {
		r.Get(p, ok)
	}
	for _, p := range []string{"/healthz", "/readyz", "/fleets/AMR1"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, p, nil))
	}
	if spans := sr.Ended(); len(spans) != 1 || !strings.Contains(spans[0].Name(), "/fleets/{id}") {
		t.Fatalf("spans = %v, want one for the route", spans)
	}
	if got := strings.Count(buf.String(), "\n"); got != 1 {
		t.Fatalf("log lines = %d, want 1: %s", got, buf.String())
	}
}
