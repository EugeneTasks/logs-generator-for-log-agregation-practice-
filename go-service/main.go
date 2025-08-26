package main

import (
	"log"
	"net/http"
	"os"
	//"context"
	// "go.opentelemetry.io/otel"
	// "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	// "go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	// "go.opentelemetry.io/otel/sdk/trace"
	// "go.opentelemetry.io/otel/sdk/metric"
	// "go.opentelemetry.io/otel/sdk/resource"
	// semconv "go.opentelemetry.io/otel/semconv/v1.17.0"
)

// func initOTEL() {
// 	ctx := context.Background()

// 	// Ресурс с атрибутами (service name из env)
// 	res, err := resource.New(ctx, resource.WithAttributes(semconv.ServiceNameKey.String(os.Getenv("OTEL_SERVICE_NAME"))))
// 	if err != nil {
// 		log.Printf("Error creating OTEL resource: %v", err)
// 	}

// 	// Traces exporter (OTLP HTTP)
// 	traceExp, err := otlptracehttp.New(ctx)
// 	if err != nil {
// 		log.Printf("Error creating trace exporter: %v", err)
// 	}
// 	tp := trace.NewTracerProvider(
// 		trace.WithBatcher(traceExp),
// 		trace.WithResource(res),
// 	)
// 	otel.SetTracerProvider(tp)

// 	// Metrics exporter (OTLP HTTP)
// 	metricExp, err := otlpmetrichttp.New(ctx)
// 	if err != nil {
// 		log.Printf("Error creating metric exporter: %v", err)
// 	}
// 	mp := metric.NewMeterProvider(
// 		metric.WithReader(metric.NewPeriodicReader(metricExp)),
// 		metric.WithResource(res),
// 	)
// 	otel.SetMeterProvider(mp)

// 	log.Println("OTEL initialized")
// }

func main() {
	// initOTEL()
	service := os.Getenv("SERVICE_NAME")
	if service == "" {
		service = "go-service"
	}
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	log.SetFlags(0)

	s := newServer(service)
	srv := &http.Server{
		Addr:    addr,
		Handler: s.routes(),
	}

	// Неблокирующий старт
	log.Printf("%s listening on %s", service, addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}