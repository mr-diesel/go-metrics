package repository

import (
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

func (m *MemStorage) SetGauge(name string, value float64) error {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()

	m.mu.Lock()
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

func (m *MemStorage) GetGauge(name string) (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.gauges[name]
	return v, ok
}

func (m *MemStorage) AddCounter(name string, value int64) error {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()

	m.mu.Lock()
	if m.syncFilePath == "" {
		m.counters[name] += value
		m.mu.Unlock()
		return nil
	}

	path := m.syncFilePath
	gauges := maps.Clone(m.gauges)
	counters := maps.Clone(m.counters)
	m.mu.Unlock()
	counters[name] += value
	err := saveSnapshot(path, gauges, counters)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.counters = counters
	m.mu.Unlock()

	return nil
}

func (m *MemStorage) GetCounter(name string) (int64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.counters[name]
	return v, ok
}

func (m *MemStorage) Snapshot() (map[string]float64, map[string]int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.gauges), maps.Clone(m.counters)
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
