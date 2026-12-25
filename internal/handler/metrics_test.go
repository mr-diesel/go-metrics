package handler

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	models "github.com/mr-diesel/go-metrics/internal/model"
	"github.com/mr-diesel/go-metrics/internal/repository"
	"go.uber.org/mock/gomock"
)

var testLogger = slog.New(slog.DiscardHandler)

type storageSpy struct {
	gaugeName    string
	gaugeValue   float64
	counterName  string
	counterValue int64
	counterReads int
	writeErr     error
}

func (s *storageSpy) SetGauge(_ context.Context, name string, value float64) error {
	s.gaugeName = name
	s.gaugeValue = value
	return s.writeErr
}

func (s *storageSpy) GetGauge(_ context.Context, name string) (float64, bool, error) {
	if s.gaugeName == name {
		return s.gaugeValue, true, nil
	}

	return 0, false, nil
}

func (s *storageSpy) AddCounter(_ context.Context, name string, value int64) (int64, error) {
	if s.writeErr != nil {
		return 0, s.writeErr
	}
	s.counterName = name
	s.counterValue += value
	return s.counterValue, nil
}

func (s *storageSpy) GetCounter(_ context.Context, name string) (int64, bool, error) {
	s.counterReads++
	if s.counterName == name {
		return s.counterValue, true, nil
	}

	return 0, false, nil
}

func (s *storageSpy) Snapshot(_ context.Context) (map[string]float64, map[string]int64, error) {
	gauges := make(map[string]float64)
	counters := make(map[string]int64)
	if s.gaugeName != "" {
		gauges[s.gaugeName] = s.gaugeValue
	}
	if s.counterName != "" {
		counters[s.counterName] = s.counterValue
	}
	return gauges, counters, nil
}

func TestNewHandler_UpdateMetric(t *testing.T) {
	tests := []struct {
		name        string
		method      string
		path        string
		wantStatus  int
		wantStorage storageSpy
	}{
		{"get on update route", http.MethodGet, "/update/gauge/Temperature/12.5", http.StatusMethodNotAllowed, storageSpy{}},
		{"unknown route", http.MethodGet, "/create/gauge/Temperature/12.5", http.StatusNotFound, storageSpy{}},
		{"non-numeric counter value", http.MethodPost, "/update/counter/PollCount/abc", http.StatusBadRequest, storageSpy{}},
		{"empty counter value", http.MethodPost, "/update/counter/Requests/", http.StatusBadRequest, storageSpy{}},
		{"missing metric name", http.MethodPost, "/update/counter//5", http.StatusNotFound, storageSpy{}},
		{"missing value after encoded name", http.MethodPost, "/update/counter/jobs%2F5", http.StatusNotFound, storageSpy{}},
		{"valid gauge", http.MethodPost, "/update/gauge/Temperature/12.5", http.StatusOK, storageSpy{gaugeName: "Temperature", gaugeValue: 12.5}},
		{"encoded gauge name", http.MethodPost, "/update/gauge/room%2Ftemp/1.5", http.StatusOK, storageSpy{gaugeName: "room/temp", gaugeValue: 1.5}},
		{"valid counter", http.MethodPost, "/update/counter/Requests/5", http.StatusOK, storageSpy{counterName: "Requests", counterValue: 5}},
		{"non-numeric gauge value", http.MethodPost, "/update/gauge/Temperature/abc", http.StatusBadRequest, storageSpy{}},
		{"unknown metric type", http.MethodPost, "/update/histogram/Temperature/12.5", http.StatusBadRequest, storageSpy{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spy := &storageSpy{}
			h := NewHandler(spy, nil, testLogger)
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Header.Set("Content-Type", "text/plain")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if got := rec.Code; got != tt.wantStatus {
				t.Errorf("status = %d, want %d", got, tt.wantStatus)
			}
			if tt.wantStatus == http.StatusMethodNotAllowed {
				resp := rec.Result()
				defer resp.Body.Close()

				if got := resp.Header.Get("Allow"); got != http.MethodPost {
					t.Errorf("Allow = %q, want %q", got, http.MethodPost)
				}
			}
			if got := *spy; got != tt.wantStorage {
				t.Errorf("storage = %+v, want %+v", got, tt.wantStorage)
			}
		})
	}
}

func TestNewHandler_StorageError(t *testing.T) {
	tests := []struct {
		name, path, contentType, body string
	}{
		{"gauge in URL", "/update/gauge/Temperature/12.5", "text/plain", ""},
		{"counter in URL", "/update/counter/Requests/5", "text/plain", ""},
		{"gauge in JSON", "/update", "application/json", `{"id":"Temperature","type":"gauge","value":12.5}`},
		{"counter in JSON", "/update", "application/json", `{"id":"Requests","type":"counter","delta":5}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spy := &storageSpy{writeErr: errors.New("failed to write snapshot")}
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", tt.contentType)
			rec := httptest.NewRecorder()
			NewHandler(spy, nil, testLogger).ServeHTTP(rec, req)

			if rec.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500", rec.Code)
			}
		})
	}
}

func TestNewHandler_UpdateCounterWithoutRead(t *testing.T) {
	spy := &storageSpy{counterName: "Requests", counterValue: 5}
	req := httptest.NewRequest(http.MethodPost, "/update", strings.NewReader(`{"id":"Requests","type":"counter","delta":3}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewHandler(spy, nil, testLogger).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || spy.counterReads != 0 {
		t.Fatalf("status = %d, GetCounter calls = %d, want 200 and 0", rec.Code, spy.counterReads)
	}
	var metric models.Metrics
	if err := json.Unmarshal(rec.Body.Bytes(), &metric); err != nil {
		t.Fatal(err)
	}
	if metric.Delta == nil || *metric.Delta != 8 {
		t.Errorf("expected total 8, got %s", rec.Body.String())
	}
}

func TestNewHandler_CanceledCounterUpdate(t *testing.T) {
	storage := repository.NewMemStorage()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	body := strings.NewReader(`{"id":"PollCount","type":"counter","delta":5}`)
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/update", body)
	req.Header.Set("Content-Type", "application/json")
	NewHandler(storage, nil, testLogger).ServeHTTP(httptest.NewRecorder(), req)

	if _, ok, err := storage.GetCounter(t.Context(), "PollCount"); err != nil || ok {
		t.Errorf("GetCounter after cancellation: exists = %t, err = %v, want false, nil", ok, err)
	}
}

func TestNewHandler_JSONRoutes(t *testing.T) {
	for _, tt := range []struct{ updatePath, valuePath string }{
		{"/update", "/value/"},
		{"/update/", "/value"},
	} {
		t.Run(tt.updatePath+" then "+tt.valuePath, func(t *testing.T) {
			h := NewHandler(repository.NewMemStorage(), nil, testLogger)
			post := func(path, body string) *httptest.ResponseRecorder {
				t.Helper()
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("POST %s: status = %d, want 200", path, rec.Code)
				}
				if got := rec.Header().Get("Content-Type"); got != "application/json" {
					t.Errorf("POST %s: Content-Type = %q, want application/json", path, got)
				}
				return rec
			}

			post(tt.updatePath, `{"id":"Requests","type":"counter","delta":5}`)
			rec := post(tt.valuePath, `{"id":"Requests","type":"counter"}`)
			var metric models.Metrics
			if err := json.Unmarshal(rec.Body.Bytes(), &metric); err != nil {
				t.Fatal(err)
			}
			if metric.ID != "Requests" || metric.MType != models.Counter || metric.Delta == nil || *metric.Delta != 5 {
				t.Errorf("unexpected counter response: %s", rec.Body.String())
			}

			rec = post(tt.updatePath, `{"id":"Requests","type":"counter","delta":5}`)
			metric = models.Metrics{}
			if err := json.Unmarshal(rec.Body.Bytes(), &metric); err != nil {
				t.Fatal(err)
			}
			if metric.ID != "Requests" || metric.MType != models.Counter || metric.Delta == nil || *metric.Delta != 10 {
				t.Errorf("unexpected counter response: %s", rec.Body.String())
			}
		})
	}
}

func TestNewHandler_Gzip(t *testing.T) {
	const payload = `{"id":"Temperature","type":"gauge","value":12.5}`
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := io.WriteString(writer, payload); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(NewHandler(repository.NewMemStorage(), nil, testLogger))
	defer server.Close()
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	defer client.CloseIdleConnections()

	tests := []struct {
		name, contentEncoding, acceptEncoding, wantEncoding string
		body                                                []byte
	}{
		{"plain request, gzip response", "", "gzip", "gzip", []byte(payload)},
		{"gzip request, plain response", "GZIP", "identity", "", compressed.Bytes()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, server.URL+"/update", bytes.NewReader(tt.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept-Encoding", tt.acceptEncoding)
			if tt.contentEncoding != "" {
				req.Header.Set("Content-Encoding", tt.contentEncoding)
			}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if got := resp.Header.Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
			if got := resp.Header.Get("Content-Encoding"); got != tt.wantEncoding {
				t.Fatalf("Content-Encoding = %q, want %q", got, tt.wantEncoding)
			}
			var body io.Reader = resp.Body
			if tt.wantEncoding == "gzip" {
				reader, err := gzip.NewReader(resp.Body)
				if err != nil {
					t.Fatal(err)
				}
				defer reader.Close()
				body = reader
			}
			data, err := io.ReadAll(body)
			if err != nil {
				t.Fatal(err)
			}
			var metric models.Metrics
			if err := json.Unmarshal(data, &metric); err != nil {
				t.Fatal(err)
			}
			if metric.ID != "Temperature" || metric.MType != models.Gauge || metric.Value == nil || *metric.Value != 12.5 {
				t.Errorf("unexpected gauge response: %s", data)
			}
		})
	}
}

func TestNewHandler_RejectsTrailingJSONData(t *testing.T) {
	tests := []struct{ name, path, body string }{
		{"update with trailing text", "/update", `{"id":"Requests","type":"counter","delta":8} extra`},
		{"value with second object", "/value", `{"id":"Requests","type":"counter"} {}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			storage := repository.NewMemStorage()
			if _, err := storage.AddCounter(t.Context(), "Requests", 5); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			NewHandler(storage, nil, testLogger).ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
			if got, ok, err := storage.GetCounter(t.Context(), "Requests"); err != nil || !ok || got != 5 {
				t.Errorf("Requests = (%d, %t, %v), want (5, true, nil)", got, ok, err)
			}
		})
	}
}

func TestNewHandler_GetValue(t *testing.T) {
	h := NewHandler(&storageSpy{
		gaugeName:   "Temperature",
		gaugeValue:  12.5,
		counterName: "Requests",
	}, nil, testLogger)

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantBody   string
	}{
		{"stored gauge", "/value/gauge/Temperature", http.StatusOK, "12.5"},
		{"zero counter", "/value/counter/Requests", http.StatusOK, "0"},
		{"encoded counter name", "/value/counter/%52equests", http.StatusOK, "0"},
		{"missing counter", "/value/counter/Missing", http.StatusNotFound, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if got := rec.Code; got != tt.wantStatus {
				t.Errorf("status = %d, want %d", got, tt.wantStatus)
			}
			if got := rec.Body.String(); got != tt.wantBody {
				t.Errorf("body = %q, want %q", got, tt.wantBody)
			}
		})
	}
}

func TestNewHandler_EncodedMetricNames(t *testing.T) {
	server := httptest.NewServer(NewHandler(repository.NewMemStorage(), nil, testLogger))
	defer server.Close()
	client := server.Client()

	metrics := []struct {
		writeName, readName, value string
	}{
		{"%52equests", "Requests", "5"},
		{"jobs%2Fdone", "jobs%2fdone", "7"},
		{"jobs%252Fdone", "jobs%252Fdone", "11"},
	}
	for _, metric := range metrics {
		path := "/update/counter/" + metric.writeName + "/" + metric.value
		resp, err := client.Post(server.URL+path, "text/plain", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s: status = %d, want %d", path, resp.StatusCode, http.StatusOK)
		}
	}
	for _, metric := range metrics {
		path := "/value/counter/" + metric.readName
		resp, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK || string(body) != metric.value {
			t.Errorf("GET %s: status = %d, body = %q, want %d and %q",
				path, resp.StatusCode, body, http.StatusOK, metric.value)
		}
	}
}

func TestNewHandler_ListMetrics(t *testing.T) {
	tests := []struct {
		name  string
		spy   storageSpy
		items []string
	}{
		{name: "empty storage"},
		{
			name:  "gauge and counter",
			spy:   storageSpy{gaugeName: "A&B", gaugeValue: 12.5, counterName: "Requests", counterValue: 7},
			items: []string{"A&amp;B = 12.5", "Requests = 7"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			rec := httptest.NewRecorder()
			NewHandler(&tt.spy, nil, testLogger).ServeHTTP(rec, req)

			if got := rec.Code; got != http.StatusOK {
				t.Fatalf("status = %d, want %d", got, http.StatusOK)
			}
			if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
				t.Errorf("Content-Type = %q, want text/html; charset=utf-8", got)
			}
			body := rec.Body.String()
			if !strings.Contains(body, "<ul>") || strings.Count(body, "<li>") != len(tt.items) {
				t.Errorf("want a list with %d items, got %q", len(tt.items), body)
			}
			for _, item := range tt.items {
				if !strings.Contains(body, item) {
					t.Errorf("missing metric %q in %q", item, body)
				}
			}
		})
	}
}

func TestCompressResponse_ExplicitWriteHeader(t *testing.T) {
	const payload = `{"status":"ok"}`
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, payload)
	})
	server := httptest.NewServer(compressResponse(handler))
	defer server.Close()
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	defer client.CloseIdleConnections()

	req, err := http.NewRequest(http.MethodPost, server.URL+"/update", bytes.NewReader([]byte(payload)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want %q", got, "gzip")
	}

	reader, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != payload {
		t.Errorf("incorrect response: %s", data)
	}
}

func TestNewHandler_Ping(t *testing.T) {
	tests := []struct {
		name       string
		configured bool
		pingErr    error
		wantStatus int
	}{
		{"database not configured", false, nil, http.StatusInternalServerError},
		{"database unavailable", true, errors.New("connection failed"), http.StatusInternalServerError},
		{"database is accessible", true, nil, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var pinger Pinger

			if tt.configured {
				ctrl := gomock.NewController(t)
				mock := NewMockPinger(ctrl)

				mock.EXPECT().
					PingContext(gomock.Any()).
					Return(tt.pingErr)

				pinger = mock
			}
			spy := &storageSpy{}
			h := NewHandler(spy, pinger, testLogger)
			req := httptest.NewRequest(http.MethodGet, "/ping", nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if got := rec.Code; got != tt.wantStatus {
				t.Errorf("status = %d, want %d", got, tt.wantStatus)
			}
		})
	}
}
