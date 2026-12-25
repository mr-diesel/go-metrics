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
	if err := storage.SetGauge(t.Context(), "Temperature", 12.5); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.AddCounter(t.Context(), "Requests", 5); err != nil {
		t.Fatal(err)
	}

	restored, err := NewFileStorage(filename, 0, true, logger)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := restored.GetGauge(t.Context(), "Temperature"); err != nil || !ok || got != 12.5 {
		t.Errorf("GetGauge(Temperature) = (%g, %t, %v), want (12.5, true, nil)", got, ok, err)
	}
	if got, ok, err := restored.GetCounter(t.Context(), "Requests"); err != nil || !ok || got != 5 {
		t.Errorf("GetCounter(Requests) = (%d, %t, %v), want (5, true, nil)", got, ok, err)
	}

	empty, err := NewFileStorage(filename, 0, false, logger)
	if err != nil {
		t.Fatal(err)
	}
	gauges, counters, err := empty.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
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
			if _, err := storage.AddCounter(t.Context(), "Requests", 1); err != nil {
				t.Errorf("AddCounter: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()

	if got, ok, err := storage.GetCounter(t.Context(), "Requests"); err != nil || !ok || got != updates {
		t.Errorf("GetCounter(Requests) in memory = (%d, %t, %v), want (%d, true, nil)", got, ok, err, updates)
	}
	restored := NewMemStorage()
	if err := restored.Load(filename); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := restored.GetCounter(t.Context(), "Requests"); err != nil || !ok || got != updates {
		t.Errorf("GetCounter(Requests) after load = (%d, %t, %v), want (%d, true, nil)", got, ok, err, updates)
	}
}

func TestMemStorage_SaveAndLoad(t *testing.T) {
	storage := NewMemStorage()
	if err := storage.SetGauge(t.Context(), "Temperature", 12.5); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.AddCounter(t.Context(), "Requests", 3); err != nil {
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
	if got, ok, err := restoredStorage.GetGauge(t.Context(), "Temperature"); err != nil || !ok || got != 12.5 {
		t.Errorf("GetGauge(Temperature) = (%g, %t, %v), want (12.5, true, nil)", got, ok, err)
	}
	if got, ok, err := restoredStorage.GetCounter(t.Context(), "Requests"); err != nil || !ok || got != 3 {
		t.Errorf("GetCounter(Requests) = (%d, %t, %v), want (3, true, nil)", got, ok, err)
	}
}

func TestMemStorage_SaveReplacesFile(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metrics.json")
	storage := NewMemStorage()
	storage.EnableSyncSave(filename)
	if _, err := storage.AddCounter(t.Context(), "Requests", 5); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(filename)
	if err != nil {
		t.Fatal(err)
	}

	if total, err := storage.AddCounter(t.Context(), "Requests", 3); err != nil || total != 8 {
		t.Fatalf("AddCounter = (%d, %v), want (8, nil)", total, err)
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
	if got, ok, err := restoredStorage.GetCounter(t.Context(), "Requests"); err != nil || !ok || got != 8 {
		t.Errorf("GetCounter(Requests) = (%d, %t, %v), want (8, true, nil)", got, ok, err)
	}

	if err := storage.SetGauge(t.Context(), "Temperature", 12.5); err != nil {
		t.Fatal(err)
	}
	if err := restoredStorage.Load(filename); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := restoredStorage.GetGauge(t.Context(), "Temperature"); err != nil || !ok || got != 12.5 {
		t.Errorf("GetGauge(Temperature) = (%g, %t, %v), want (12.5, true, nil)", got, ok, err)
	}
}

func TestMemStorage_RollbackOnSaveError(t *testing.T) {
	storage := NewMemStorage()
	if _, err := storage.AddCounter(t.Context(), "Requests", 5); err != nil {
		t.Fatal(err)
	}
	if err := storage.SetGauge(t.Context(), "Temperature", 12.5); err != nil {
		t.Fatal(err)
	}
	storage.EnableSyncSave(t.TempDir())

	if total, err := storage.AddCounter(t.Context(), "Requests", 3); err == nil || total != 0 {
		t.Fatalf("AddCounter = (%d, %v), want zero and a save error", total, err)
	}
	if got, ok, err := storage.GetCounter(t.Context(), "Requests"); err != nil || !ok || got != 5 {
		t.Errorf("GetCounter(Requests) = (%d, %t, %v), want (5, true, nil)", got, ok, err)
	}
	if err := storage.SetGauge(t.Context(), "Temperature", 20); err == nil {
		t.Fatal("expected SetGauge to return a save error")
	}
	if got, ok, err := storage.GetGauge(t.Context(), "Temperature"); err != nil || !ok || got != 12.5 {
		t.Errorf("GetGauge(Temperature) = (%g, %t, %v), want (12.5, true, nil)", got, ok, err)
	}

	if _, err := storage.AddCounter(t.Context(), "Errors", 1); err == nil {
		t.Fatal("expected AddCounter to return a save error for a new counter")
	}
	if _, ok, err := storage.GetCounter(t.Context(), "Errors"); err != nil || ok {
		t.Errorf("GetCounter(Errors) after failed save: exists = %t, err = %v, want false, nil", ok, err)
	}
	if err := storage.SetGauge(t.Context(), "Pressure", 0); err == nil {
		t.Fatal("expected SetGauge to return a save error for a new gauge")
	}
	if _, ok, err := storage.GetGauge(t.Context(), "Pressure"); err != nil || ok {
		t.Errorf("GetGauge(Pressure) after failed save: exists = %t, err = %v, want false, nil", ok, err)
	}
}
