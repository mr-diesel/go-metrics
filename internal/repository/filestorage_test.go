package repository

import (
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestNewFileStorage_Restore(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.json")
	logger := slog.New(slog.DiscardHandler)
	storage, err := NewFileStorage(filename, 0, true, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.SetGauge("Temperature", 12.5); err != nil {
		t.Fatal(err)
	}
	if err := storage.AddCounter("Requests", 5); err != nil {
		t.Fatal(err)
	}

	restored, err := NewFileStorage(filename, 0, true, logger)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := restored.GetGauge("Temperature"); !ok || got != 12.5 {
		t.Errorf("Temperature = %g, exists = %t, want 12.5, true", got, ok)
	}
	if got, ok := restored.GetCounter("Requests"); !ok || got != 5 {
		t.Errorf("Requests = %d, exists = %t, want 5, true", got, ok)
	}

	empty, err := NewFileStorage(filename, 0, false, logger)
	if err != nil {
		t.Fatal(err)
	}
	gauges, counters := empty.Snapshot()
	if len(gauges) != 0 || len(counters) != 0 {
		t.Errorf("restore=false: got gauges %v and counters %v, want empty storage", gauges, counters)
	}
}

func TestMemStorage_ConcurrentAddCounter(t *testing.T) {
	const updates = 20
	filename := filepath.Join(t.TempDir(), "metrics.json")
	storage := NewMemStorage()
	storage.EnableSyncSave(filename)

	start := make(chan struct{})
	var wg sync.WaitGroup
	for range updates {
		wg.Go(func() {
			<-start
			if err := storage.AddCounter("Requests", 1); err != nil {
				t.Errorf("AddCounter: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()

	if got, ok := storage.GetCounter("Requests"); !ok || got != updates {
		t.Errorf("Requests in memory = %d, exists = %t, want %d, true", got, ok, updates)
	}
	restored := NewMemStorage()
	if err := restored.Load(filename); err != nil {
		t.Fatal(err)
	}
	if got, ok := restored.GetCounter("Requests"); !ok || got != updates {
		t.Errorf("Requests after load = %d, exists = %t, want %d, true", got, ok, updates)
	}
}

func TestMemStorage_SaveAndLoad(t *testing.T) {
	storage := NewMemStorage()
	if err := storage.SetGauge("Temperature", 12.5); err != nil {
		t.Fatal(err)
	}
	if err := storage.AddCounter("Requests", 3); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "metrics.json")
	if err := storage.Save(filename); err != nil {
		t.Fatal(err)
	}

	restoredStorage := NewMemStorage()
	if err := restoredStorage.Load(filename); err != nil {
		t.Fatal(err)
	}
	if got, ok := restoredStorage.GetGauge("Temperature"); !ok || got != 12.5 {
		t.Errorf("Temperature = %g, exists = %t, want 12.5, true", got, ok)
	}
	if got, ok := restoredStorage.GetCounter("Requests"); !ok || got != 3 {
		t.Errorf("Requests = %d, want %d", got, 3)
	}
}

func TestMemStorage_SaveReplacesFile(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.json")
	storage := NewMemStorage()
	storage.EnableSyncSave(filename)
	if err := storage.AddCounter("Requests", 5); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(filename)
	if err != nil {
		t.Fatal(err)
	}

	if err := storage.AddCounter("Requests", 3); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(filename)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(before, after) {
		t.Error("previous snapshot was overwritten in place")
	}

	restoredStorage := NewMemStorage()
	if err := restoredStorage.Load(filename); err != nil {
		t.Fatal(err)
	}
	if got, ok := restoredStorage.GetCounter("Requests"); !ok || got != 8 {
		t.Errorf("Requests = %d, exists = %t, want 8, true", got, ok)
	}

	if err := storage.SetGauge("Temperature", 12.5); err != nil {
		t.Fatal(err)
	}
	if err := restoredStorage.Load(filename); err != nil {
		t.Fatal(err)
	}
	if got, ok := restoredStorage.GetGauge("Temperature"); !ok || got != 12.5 {
		t.Errorf("Temperature = %g, exists = %t, want 12.5, true", got, ok)
	}
}

func TestMemStorage_RollbackOnSaveError(t *testing.T) {
	storage := NewMemStorage()
	if err := storage.AddCounter("Requests", 5); err != nil {
		t.Fatal(err)
	}
	if err := storage.SetGauge("Temperature", 12.5); err != nil {
		t.Fatal(err)
	}
	storage.EnableSyncSave(t.TempDir())

	if err := storage.AddCounter("Requests", 3); err == nil {
		t.Fatal("expected AddCounter to return a save error")
	}
	if got, ok := storage.GetCounter("Requests"); !ok || got != 5 {
		t.Errorf("Requests = %d, exists = %t, want 5, true", got, ok)
	}
	if err := storage.SetGauge("Temperature", 20); err == nil {
		t.Fatal("expected SetGauge to return a save error")
	}
	if got, ok := storage.GetGauge("Temperature"); !ok || got != 12.5 {
		t.Errorf("Temperature = %g, exists = %t, want 12.5, true", got, ok)
	}

	if err := storage.AddCounter("Errors", 1); err == nil {
		t.Fatal("expected AddCounter to return a save error for a new counter")
	}
	if _, ok := storage.GetCounter("Errors"); ok {
		t.Error("new counter still exists after failed save")
	}
	if err := storage.SetGauge("Pressure", 0); err == nil {
		t.Fatal("expected SetGauge to return a save error for a new gauge")
	}
	if _, ok := storage.GetGauge("Pressure"); ok {
		t.Error("new gauge still exists after failed save")
	}
}
