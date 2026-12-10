package hearthd

import (
	"net/http"

	"github.com/labstack/echo/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// httpTracerName is the instrumentation scope for Core HTTP server spans.
const httpTracerName = "github.com/mholtzscher/hearth/internal/app/hearthd"

// traceRequests is Echo route middleware that gives each request a server span
// named "<METHOD> <route template>", such as "GET /v1/entities/:id". It
// continues a caller's traceparent, so the HomeKit bridge's requests join its
// trace. The span records only the method, route template, and status: paths,
// queries, headers, and client addresses are not safe diagnostic data. Probe
// routes are skipped because they would dominate traces.
func traceRequests() echo.MiddlewareFunc {
	tracer := otel.Tracer(httpTracerName)
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(ctx *echo.Context) error {
			route := ctx.Path()
			if route == "/healthz" || route == "/readyz" {
				return next(ctx)
			}
			request := ctx.Request()
			parent := propagation.TraceContext{}.Extract(request.Context(), propagation.HeaderCarrier(request.Header))
			spanCtx, span := tracer.Start(parent, request.Method+" "+route,
				trace.WithSpanKind(trace.SpanKindServer),
				trace.WithAttributes(
					attribute.String("http.request.method", request.Method),
					attribute.String("http.route", route),
				),
			)
			defer span.End()
			ctx.SetRequest(request.WithContext(spanCtx))
			err := next(ctx)
			status := responseStatus(ctx, err)
			if status != 0 {
				span.SetAttributes(attribute.Int("http.response.status_code", status))
			}
			if status >= http.StatusInternalServerError {
				span.SetStatus(codes.Error, "http_server_error")
			}
			return err
		}
	}
}

// responseStatus reports the written status, or the status Echo will derive
// from a returned error that has not been written yet.
func responseStatus(ctx *echo.Context, err error) int {
	if response, unwrapErr := echo.UnwrapResponse(ctx.Response()); unwrapErr == nil && response.Committed {
		return response.Status
	}
	if err != nil {
		if status := echo.StatusCode(err); status != 0 {
			return status
		}
		return http.StatusInternalServerError
	}
	return 0
}
