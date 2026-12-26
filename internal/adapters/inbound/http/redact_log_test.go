package http

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// redactPGError is a driver error whose text quotes a row value.
type redactPGError struct{}

func (redactPGError) Error() string {
	return `ERROR: invalid input syntax for type uuid: "SECRET-4711" (SQLSTATE 22P02)`
}

func (redactPGError) SQLState() string { return "22P02" }

// captureRedactLog makes the default logger write to the returned buffer.
func captureRedactLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}

var errRedactPG = errors.Join(redactPGError{})

func TestPanickedErrorLogIsRedacted(t *testing.T) {
	logs := captureRedactLog(t)
	h := recoverPanic(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(errRedactPG) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	got := logs.String()
	if strings.Contains(got, "SECRET-4711") || !strings.Contains(got, "22P02") {
		t.Errorf("want the SQLSTATE and no row value, got %q", got)
	}
}
