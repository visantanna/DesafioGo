// Package telemetry configura o envio de logs, métricas e traces pelo OpenTelemetry.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Setup registra os três sinais como padrão da aplicação e devolve o logger e a
// função que envia os dados pendentes no encerramento. O destino e o nome do serviço
// vêm das variáveis padrão do OpenTelemetry, como OTEL_EXPORTER_OTLP_ENDPOINT.
func Setup(ctx context.Context, name string) (*slog.Logger, func(context.Context) error, error) {
	traceExporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("create trace exporter: %w", err)
	}
	metricExporter, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("create metric exporter: %w", err)
	}
	logExporter, err := otlploghttp.New(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("create log exporter: %w", err)
	}

	traces := sdktrace.NewTracerProvider(sdktrace.WithBatcher(traceExporter))
	metrics := sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter)))
	logs := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter)))

	otel.SetTracerProvider(traces)
	otel.SetMeterProvider(metrics)
	// Propaga o trace entre serviços pelo cabeçalho padrão traceparent.
	otel.SetTextMapPropagator(propagation.TraceContext{})

	// Os logs saem no console, em JSON, e também pelo OpenTelemetry, com o trace_id.
	logger := slog.New(slog.NewMultiHandler(
		slog.NewJSONHandler(os.Stdout, nil),
		otelslog.NewHandler(name, otelslog.WithLoggerProvider(logs)),
	))

	shutdown := func(ctx context.Context) error {
		return errors.Join(traces.Shutdown(ctx), metrics.Shutdown(ctx), logs.Shutdown(ctx))
	}
	return logger, shutdown, nil
}
