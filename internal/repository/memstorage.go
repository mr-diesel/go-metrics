package repository

import (
	"context"
	"maps"
	"sync"
)

type MemStorage struct {
	gauges       map[string]float64
	counters     map[string]int64
	mu           sync.Mutex
	syncFilePath string
	writeMu      sync.Mutex
}

func (m *MemStorage) SetGauge(ctx context.Context, name string, value float64) error {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()

	m.mu.Lock()
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		return err
	}
	if m.syncFilePath == "" {
		m.gauges[name] = value
		m.mu.Unlock()
		return nil
	}

	path := m.syncFilePath
	gauges := maps.Clone(m.gauges)
	counters := maps.Clone(m.counters)
	m.mu.Unlock()
	gauges[name] = value
	err := saveSnapshot(path, gauges, counters)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.gauges = gauges
	m.mu.Unlock()

	return nil
}

func (m *MemStorage) GetGauge(ctx context.Context, name string) (float64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	v, ok := m.gauges[name]
	return v, ok, nil
}

func (m *MemStorage) AddCounter(ctx context.Context, name string, value int64) (int64, error) {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()

	m.mu.Lock()
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		return 0, err
	}
	total := m.counters[name] + value
	if m.syncFilePath == "" {
		m.counters[name] = total
		m.mu.Unlock()
		return total, nil
	}

	path := m.syncFilePath
	gauges := maps.Clone(m.gauges)
	counters := maps.Clone(m.counters)
	m.mu.Unlock()
	counters[name] = total
	err := saveSnapshot(path, gauges, counters)
	if err != nil {
		return 0, err
	}
	m.mu.Lock()
	m.counters = counters
	m.mu.Unlock()

	return total, nil
}

func (m *MemStorage) GetCounter(ctx context.Context, name string) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	v, ok := m.counters[name]
	return v, ok, nil
}

func (m *MemStorage) Snapshot(ctx context.Context) (map[string]float64, map[string]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return maps.Clone(m.gauges), maps.Clone(m.counters), nil
}

func (m *MemStorage) EnableSyncSave(filename string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncFilePath = filename
}

func NewMemStorage() *MemStorage {
	return &MemStorage{
		gauges:   make(map[string]float64),
		counters: make(map[string]int64),
	}
}
