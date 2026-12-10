package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	models "github.com/mr-diesel/go-metrics/internal/model"
)

var metricsClient = &http.Client{
	Timeout: 3 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func SendMetrics(ctx context.Context, baseURL string, gauges map[string]float64, counters map[string]int64) (map[string]int64, error) {
	gaugesDone := make(chan error)
	go func() {
		gaugesDone <- sendGauges(ctx, baseURL, gauges)
	}()

	sentCounters, counterErr := sendCounters(ctx, baseURL, counters)
	gaugeErr := <-gaugesDone
	return sentCounters, errors.Join(counterErr, gaugeErr)
}

func sendCounters(ctx context.Context, baseURL string, counters map[string]int64) (map[string]int64, error) {
	sentCounters := make(map[string]int64)
	var sendErrors []error
	for name, value := range counters {
		metric := models.Metrics{ID: name, MType: models.Counter, Delta: &value}
		err := SendMetric(ctx, baseURL, metric)
		if err != nil {
			sendErrors = append(sendErrors, fmt.Errorf("send counter %s: %w", name, err))
			if ctx.Err() != nil {
				break
			}
			continue
		}
		sentCounters[name] = value
	}
	return sentCounters, errors.Join(sendErrors...)
}

func sendGauges(ctx context.Context, baseURL string, gauges map[string]float64) error {
	var sendErrors []error
	for name, value := range gauges {
		metric := models.Metrics{ID: name, MType: models.Gauge, Value: &value}
		err := SendMetric(ctx, baseURL, metric)
		if err != nil {
			sendErrors = append(sendErrors, fmt.Errorf("send gauge %s: %w", name, err))
			if ctx.Err() != nil {
				break
			}
		}
	}
	return errors.Join(sendErrors...)
}

func SendMetric(ctx context.Context, baseURL string, metric models.Metrics) error {
	body, err := json.Marshal(metric)
	var b bytes.Buffer
	gzipWriter := gzip.NewWriter(&b)
	if err != nil {
		return err
	}

	_, err = gzipWriter.Write(body)
	if err != nil {
		return err
	}

	err = gzipWriter.Close()

	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/update", &b)
	if err != nil {
		return err
	}

	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Content-Type", "application/json")
	resp, err := metricsClient.Do(req)
	if err != nil {
		return err
	}

	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bad status: %s", resp.Status)
	}

	return nil
}
