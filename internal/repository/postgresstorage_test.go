package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/mr-diesel/go-metrics/migrations"
)

func newTestPostgresStorage(t *testing.T) *PostgresStorage {
	t.Helper()

	databaseDSN := os.Getenv("TEST_DATABASE_DSN")
	if databaseDSN == "" {
		t.Skip()
	}
	db, err := sql.Open("pgx", databaseDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	err = migrations.Up(ctx, db)
	cancel()
	if err != nil {
		t.Fatal(err)
	}

	return NewPostgresStorage(db)
}

func TestPostgresStorage_SetGauge(t *testing.T) {
	storage := newTestPostgresStorage(t)
	name := "Temperature_" + rand.Text()
	err := storage.SetGauge(t.Context(), name, 12.5)
	if err != nil {
		t.Fatal(err)
	}
	err = storage.SetGauge(t.Context(), name, 3.5)
	if err != nil {
		t.Fatal(err)
	}

	if value, ok, err := storage.GetGauge(t.Context(), name); err != nil || !ok || value != 3.5 {
		t.Errorf("GetGauge(%s) = (%g, %t, %v), want (3.5, true, nil)", name, value, ok, err)
	}
}

func TestPostgresStorage_AddCounter(t *testing.T) {
	storage := newTestPostgresStorage(t)
	name := "Requests_" + rand.Text()
	if total, err := storage.AddCounter(t.Context(), name, 5); err != nil || total != 5 {
		t.Fatalf("AddCounter = (%d, %v), want (5, nil)", total, err)
	}
	if total, err := storage.AddCounter(t.Context(), name, 3); err != nil || total != 8 {
		t.Fatalf("AddCounter = (%d, %v), want (8, nil)", total, err)
	}

	if value, ok, err := storage.GetCounter(t.Context(), name); err != nil || !ok || value != 8 {
		t.Errorf("GetCounter(%s) = (%d, %t, %v), want (8, true, nil)", name, value, ok, err)
	}
}

func TestPostgresStorage_AddCounterCanceled(t *testing.T) {
	storage := newTestPostgresStorage(t)
	name := "Requests_" + rand.Text()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := storage.AddCounter(ctx, name, 5); !errors.Is(err, context.Canceled) {
		t.Fatalf("AddCounter error = %v, want context.Canceled", err)
	}
	if _, ok, err := storage.GetCounter(t.Context(), name); err != nil || ok {
		t.Errorf("GetCounter after cancellation: exists = %t, err = %v, want false, nil", ok, err)
	}
}

func TestPostgresStorage_Snapshot(t *testing.T) {
	storage := newTestPostgresStorage(t)
	name := "Metric_" + rand.Text()
	err := storage.SetGauge(t.Context(), name, 12.5)
	if err != nil {
		t.Fatal(err)
	}
	_, err = storage.AddCounter(t.Context(), name, 5)
	if err != nil {
		t.Fatal(err)
	}
	gauges, counters, err := storage.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	value := gauges[name]
	if value != 12.5 {
		t.Errorf("gauges[%s] = %g, want 12.5", name, value)
	}
	delta := counters[name]
	if delta != 5 {
		t.Errorf("counters[%s] = %d, want 5", name, delta)
	}
}
