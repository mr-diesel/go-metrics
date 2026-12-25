-- +goose Up
CREATE TYPE metric_type AS ENUM ('gauge', 'counter');
CREATE TABLE metrics (
    id TEXT,
    type metric_type,
    delta BIGINT,
    value DOUBLE PRECISION,
    PRIMARY KEY (id, type)
);

-- +goose Down
DROP TABLE IF EXISTS metrics;
DROP TYPE metric_type;
