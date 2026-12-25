package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	models "github.com/mr-diesel/go-metrics/internal/model"
)

func NewFileStorage(fileStoragePath string, storeInterval time.Duration, restore bool, logger *slog.Logger) (*MemStorage, error) {
	storage := NewMemStorage()
	if restore {
		err := storage.Load(fileStoragePath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}

	if storeInterval > 0 {
		ticker := time.NewTicker(storeInterval)
		go func() {
			for range ticker.C {
				err := storage.Save(fileStoragePath)
				if err != nil {
					logger.Error("Failed to save metrics", "error", err)
				}
			}
		}()
	} else {
		storage.EnableSyncSave(fileStoragePath)
	}

	return storage, nil
}

func (m *MemStorage) Save(filename string) error {
	gauges, counters, err := m.Snapshot(context.Background())
	if err != nil {
		return err
	}
	return saveSnapshot(filename, gauges, counters)
}

func saveSnapshot(filename string, gauges map[string]float64, counters map[string]int64) error {
	metrics := make([]models.Metrics, 0, len(gauges)+len(counters))
	for name, value := range gauges {
		metric := models.Metrics{ID: name, MType: models.Gauge, Value: &value}
		metrics = append(metrics, metric)
	}
	for name, value := range counters {
		metric := models.Metrics{ID: name, MType: models.Counter, Delta: &value}
		metrics = append(metrics, metric)
	}
	data, err := json.MarshalIndent(metrics, "", "   ")
	if err != nil {
		return err
	}
	return writeFileAtomically(filename, data)
}

func writeFileAtomically(filename string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(filename), ".metrics-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())

	_, err = temp.Write(data)
	if err == nil {
		err = temp.Sync()
	}
	closeErr := temp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp.Name(), filename)
}

func (m *MemStorage) Load(filename string) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return err
	}
	if err := m.restoreSnapshot(data); err != nil {
		return fmt.Errorf("restore metrics from %q: %w", filename, err)
	}
	return nil
}

func (m *MemStorage) restoreSnapshot(data []byte) error {
	var metrics []models.Metrics
	if err := json.Unmarshal(data, &metrics); err != nil {
		return err
	}
	storage := NewMemStorage()
	ctx := context.Background()
	for _, metric := range metrics {
		switch metric.MType {
		case models.Gauge:
			if metric.Value == nil {
				return fmt.Errorf("missing value for gauge %s", metric.ID)
			}
			if err := storage.SetGauge(ctx, metric.ID, *metric.Value); err != nil {
				return err
			}
		case models.Counter:
			if metric.Delta == nil {
				return fmt.Errorf("missing delta for counter %s", metric.ID)
			}
			if _, err := storage.AddCounter(ctx, metric.ID, *metric.Delta); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown metric type %s", metric.MType)
		}
	}

	m.mu.Lock()
	m.gauges = storage.gauges
	m.counters = storage.counters
	m.mu.Unlock()

	return nil
}
