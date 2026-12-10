package telemetry //nolint:testpackage // Tests substitute the transport's tracer with a recording provider.

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

type recordingRoundTripper struct {
	request *http.Request
	status  int
}

func (rt *recordingRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	rt.request = request
	return &http.Response{StatusCode: rt.status, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
}

func newRecordingTransport(
	t *testing.T,
	options ...TransportOption,
) (*tracetest.SpanRecorder, *recordingRoundTripper, http.RoundTripper) {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	base := &recordingRoundTripper{status: http.StatusOK}
	transport := HTTPTransport(base, options...).(*tracingTransport)
	transport.tracer = provider.Tracer(transportTracerName)
	return recorder, base, transport
}

// This test protects credential safety: Pirate Weather carries its API key in
// the URL path and other upstreams use query strings, so the span may record
// only the method, host, and status.
func TestHTTPTransportRecordsOnlyMethodHostAndStatus(t *testing.T) {
	t.Parallel()
	recorder, _, transport := newRecordingTransport(t)
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
		"https://api.example.test:8443/forecast/SENTINEL-KEY/1,2?apikey=SENTINEL-QUERY", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := transport.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans, want 1", len(spans))
	}
	span := spans[0]
	if span.Name() != "HTTP GET" {
		t.Fatalf("span name = %q, want HTTP GET", span.Name())
	}
	want := map[attribute.Key]string{
		"http.request.method":       "GET",
		"server.address":            "api.example.test",
		"http.response.status_code": "200",
	}
	if len(span.Attributes()) != len(want) {
		t.Fatalf("attributes = %v, want only %v", span.Attributes(), want)
	}
	for _, attr := range span.Attributes() {
		if want[attr.Key] != attr.Value.String() {
			t.Fatalf("attribute %s = %q, want %q", attr.Key, attr.Value.String(), want[attr.Key])
		}
		if strings.Contains(attr.Value.String(), "SENTINEL") {
			t.Fatalf("attribute %s leaked the URL", attr.Key)
		}
	}
}

// This test protects third-party privacy: trace headers go only to Hearth's
// own services, which opt in with WithPropagation.
func TestHTTPTransportInjectsTraceContextOnlyWithPropagation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		options []TransportOption
		want    bool
	}{
		{name: "third-party upstream", want: false},
		{name: "hearth service", options: []TransportOption{WithPropagation()}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, base, transport := newRecordingTransport(t, test.options...)
			request, err := http.NewRequestWithContext(
				context.Background(),
				http.MethodPost,
				"http://core.test/v1/entities",
				nil,
			)
			if err != nil {
				t.Fatal(err)
			}
			response, err := transport.RoundTrip(request)
			if err != nil {
				t.Fatal(err)
			}
			_ = response.Body.Close()
			if got := base.request.Header.Get("Traceparent") != ""; got != test.want {
				t.Fatalf("traceparent sent = %v, want %v", got, test.want)
			}
			if request.Header.Get("Traceparent") != "" {
				t.Fatal("RoundTrip mutated the caller's request headers")
			}
		})
	}
}
