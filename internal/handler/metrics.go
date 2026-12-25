package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mr-diesel/go-metrics/internal/compress"
	models "github.com/mr-diesel/go-metrics/internal/model"
)

var metricsPage = template.Must(template.New("metrics").Parse(`<!doctype html>
<html lang="ru">
<head><meta charset="utf-8"><title>Metrics</title></head>
<body>
<h1>Metrics</h1>
<ul>
{{range $name, $value := .Gauges}}<li>{{$name}} = {{$value}}</li>{{end}}
{{range $name, $value := .Counters}}<li>{{$name}} = {{$value}}</li>{{end}}
</ul>
</body>
</html>`))

var errInvalidMetric = errors.New("invalid metric")

type Storage interface {
	SetGauge(ctx context.Context, name string, value float64) error
	GetGauge(ctx context.Context, name string) (float64, bool, error)
	AddCounter(ctx context.Context, name string, value int64) (int64, error)
	GetCounter(ctx context.Context, name string) (int64, bool, error)
	Snapshot(ctx context.Context) (map[string]float64, map[string]int64, error)
}

type Pinger interface {
	PingContext(ctx context.Context) error
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gzipWriter io.WriteCloser
}

func (g *gzipResponseWriter) WriteHeader(statusCode int) {
	if !shouldCompress(g.Header().Get("Content-Type")) {
		g.ResponseWriter.WriteHeader(statusCode)

		return
	}
	g.initGzipWriter()
	g.ResponseWriter.WriteHeader(statusCode)
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !shouldCompress(g.Header().Get("Content-Type")) {
		return g.ResponseWriter.Write(p)
	}
	g.initGzipWriter()

	return g.gzipWriter.Write(p)
}

func shouldCompress(contentType string) bool {
	name, _, _ := strings.Cut(contentType, ";")

	return name == "application/json" || name == "text/html"
}

func (g *gzipResponseWriter) initGzipWriter() {
	if g.gzipWriter == nil {
		g.gzipWriter = compress.NewCompressWriter(g.ResponseWriter)

		g.Header().Del("Content-Length")
		g.Header().Set("Content-Encoding", "gzip")
	}
}

func NewHandler(storage Storage, pinger Pinger, logger *slog.Logger) http.Handler {
	router := chi.NewRouter()
	router.Use(WithRequestLogging(logger))
	router.Use(routeByEscapedPath)
	router.Use(decompressRequest)
	router.Use(compressResponse)

	update := newUpdateHandler(storage, logger)
	router.Post("/update/{type}/{name}/{value}", update)
	router.Post("/update/{type}/{name}/", update)

	updateJSON := newUpdateJSONHandler(storage, logger)
	router.Post("/update", updateJSON)
	router.Post("/update/", updateJSON)

	valueJSON := newValueJSONHandler(storage)
	router.Post("/value", valueJSON)
	router.Post("/value/", valueJSON)

	router.Get("/value/{type}/{name}", newValueHandler(storage))
	router.Get("/", newListMetricsHandler(storage))

	router.Get("/ping", newPingHandler(pinger))

	return router
}

func writeStorageError(w http.ResponseWriter, name string, err error, logger *slog.Logger) {
	logger.Error("Failed to save metric", "metric", name, "error", err)
	w.WriteHeader(http.StatusInternalServerError)
}

func newUpdateHandler(storage Storage, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		metricType := decodedPathParam(r, "type")
		name := decodedPathParam(r, "name")
		rawValue := decodedPathParam(r, "value")

		if name == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		err := updateMetric(r.Context(), storage, metricType, name, rawValue)
		if err != nil {
			if errors.Is(err, errInvalidMetric) {
				w.WriteHeader(http.StatusBadRequest)
			} else {
				writeStorageError(w, name, err, logger)
			}
			return
		}

		w.WriteHeader(http.StatusOK)
	}
}

func newValueHandler(storage Storage) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		metricType := decodedPathParam(r, "type")
		name := decodedPathParam(r, "name")
		switch metricType {
		case models.Counter:
			value, ok, err := storage.GetCounter(r.Context(), name)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}

			io.WriteString(w, strconv.FormatInt(value, 10))
		case models.Gauge:
			value, ok, err := storage.GetGauge(r.Context(), name)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			io.WriteString(w, strconv.FormatFloat(value, 'g', -1, 64))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func newListMetricsHandler(storage Storage) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var data struct {
			Gauges   map[string]float64
			Counters map[string]int64
		}
		var err error

		data.Gauges, data.Counters, err = storage.Snapshot(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var page bytes.Buffer
		if err := metricsPage.Execute(&page, data); err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page.Bytes())
	}
}

func newPingHandler(pinger Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()

		if pinger == nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		err := pinger.PingContext(ctx)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusOK)
	}
}

func decodeMetric(body io.Reader, metric *models.Metrics) error {
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(metric); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("unexpected data after metric")
	}
	return nil
}

func newUpdateJSONHandler(storage Storage, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var metric models.Metrics

		if err := decodeMetric(r.Body, &metric); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		if metric.ID == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		switch metric.MType {
		case models.Gauge:
			if metric.Value == nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if err := storage.SetGauge(r.Context(), metric.ID, *metric.Value); err != nil {
				writeStorageError(w, metric.ID, err, logger)
				return
			}

		case models.Counter:
			if metric.Delta == nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			value, err := storage.AddCounter(r.Context(), metric.ID, *metric.Delta)
			if err != nil {
				writeStorageError(w, metric.ID, err, logger)
				return
			}
			metric.Delta = &value

		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		body, err := json.Marshal(metric)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}
}

func newValueJSONHandler(storage Storage) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var metric models.Metrics

		if err := decodeMetric(r.Body, &metric); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		if metric.ID == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		switch metric.MType {
		case models.Gauge:
			value, ok, err := storage.GetGauge(r.Context(), metric.ID)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			metric.Value = &value

		case models.Counter:
			value, ok, err := storage.GetCounter(r.Context(), metric.ID)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			metric.Delta = &value

		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		body, err := json.Marshal(metric)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}
}

func routeByEscapedPath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chi.RouteContext(r.Context()).RoutePath = r.URL.EscapedPath()
		next.ServeHTTP(w, r)
	})
}

func decompressRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
			reader, err := compress.NewDecompressReader(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			defer reader.Close()
			r.Body = reader
		}

		next.ServeHTTP(w, r)
	})
}

func compressResponse(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if acceptsGzip(r.Header.Get("Accept-Encoding")) {
			rw := &gzipResponseWriter{ResponseWriter: w}
			next.ServeHTTP(rw, r)
			if rw.gzipWriter != nil {
				rw.gzipWriter.Close()
			}

			return
		}

		next.ServeHTTP(w, r)
	})
}

func acceptsGzip(headerValue string) bool {
	encodings := strings.Split(headerValue, ",")

	for _, encoding := range encodings {
		name, param, hasParam := strings.Cut(encoding, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		if !hasParam {
			return true
		}
		nameParam, valueParam, _ := strings.Cut(strings.TrimSpace(param), "=")
		if !strings.EqualFold(nameParam, "q") {
			return true
		}
		q, err := strconv.ParseFloat(strings.TrimSpace(valueParam), 64)
		if err == nil && q > 0 && q <= 1 {
			return true
		}
	}

	return false
}

func decodedPathParam(r *http.Request, key string) string {
	// chi matched a whole segment of URL.EscapedPath, so its escaping is valid.
	value, _ := url.PathUnescape(chi.URLParam(r, key))
	return value
}

func updateMetric(ctx context.Context, storage Storage, metricType, name, rawValue string) error {
	switch metricType {
	case models.Gauge:
		value, err := strconv.ParseFloat(rawValue, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return errInvalidMetric
		}
		return storage.SetGauge(ctx, name, value)
	case models.Counter:
		value, err := strconv.ParseInt(rawValue, 10, 64)
		if err != nil {
			return errInvalidMetric
		}
		_, err = storage.AddCounter(ctx, name, value)
		return err
	default:
		return errInvalidMetric
	}
}
