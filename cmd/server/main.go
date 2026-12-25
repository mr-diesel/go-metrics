package main

import (
	"context"
	"database/sql"
	"flag"
	"log/slog"
	"math"
	"net/http"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/mr-diesel/go-metrics/internal/config"
	"github.com/mr-diesel/go-metrics/internal/handler"
	"github.com/mr-diesel/go-metrics/internal/repository"
	"github.com/mr-diesel/go-metrics/migrations"
)

func main() {
	os.Exit(run())
}

func run() int {
	logger := slog.Default()

	addr := flag.String("a", "localhost:8080", "HTTP server address")
	storeSeconds := flag.Int64("i", 300, "store interval in seconds")
	fileStoragePath := flag.String("f", "", "file storage path")
	restore := flag.Bool("r", true, "restore metrics on startup")
	databaseDSN := flag.String("d", "", "database connection string")
	flag.Parse()

	err := config.ApplyEnvToFlag("ADDRESS", "a")
	if err != nil {
		logger.Error(err.Error())
		return 1
	}
	err = config.ApplyEnvToFlag("STORE_INTERVAL", "i")
	if err != nil {
		logger.Error(err.Error())
		return 1
	}
	err = config.ApplyEnvToFlag("FILE_STORAGE_PATH", "f")
	if err != nil {
		logger.Error(err.Error())
		return 1
	}
	err = config.ApplyEnvToFlag("RESTORE", "r")
	if err != nil {
		logger.Error(err.Error())
		return 1
	}
	err = config.ApplyEnvToFlag("DATABASE_DSN", "d")
	if err != nil {
		logger.Error(err.Error())
		return 1
	}

	const maxIntervalSeconds = math.MaxInt64 / int64(time.Second)
	if *storeSeconds < 0 || *storeSeconds > maxIntervalSeconds {
		logger.Error("invalid -i: store interval out of range", "seconds", *storeSeconds, "min", 0, "max", maxIntervalSeconds)
		return 1
	}

	var (
		pinger  handler.Pinger
		storage handler.Storage
	)
	if *databaseDSN != "" {
		db, err := sql.Open("pgx", *databaseDSN)
		if err != nil {
			logger.Error("Failed to initialize database", "error", err)
			return 1
		}
		defer db.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err = migrations.Up(ctx, db)
		cancel()
		if err != nil {
			logger.Error("Failed to apply migrations", "error", err)
			return 1
		}

		pinger = db
		storage = repository.NewPostgresStorage(db)
	} else if *fileStoragePath != "" {
		storage, err = repository.NewFileStorage(*fileStoragePath, time.Duration(*storeSeconds)*time.Second, *restore, logger)
		if err != nil {
			logger.Error(err.Error())
			return 1
		}
	} else {
		storage = repository.NewMemStorage()
	}

	metricsHandler := handler.NewHandler(storage, pinger, logger)

	logger.Info("Starting server", "addr", *addr)

	err = http.ListenAndServe(*addr, metricsHandler)
	logger.Error(err.Error())
	return 1
}
