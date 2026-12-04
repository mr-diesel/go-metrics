package handler

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

func WithRequestLogging(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		response := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(response, r)

		logger.Info("HTTP request",
			"method", r.Method,
			"uri", r.RequestURI,
			"duration", time.Since(start),
			"status", response.Status(),
			"size", response.BytesWritten(),
		)
	})
}
