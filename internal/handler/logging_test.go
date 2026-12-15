package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func TestWithRequestLogging(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	const delay = time.Millisecond
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(delay)
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "abc")
	})

	const route = "/metrics/{name}"
	router := chi.NewRouter()
	router.Use(WithRequestLogging(logger))
	router.Post(route, next)

	req := httptest.NewRequest(http.MethodPost, "/metrics/Alloc?unit=bytes", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	var entry struct {
		Level    string
		Method   string
		URI      string
		Route    string
		Duration time.Duration
		Status   int
		Size     int
	}
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("expected one JSON log entry: %v", err)
	}
	if entry.Level != "INFO" {
		t.Errorf("level = %q, want INFO", entry.Level)
	}
	if entry.Method != req.Method || entry.URI != req.RequestURI {
		t.Errorf("logged request = %s %s, want %s %s", entry.Method, entry.URI, req.Method, req.RequestURI)
	}
	if entry.Route != route {
		t.Errorf("route = %q, want %q", entry.Route, route)
	}
	if entry.Duration < delay {
		t.Errorf("duration = %v, want at least %v", entry.Duration, delay)
	}
	if entry.Status != http.StatusCreated || entry.Size != len("abc") {
		t.Errorf("logged status = %d, size = %d, want 201 and 3", entry.Status, entry.Size)
	}
}
