package repository

import (
	"context"
	"database/sql"
	"errors"

	models "github.com/mr-diesel/go-metrics/internal/model"
)

type PostgresStorage struct {
	db *sql.DB
}

func NewPostgresStorage(db *sql.DB) *PostgresStorage {
	return &PostgresStorage{db: db}
}

func (p *PostgresStorage) SetGauge(ctx context.Context, name string, value float64) error {
	query := `
    INSERT INTO metrics (id, type, value)
    VALUES ($1, $2, $3)
    ON CONFLICT (id, type)
    DO UPDATE SET value = EXCLUDED.value
  `
	_, err := p.db.ExecContext(ctx, query, name, models.Gauge, value)

	return err
}

func (p *PostgresStorage) GetGauge(ctx context.Context, name string) (float64, bool, error) {
	query := `
    SELECT value FROM metrics WHERE id = $1 AND type = $2
  `
	var value float64
	err := p.db.QueryRowContext(ctx, query, name, models.Gauge).Scan(&value)

	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}

	return value, true, nil
}

func (p *PostgresStorage) AddCounter(ctx context.Context, name string, value int64) (int64, error) {
	query := `
    INSERT INTO metrics (id, type, delta)
    VALUES ($1, $2, $3)
    ON CONFLICT (id, type)
    DO UPDATE SET delta = metrics.delta + EXCLUDED.delta
    RETURNING delta
  `
	var total int64
	err := p.db.QueryRowContext(ctx, query, name, models.Counter, value).Scan(&total)

	return total, err
}

func (p *PostgresStorage) GetCounter(ctx context.Context, name string) (int64, bool, error) {
	query := `
    SELECT delta FROM metrics WHERE id = $1 AND type = $2
  `
	var delta int64
	err := p.db.QueryRowContext(ctx, query, name, models.Counter).Scan(&delta)

	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}

	return delta, true, nil
}

func (p *PostgresStorage) Snapshot(ctx context.Context) (map[string]float64, map[string]int64, error) {
	gauges := make(map[string]float64)
	counters := make(map[string]int64)

	rows, err := p.db.QueryContext(ctx, "SELECT id, type, delta, value from metrics")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id         string
			metricType string
			delta      sql.NullInt64
			value      sql.NullFloat64
		)
		if err := rows.Scan(&id, &metricType, &delta, &value); err != nil {
			return nil, nil, err
		}
		switch metricType {
		case models.Gauge:
			if value.Valid {
				gauges[id] = value.Float64
			}
		case models.Counter:
			if delta.Valid {
				counters[id] = delta.Int64
			}
		}
	}

	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	return gauges, counters, nil
}
