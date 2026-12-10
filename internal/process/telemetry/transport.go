package telemetry

import (
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// transportTracerName is the instrumentation scope for upstream HTTP spans.
const transportTracerName = "github.com/mholtzscher/hearth/internal/process/telemetry"

// TransportOption configures HTTPTransport.
type TransportOption func(*tracingTransport)

// WithPropagation makes HTTPTransport inject traceparent and tracestate into
// each request. Use it only for requests to Hearth's own services.
func WithPropagation() TransportOption {
	return func(transport *tracingTransport) { transport.propagate = true }
}

// HTTPTransport wraps base, or [http.DefaultTransport] when base is nil, so each
// request creates a client span named "HTTP <METHOD>". The span records only
// http.request.method, server.address (the host, without port, path, or
// query), and http.response.status_code, because upstream URLs can carry
// credentials. It does not inject trace headers unless WithPropagation is
// given, so trace IDs never reach third-party APIs. The span ends when the
// response headers arrive.
func HTTPTransport(base http.RoundTripper, options ...TransportOption) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	transport := &tracingTransport{base: base, tracer: otel.Tracer(transportTracerName)}
	for _, option := range options {
		option(transport)
	}
	return transport
}

type tracingTransport struct {
	base      http.RoundTripper
	tracer    trace.Tracer
	propagate bool
}

// Unwrap returns the wrapped transport, so callers can inspect or adjust the
// configured [http.Transport] underneath.
func (transport *tracingTransport) Unwrap() http.RoundTripper {
	return transport.base
}

func (transport *tracingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	ctx, span := transport.tracer.Start(request.Context(), "HTTP "+request.Method,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.request.method", request.Method),
			attribute.String("server.address", request.URL.Hostname()),
		),
	)
	defer span.End()
	if transport.propagate && span.SpanContext().IsValid() {
		request = request.Clone(ctx)
		propagation.TraceContext{}.Inject(ctx, propagation.HeaderCarrier(request.Header))
	}
	response, err := transport.base.RoundTrip(request)
	if err != nil {
		span.SetStatus(codes.Error, "http_request_failed")
		return nil, err
	}
	span.SetAttributes(attribute.Int("http.response.status_code", response.StatusCode))
	if response.StatusCode >= http.StatusInternalServerError {
		span.SetStatus(codes.Error, "http_server_error")
	}
	return response, nil
}
