package main

import (
	"context"
	"flag"
	"log/slog"
	"maps"
	"math"
	"os"
	"sync"
	"time"

	"github.com/mr-diesel/go-metrics/internal/agent"
	"github.com/mr-diesel/go-metrics/internal/config"
)

type agentMetrics struct {
	mu       sync.Mutex
	gauges   map[string]float64
	counters map[string]int64
}

func (m *agentMetrics) collect() {
	m.mu.Lock()
	defer m.mu.Unlock()

	agent.CollectMetrics(m.gauges, m.counters)
}

func (m *agentMetrics) snapshot() (map[string]float64, map[string]int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.gauges), maps.Clone(m.counters)
}

func (m *agentMetrics) report(ctx context.Context, baseURL string) error {
	gauges, counters := m.snapshot()
	sentCounters, err := SendMetrics(ctx, baseURL, gauges, counters)

	m.mu.Lock()
	defer m.mu.Unlock()
	for name, value := range sentCounters {
		m.counters[name] -= value
	}
	return err
}

func (m *agentMetrics) runReports(ctx context.Context, baseURL string, reportInterval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(reportInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case tick := <-ticker.C:
			reportCtx, cancel := context.WithDeadline(ctx, tick.Add(reportInterval))
			err := m.report(reportCtx, baseURL)
			cancel()
			if err != nil && ctx.Err() == nil {
				logger.Error("Failed to send metrics", "error", err)
			}
		}
	}
}

func main() {
	logger := slog.Default()

	addr := flag.String("a", "localhost:8080", "HTTP server address")
	pollSeconds := flag.Int64("p", 2, "poll interval in seconds")
	reportSeconds := flag.Int64("r", 10, "report interval in seconds")
	flag.Parse()

	err := config.ApplyEnvToFlag("ADDRESS", "a")
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
	err = config.ApplyEnvToFlag("POLL_INTERVAL", "p")
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
	err = config.ApplyEnvToFlag("REPORT_INTERVAL", "r")
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}

	const maxIntervalSeconds = math.MaxInt64 / int64(time.Second)
	if *pollSeconds <= 0 || *pollSeconds > maxIntervalSeconds {
		logger.Error("invalid -p: poll interval out of range", "seconds", *pollSeconds, "min", 1, "max", maxIntervalSeconds)
		os.Exit(1)
	}
	if *reportSeconds <= 0 || *reportSeconds > maxIntervalSeconds {
		logger.Error("invalid -r: report interval out of range", "seconds", *reportSeconds, "min", 1, "max", maxIntervalSeconds)
		os.Exit(1)
	}

	baseURL := "http://" + *addr
	pollInterval := time.Duration(*pollSeconds) * time.Second
	reportInterval := time.Duration(*reportSeconds) * time.Second
	metrics := &agentMetrics{
		gauges:   make(map[string]float64),
		counters: make(map[string]int64),
	}

	go func() {
		for {
			time.Sleep(pollInterval)
			metrics.collect()
		}
	}()

	metrics.runReports(context.Background(), baseURL, reportInterval, logger)
}
