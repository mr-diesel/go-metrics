package main

import (
	"flag"
	"log/slog"
	"math"
	"net/http"
	"os"
	"time"

	"github.com/mr-diesel/go-metrics/internal/config"
	"github.com/mr-diesel/go-metrics/internal/handler"
	"github.com/mr-diesel/go-metrics/internal/repository"
)

func main() {
	logger := slog.Default()

	addr := flag.String("a", "localhost:8080", "HTTP server address")
	storeSeconds := flag.Int64("i", 300, "store interval in seconds")
	fileStoragePath := flag.String("f", "metrics.json", "file storage path")
	restore := flag.Bool("r", true, "restore metrics on startup")
	flag.Parse()

	err := config.ApplyEnvToFlag("ADDRESS", "a")
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
	err = config.ApplyEnvToFlag("STORE_INTERVAL", "i")
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
	err = config.ApplyEnvToFlag("FILE_STORAGE_PATH", "f")
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
	err = config.ApplyEnvToFlag("RESTORE", "r")
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}

	const maxIntervalSeconds = math.MaxInt64 / int64(time.Second)
	if *storeSeconds < 0 || *storeSeconds > maxIntervalSeconds {
		logger.Error("invalid -i: store interval out of range", "seconds", *storeSeconds, "min", 0, "max", maxIntervalSeconds)
		os.Exit(1)
	}
	if *fileStoragePath == "" {
		logger.Error("file storage path (-f or FILE_STORAGE_PATH) cannot be empty")
		os.Exit(1)
	}

	storage, err := repository.NewFileStorage(*fileStoragePath, time.Duration(*storeSeconds)*time.Second, *restore, logger)
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}

	metricsHandler := handler.NewHandler(storage, logger)

	logger.Info("Starting server", "addr", *addr)

	err = http.ListenAndServe(*addr, metricsHandler)
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
}
