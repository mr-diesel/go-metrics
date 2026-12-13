package main

import (
	"errors"
	"flag"
	"log"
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
		log.Fatal(err)
	}
	err = config.ApplyEnvToFlag("STORE_INTERVAL", "i")
	if err != nil {
		log.Fatal(err)
	}
	err = config.ApplyEnvToFlag("FILE_STORAGE_PATH", "f")
	if err != nil {
		log.Fatal(err)
	}
	err = config.ApplyEnvToFlag("RESTORE", "r")
	if err != nil {
		log.Fatal(err)
	}

	const maxIntervalSeconds = math.MaxInt64 / int64(time.Second)
	if *storeSeconds < 0 || *storeSeconds > maxIntervalSeconds {
		log.Fatalf("invalid -i: %d", *storeSeconds)
	}
	if *fileStoragePath == "" {
		log.Fatal("file storage path (-f or FILE_STORAGE_PATH) cannot be empty")
	}

	storage := repository.NewMemStorage()

	if *restore {
		err := storage.Load(*fileStoragePath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Fatal(err)
		}
	}

	if *storeSeconds > 0 {
		ticker := time.NewTicker(time.Duration(*storeSeconds) * time.Second)
		go func() {
			for range ticker.C {
				err := storage.Save(*fileStoragePath)
				if err != nil {
					logger.Error("Failed to save metrics", "error", err)
				}
			}
		}()
	} else {
		storage.EnableSyncSave(*fileStoragePath)
	}

	metricsHandler := handler.NewHandler(storage)

	logger.Info("Starting server", "addr", *addr)

	err = http.ListenAndServe(*addr, handler.WithRequestLogging(metricsHandler, logger))
	if err != nil {
		log.Fatal(err)
	}
}
