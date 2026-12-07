package telemetry

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Config 保存 OpenTelemetry 初始化配置。
type Config struct {
	// ServiceName 是 trace resource 中的服务名。
	ServiceName string
	// Environment 是部署环境名称。
	Environment string
	// Traces 保存 trace exporter 和采样配置。
	Traces TracesConfig
}

// TracesConfig 保存 OpenTelemetry trace 配置。
type TracesConfig struct {
	// Enabled 表示是否启用 trace exporter。
	Enabled bool
	// Exporter 是 trace 输出方式，支持 stdout、otlp、none。
	Exporter string
	// Endpoint 是 OTLP gRPC collector 地址。
	Endpoint string
	// SampleRatio 是 trace 采样比例。
	SampleRatio float64
}

// ShutdownFunc 关闭 telemetry 相关资源。
type ShutdownFunc func(context.Context) error

// Setup 初始化 OpenTelemetry 全局 tracer provider 和上下文传播器。
func Setup(ctx context.Context, cfg Config) (ShutdownFunc, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	if !cfg.Traces.Enabled {
		provider := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.NeverSample()))
		otel.SetTracerProvider(provider)
		return provider.Shutdown, nil
	}

	exporter, err := newExporter(ctx, cfg.Traces)
	if err != nil {
		return nil, err
	}
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(newResource(cfg)),
		sdktrace.WithSampler(sdktrace.TraceIDRatioBased(sampleRatio(cfg.Traces.SampleRatio))),
	)
	otel.SetTracerProvider(provider)
	return provider.Shutdown, nil
}

// ShutdownWithTimeout 在固定超时时间内关闭 OpenTelemetry 资源。
func ShutdownWithTimeout(shutdown ShutdownFunc) {
	if shutdown == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := shutdown(ctx); err != nil && !errors.Is(err, context.Canceled) {
		_ = err
	}
}
