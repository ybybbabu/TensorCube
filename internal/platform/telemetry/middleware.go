package telemetry

import (
	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
)

const (
	// TraceHeader 是 HTTP 响应中回写当前 trace id 的头名。
	TraceHeader = "X-Trace-ID"
)

// GinMiddleware 返回 Gin 的 OpenTelemetry middleware 组合。
func GinMiddleware(serviceName string) []gin.HandlerFunc {
	return []gin.HandlerFunc{
		otelgin.Middleware(serviceName),
		func(c *gin.Context) {
			c.Next()
			if traceID := TraceID(c.Request.Context()); traceID != "" {
				c.Header(TraceHeader, traceID)
			}
		},
	}
}
