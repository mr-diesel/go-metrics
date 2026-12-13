package repository

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	models "github.com/mr-diesel/go-metrics/internal/model"
)

func (m *MemStorage) Save(filename string) error {
	gauges, counters := m.Snapshot()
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
	for _, metric := range metrics {
		switch metric.MType {
		case models.Gauge:
			if metric.Value == nil {
				return fmt.Errorf("missing value for gauge %s", metric.ID)
			}
			if err := storage.SetGauge(metric.ID, *metric.Value); err != nil {
				return err
			}
		case models.Counter:
			if metric.Delta == nil {
				return fmt.Errorf("missing delta for counter %s", metric.ID)
			}
			if err := storage.AddCounter(metric.ID, *metric.Delta); err != nil {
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

func (m *MemStorage) saveIfNeededLocked() error {
	if m.syncFilePath == "" {
		return nil
	}
	return saveSnapshot(m.syncFilePath, m.gauges, m.counters)
}
