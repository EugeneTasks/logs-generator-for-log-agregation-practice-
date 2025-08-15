package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	uu "go-service/internal/uuid"
)

type server struct {
	service string
	mux     *http.ServeMux
}

func newServer(service string) *server {
	return &server{
		service: service,
		mux:     http.NewServeMux(),
	}
}

func (s *server) routes() http.Handler {
	s.mux.HandleFunc("/v1/health", s.handleHealth)
	s.mux.HandleFunc("/v1/process", s.handleProcess)
	return s.withLogging(s.mux)
}

// ---- логирование и мидлварь ----

type ctxKey string

const (
	ctxReqIDKey   ctxKey = "req_id"
	ctxLogFields  ctxKey = "log_fields"
)

type logFields struct {
	UserID string
	Action string
	Msg    string // короткий код состояния (ok, validation_error, internal_error)
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (s *server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := r.Header.Get("X-Request-ID")
		if reqID == "" {
			reqID = uu.NewV4()
		}
		// Прокидываем X-Request-ID в ответ
		w.Header().Set("X-Request-ID", reqID)

		lf := &logFields{Msg: "ok"}
		ctx := context.WithValue(r.Context(), ctxReqIDKey, reqID)
		ctx = context.WithValue(ctx, ctxLogFields, lf)
		r = r.WithContext(ctx)

		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)

		latency := time.Since(start).Milliseconds()
		method := r.Method
		path := r.URL.Path

		// Печатаем INFO всегда
		s.logLine(os.Stdout, "INFO", method, path, sw.status, latency, reqID, lf.UserID, lf.Action, lf.Msg)
		// При 5xx — дополнительную ERROR
		if sw.status >= 500 && sw.status <= 599 {
			s.logLine(os.Stderr, "ERROR", method, path, sw.status, latency, reqID, "", "", "internal_error")
		}
	})
}

func (s *server) logLine(dst io.Writer, level, method, path string, status int, latencyMs int64, reqID, userID, action, msg string) {
	ts := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	var b strings.Builder
	// ts level service method path status latency_ms req_id[ user_id][ action] msg=...
	fmt.Fprintf(&b, "%s %s %s %s %s %d %d req_id=%s", ts, level, s.service, method, path, status, latencyMs, reqID)
	if userID != "" {
		fmt.Fprintf(&b, " user_id=%s", userID)
	}
	if action != "" {
		fmt.Fprintf(&b, " action=%s", action)
	}
	if msg == "" {
		msg = "ok"
	}
	fmt.Fprintf(&b, " msg=%s\n", msg)
	_, _ = io.WriteString(dst, b.String())
}

// ---- хелперы контекста ----

func reqIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(ctxReqIDKey).(string); ok {
		return v
	}
	return ""
}

func logFieldsFromContext(ctx context.Context) *logFields {
	if v, ok := ctx.Value(ctxLogFields).(*logFields); ok {
		return v
	}
	return &logFields{}
}