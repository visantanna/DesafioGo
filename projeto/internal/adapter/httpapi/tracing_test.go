package httpapi

import (
	"net/http"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestTracingNamesSpanByRoute(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	for path, want := range map[string]string{"/v1/quotes/22345": "GET /v1/quotes/{id}", "/inexistente": "GET"} {
		recorder.Reset()
		send(t, &fakeQuotes{}, http.MethodGet, path, "")

		spans := recorder.Ended()
		if len(spans) != 1 || spans[0].Name() != want {
			t.Errorf("%s: spans = %v, esperado um chamado %q", path, spans, want)
		}
	}
}
