package telemetry

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestTraceIDReturnsOpenTelemetryTraceID(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	ctx, span := Tracer("test").Start(context.Background(), "test.span")
	defer span.End()

	traceID := TraceID(ctx)
	if len(traceID) != 32 {
		t.Fatalf("trace id length = %d, want 32 hex chars: %q", len(traceID), traceID)
	}
	if traceID != span.SpanContext().TraceID().String() {
		t.Fatalf("trace id = %q, want active span trace id %q", traceID, span.SpanContext().TraceID().String())
	}
}
