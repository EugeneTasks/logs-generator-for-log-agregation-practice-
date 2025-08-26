package main

import (
	"encoding/json"
	"net/http"
	"time"
	// "go.opentelemetry.io/otel"
	// "go.opentelemetry.io/otel/attribute"
	// "go.opentelemetry.io/otel/metric"
	// "go.opentelemetry.io/otel/trace"
)

// var (
// 	tracer = otel.Tracer("go-service")  // Tracer для спанов
// 	meter  = otel.Meter("go-service")   // Meter для метрик

// 	// Метрики: счётчик запросов и гистограмма латентности
// 	requestsTotal, _ = meter.Int64Counter("requests_total", metric.WithDescription("Total number of requests"))
// 	latencyHist, _   = meter.Float64Histogram("request_latency_ms", metric.WithDescription("Request latency in ms"))
// )

type healthResponse struct {
	Status  string `json:"status"`
	Service string `json:"service"`
	TS      string `json:"ts"`
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	resp := healthResponse{
		Status:  "ok",
		Service: s.service,
		TS:      time.Now().UTC().Format(time.RFC3339),
	}
	writeJSON(w, http.StatusOK, resp)
}

type processRequest struct {
	UserID  string                 `json:"user_id"`
	Action  string                 `json:"action"`
	Payload map[string]interface{} `json:"payload,omitempty"`
	DelayMS int64                  `json:"delay_ms,omitempty"`
}

type processSuccess struct {
	OK        bool                   `json:"ok"`
	Service   string                 `json:"service"`
	RequestID string                 `json:"request_id"`
	Echoed    map[string]interface{} `json:"echoed,omitempty"`
}

type errorResponse struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (s *server) handleProcess(w http.ResponseWriter, r *http.Request) {
	// Ограничим тело 1MiB
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	defer r.Body.Close()

	var req processRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		lf := logFieldsFromContext(r.Context())
		lf.Msg = "validation_error"
		writeJSON(w, http.StatusBadRequest, errorResponse{
			OK: false, Code: "BAD_REQUEST", Message: "invalid JSON",
		})
		return
	}

	if req.UserID == "" || req.Action == "" || req.DelayMS < 0 {
		lf := logFieldsFromContext(r.Context())
		lf.Msg = "validation_error"
		writeJSON(w, http.StatusBadRequest, errorResponse{
			OK: false, Code: "BAD_REQUEST", Message: "user_id/action required; delay_ms must be >= 0",
		})
		return
	}

	// Проставим поля в лог
	lf := logFieldsFromContext(r.Context())
	lf.UserID = req.UserID
	lf.Action = req.Action

	// Эмуляция задержки
	if req.DelayMS > 0 {
		time.Sleep(time.Duration(req.DelayMS) * time.Millisecond)
	}

	resp := processSuccess{
		OK:        true,
		Service:   s.service,
		RequestID: reqIDFromContext(r.Context()),
	}
	if len(req.Payload) > 0 {
		resp.Echoed = req.Payload
	}

	writeJSON(w, http.StatusOK, resp)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}