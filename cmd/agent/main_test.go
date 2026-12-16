package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	models "github.com/mr-diesel/go-metrics/internal/model"
)

func TestRunReports_SendsGaugesWhileCounterIsSlow(t *testing.T) {
	const interval = 250 * time.Millisecond
	const gaugeName = "Temperature"
	metrics := &agentMetrics{
		gauges:   map[string]float64{gaugeName: 12.5},
		counters: map[string]int64{models.PollCount: 5},
	}
	var mu sync.Mutex
	requests := make(map[string]int)
	server := newMetricTestServer(t, func(w http.ResponseWriter, r *http.Request, metric models.Metrics) {
		mu.Lock()
		requests[metric.ID]++
		mu.Unlock()

		if metric.ID == models.PollCount {
			if metric.Delta == nil || *metric.Delta != 5 {
				t.Error("each report should send the pending PollCount of 5")
			}
			<-r.Context().Done()
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	// Stop between the second and third reports, before the per-request timeout.
	ctx, cancel := context.WithTimeout(t.Context(), 2*interval+interval/2)
	defer cancel()
	metrics.runReports(ctx, server.URL, interval, slog.Default())
	server.Close()

	for _, name := range []string{models.PollCount, gaugeName} {
		if got := requests[name]; got != 2 {
			t.Errorf("requests for %s = %d, want 2", name, got)
		}
	}
}

func TestReport_PreservesNewPolls(t *testing.T) {
	metrics := &agentMetrics{
		gauges:   make(map[string]float64),
		counters: map[string]int64{models.PollCount: 5},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		metrics.collect()
		metrics.collect()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	if err := metrics.report(t.Context(), server.URL); err != nil {
		t.Fatalf("report: %v", err)
	}
	_, counters := metrics.snapshot()
	if got := counters[models.PollCount]; got != 2 {
		t.Errorf("PollCount = %d, want 2", got)
	}
}

func TestReport_DeductsPollCountAfterGaugeError(t *testing.T) {
	metrics := &agentMetrics{
		gauges:   map[string]float64{"Temperature": 12.5},
		counters: map[string]int64{models.PollCount: 5},
	}

	server := newMetricTestServer(t, func(w http.ResponseWriter, _ *http.Request, metric models.Metrics) {
		switch metric.ID {
		case "Temperature":
			w.WriteHeader(http.StatusInternalServerError)
		case models.PollCount:
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected metric %q", metric.ID)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	defer server.Close()

	if err := metrics.report(t.Context(), server.URL); err == nil {
		t.Error("report returned nil after gauge failed")
	}
	_, counters := metrics.snapshot()
	if got := counters[models.PollCount]; got != 0 {
		t.Errorf("PollCount = %d, want 0", got)
	}
}

func TestReport_KeepsPollCountAfterCounterError(t *testing.T) {
	metrics := &agentMetrics{counters: map[string]int64{models.PollCount: 5}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	if err := metrics.report(t.Context(), server.URL); err == nil {
		t.Fatal("report returned nil after counter failed")
	}
	_, counters := metrics.snapshot()
	if got := counters[models.PollCount]; got != 5 {
		t.Errorf("PollCount = %d, want 5", got)
	}
}
