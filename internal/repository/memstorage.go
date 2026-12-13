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
}

func (m *MemStorage) SetGauge(name string, value float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	previous, ok := m.gauges[name]
	m.gauges[name] = value
	err := m.saveIfNeededLocked()
	if err != nil {
		if ok {
			m.gauges[name] = previous
		} else {
			delete(m.gauges, name)
		}
	}

	return err
}

func (m *MemStorage) GetGauge(name string) (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.gauges[name]
	return v, ok
}

func (m *MemStorage) AddCounter(name string, value int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	previous, ok := m.counters[name]
	m.counters[name] += value
	err := m.saveIfNeededLocked()
	if err != nil {
		if ok {
			m.counters[name] = previous
		} else {
			delete(m.counters, name)
		}
	}

	return err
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
	m.syncFilePath = filename
}

func NewMemStorage() *MemStorage {
	return &MemStorage{
		gauges:   make(map[string]float64),
		counters: make(map[string]int64),
	}
}
