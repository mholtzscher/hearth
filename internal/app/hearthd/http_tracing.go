package hearthd

import (
	"net/http"
	"strconv"

	"github.com/labstack/echo/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// coreTracerName is the instrumentation scope for Core app spans: HTTP
// requests, history pruning, startup, and shutdown.
const coreTracerName = "github.com/mholtzscher/hearth/internal/app/hearthd"

// traceRequests is Echo route middleware that gives each request a server span
// named "<METHOD> <route template>", such as "GET /v1/entities/:id". It
// continues a caller's traceparent, so the HomeKit bridge's requests join its
// trace. The span records only the method, route template, and status: paths,
// queries, headers, and client addresses are not safe diagnostic data. Probe
// routes are skipped because they would dominate traces.
func traceRequests() echo.MiddlewareFunc {
	tracer := otel.Tracer(coreTracerName)
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(ctx *echo.Context) error {
			route := ctx.Path()
			if route == "/healthz" || route == "/readyz" {
				return next(ctx)
			}
			request := ctx.Request()
			parent := propagation.TraceContext{}.Extract(request.Context(), propagation.HeaderCarrier(request.Header))
			spanCtx, span := tracer.Start(parent, serverSpanName(request.Method, route),
				trace.WithSpanKind(trace.SpanKindServer),
				trace.WithAttributes(
					attribute.String("http.request.method", request.Method),
				),
			)
			defer span.End()
			if route != "" {
				span.SetAttributes(attribute.String("http.route", route))
			}
			ctx.SetRequest(request.WithContext(spanCtx))
			err := next(ctx)
			status := responseStatus(ctx, err)
			if status != 0 {
				span.SetAttributes(attribute.Int("http.response.status_code", status))
			}
			// A 4xx names the failure without failing the server span; a 5xx fails it.
			if status >= http.StatusBadRequest {
				span.SetAttributes(attribute.String("error.type", strconv.Itoa(status)))
			}
			if status >= http.StatusInternalServerError {
				span.SetStatus(codes.Error, strconv.Itoa(status))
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

// serverSpanName follows the HTTP semantic convention: "<METHOD> <route>", or
// the method alone when no route matched, so unmatched paths never become part
// of a span name.
func serverSpanName(method, route string) string {
	if route == "" {
		return method
	}
	return method + " " + route
}
