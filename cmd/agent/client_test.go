package main

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	models "github.com/mr-diesel/go-metrics/internal/model"
)

func newMetricTestServer(t *testing.T, handle func(http.ResponseWriter, *http.Request, models.Metrics)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/update" {
			t.Errorf("request = %s %s, want POST /update", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		if got := r.Header.Get("Content-Encoding"); got != "gzip" {
			t.Errorf("Content-Encoding = %q, want gzip", got)
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}

		reader, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Errorf("gzip.NewReader: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer reader.Close()

		body, err := io.ReadAll(reader)
		if err != nil {
			t.Errorf("read gzip body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var metric models.Metrics
		if err := json.Unmarshal(body, &metric); err != nil {
			t.Errorf("decode metric: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		handle(w, r, metric)
	}))
}

func TestSendMetrics_ReturnsOnlySentCounters(t *testing.T) {
	const delta int64 = 5
	tests := []struct {
		name     string
		status   int
		wantErr  bool
		wantSent map[string]int64
	}{
		{"HTTP 500", http.StatusInternalServerError, true, nil},
		{"HTTP 200", http.StatusOK, false, map[string]int64{models.PollCount: delta}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newMetricTestServer(t, func(w http.ResponseWriter, _ *http.Request, metric models.Metrics) {
				if metric.ID != models.PollCount || metric.MType != models.Counter {
					t.Errorf("got %s %q, want counter %q", metric.MType, metric.ID, models.PollCount)
				}
				if metric.Delta == nil {
					t.Error("missing counter delta")
				} else if *metric.Delta != delta {
					t.Errorf("delta = %d, want %d", *metric.Delta, delta)
				}

				w.WriteHeader(tt.status)
			})
			defer server.Close()

			counters := map[string]int64{models.PollCount: delta}
			sentCounters, err := SendMetrics(t.Context(), server.URL, nil, counters)
			if (err != nil) != tt.wantErr {
				t.Errorf("SendMetrics returned err = %v, wantErr = %t", err, tt.wantErr)
			}
			if !maps.Equal(sentCounters, tt.wantSent) {
				t.Errorf("sent counters = %v, want %v", sentCounters, tt.wantSent)
			}
			if got := counters[models.PollCount]; got != delta {
				t.Errorf("input PollCount = %d, want %d", got, delta)
			}
		})
	}
}

func TestSendMetrics_RejectsRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update":
			http.Redirect(w, r, "/receipt", http.StatusFound)
		case "/receipt":
			t.Errorf("client followed redirect: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	counters := map[string]int64{models.PollCount: 5}
	sentCounters, err := SendMetrics(t.Context(), server.URL, nil, counters)
	if err == nil {
		t.Error("SendMetrics returned nil after redirect")
	}
	if len(sentCounters) != 0 {
		t.Errorf("sent counters after redirect = %v, want none", sentCounters)
	}
}

func TestSendMetrics_PostsGaugeAsJSON(t *testing.T) {
	const wantID = "room/temperature%2F"
	const wantValue = 12.5
	var requests int
	server := newMetricTestServer(t, func(w http.ResponseWriter, _ *http.Request, metric models.Metrics) {
		requests++
		if metric.ID != wantID || metric.MType != models.Gauge {
			t.Errorf("got %s %q, want gauge %q", metric.MType, metric.ID, wantID)
		}
		if metric.Value == nil {
			t.Error("missing gauge value")
		} else if *metric.Value != wantValue {
			t.Errorf("value = %v, want %v", *metric.Value, wantValue)
		}

		w.WriteHeader(http.StatusOK)
	})
	gauges := map[string]float64{wantID: wantValue}
	_, err := SendMetrics(t.Context(), server.URL, gauges, nil)
	server.Close()

	if err != nil {
		t.Fatalf("SendMetrics: %v", err)
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1", requests)
	}
}

func TestSendMetrics_SendsGaugeWhenCounterFails(t *testing.T) {
	var gaugeReceived, counterReceived bool
	server := newMetricTestServer(t, func(w http.ResponseWriter, _ *http.Request, metric models.Metrics) {
		switch metric.ID {
		case "Temperature":
			gaugeReceived = true
			w.WriteHeader(http.StatusOK)
		case models.PollCount:
			counterReceived = true
			w.WriteHeader(http.StatusInternalServerError)
		default:
			t.Errorf("unexpected metric %q", metric.ID)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	gauges := map[string]float64{"Temperature": 12.5}
	counters := map[string]int64{models.PollCount: 5}
	sentCounters, err := SendMetrics(t.Context(), server.URL, gauges, counters)
	server.Close()

	if !gaugeReceived || !counterReceived {
		t.Errorf("received gauge = %t, counter = %t; want both", gaugeReceived, counterReceived)
	}
	if err == nil {
		t.Error("SendMetrics returned nil after counter failed")
	}
	if len(sentCounters) != 0 {
		t.Errorf("sent counters = %v, want none", sentCounters)
	}
}

func TestSendMetrics_ReturnsSentCountersOnDeadline(t *testing.T) {
	server := newMetricTestServer(t, func(w http.ResponseWriter, r *http.Request, metric models.Metrics) {
		switch metric.ID {
		case models.PollCount:
			w.WriteHeader(http.StatusOK)
		case "Temperature":
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
				w.WriteHeader(http.StatusOK)
			}
		default:
			t.Errorf("unexpected metric %q", metric.ID)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	gauges := map[string]float64{"Temperature": 12.5}
	counters := map[string]int64{models.PollCount: 5}
	sentCounters, err := SendMetrics(ctx, server.URL, gauges, counters)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("SendMetrics error = %v, want deadline exceeded", err)
	}
	if got := sentCounters[models.PollCount]; got != 5 {
		t.Errorf("sent PollCount = %d, want 5", got)
	}
}

func TestSendMetrics_ReportsAllErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	const gaugeName = "Temperature"
	gauges := map[string]float64{gaugeName: 12.5}
	counters := map[string]int64{models.PollCount: 5}
	_, err := SendMetrics(t.Context(), server.URL, gauges, counters)
	if err == nil {
		t.Fatal("SendMetrics returned nil after both requests failed")
	}
	for _, name := range []string{gaugeName, models.PollCount} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q is missing metric %q", err, name)
		}
	}
}
