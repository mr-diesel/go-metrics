package main

import (
	"flag"
	"log"
	"log/slog"
	"net/http"

	"github.com/mr-diesel/go-metrics/internal/config"
	"github.com/mr-diesel/go-metrics/internal/handler"
	"github.com/mr-diesel/go-metrics/internal/repository"
)

func main() {
	logger := slog.Default()

	addr := flag.String("a", "localhost:8080", "HTTP server address")
	flag.Parse()

	err := config.ApplyEnvToFlag("ADDRESS", "a")
	if err != nil {
		log.Fatal(err)
	}

	storage := repository.NewMemStorage()
	metricsHandler := handler.NewHandler(storage)

	logger.Info("Starting server", "addr", *addr)

	err = http.ListenAndServe(*addr, handler.WithRequestLogging(metricsHandler, logger))
	if err != nil {
		log.Fatal(err)
	}
}
