//go:build integration

package whatsapp_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
)

const (
	telemetryModelKey = "synthetic-unused-model-key"
	telemetryReceipt  = "wamid.private-response"
)

func TestBloodWhatsAppTelemetry(t *testing.T) {
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_WHATSAPP")
	t.Setenv("HEARTH_OPENAI_API_KEY", telemetryModelKey)
	api, broker := startBloodCore(t)
	claims := observeBloodSubject(t, broker, natswire.AdapterClaimWildcard())
	heartbeats := observeBloodSubject(t, broker, natswire.AdapterHeartbeatWildcard())
	registrations := observeBloodSubject(t, broker, natswire.NotificationRegistrationWildcard())
	provider := bloodtest.NewProvider(t, bloodHost, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkWhatsAppRequest(t, r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"messages":[{"id":"`+telemetryReceipt+`"}]}`)
	}))
	export, collector := startBloodCollector(t)
	process := bloodtest.Start(t, binary, provider, bloodConfig(broker), map[string]string{
		"WHATSAPP_AGENT_TOKEN":        integrationToken,
		"OTEL_EXPORTER_OTLP_ENDPOINT": collector.URL,
		"OTEL_METRIC_EXPORT_INTERVAL": "100",
	})
	attempt := api.send(t, api.waitDestination(t, registrations))
	if attempt.Status != "accepted" || attempt.Receipt != telemetryReceipt {
		t.Fatal("expected accepted WhatsApp notification")
	}
	// Shutdown drains queued logs and traces, but stops periodic sampling.
	select {
	case <-export.uptime:
	case <-time.After(5 * time.Second):
		t.Fatal("missing process.uptime gauge")
	}
	process.Stop(t)
	collector.Close()
	output, _ := process.Wait(t)
	checkBloodRedaction(t, output)
	export.checkHTTP(t, 0, "", "200")
	claim, err := claims.NextMsg(time.Second)
	if err != nil {
		t.Fatalf("observing claim: %v", err)
	}
	heartbeat, err := heartbeats.NextMsg(time.Second)
	if err != nil {
		t.Fatalf("observing heartbeat: %v", err)
	}
	if heartbeat.Header.Get("traceparent") != "" {
		t.Error("unexpected traceparent on heartbeat")
	}
	checkBloodLifecycleLogs(t, output, heartbeat.Subject)
	export.checkSpans(t, claim.Header.Get("traceparent"))
	if !export.enabled {
		t.Error("missing telemetry.enabled log")
	}
}

func checkBloodLifecycleLogs(t *testing.T, output, subject string) {
	t.Helper()
	route, err := natswire.ParseAdapterHeartbeatSubject(subject)
	if err != nil {
		t.Fatal(err)
	}
	events := make(map[string]map[string]string)
	for line := range strings.Lines(output) {
		fields := make(map[string]string)
		for field := range strings.FieldsSeq(line) {
			key, value, _ := strings.Cut(field, "=")
			fields[key] = strings.Trim(value, `"`)
		}
		events[fields["event"]] = fields
	}
	for _, event := range []string{"adapter.session_claimed", "adapter.registration_completed"} {
		fields := events[event]
		if fields == nil {
			t.Errorf("missing %s log", event)
			continue
		}
		if fields["adapter_id"] != route.AdapterID {
			t.Errorf("%s: missing or incorrect adapter_id", event)
		}
		if fields["runtime_id"] != route.RuntimeID {
			t.Errorf("%s: missing or incorrect runtime_id", event)
		}
	}
}

func startBloodCollector(t *testing.T) (*bloodExport, *httptest.Server) {
	t.Helper()
	export := &bloodExport{uptime: make(chan struct{}), spans: make(map[string]bloodSpan)}
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		export.record(t, w, r)
	}))
	t.Cleanup(collector.Close)
	return export, collector
}

func checkBloodRedaction(t *testing.T, payload string) {
	t.Helper()
	for _, private := range []string{
		integrationToken, integrationRecipient, telemetryModelKey, "Freezer", "Too warm", telemetryReceipt, "[redacted]",
	} {
		if strings.Contains(payload, private) {
			t.Error("private notification data in adapter output or OTLP export")
		}
	}
}

func (e *bloodExport) checkHTTP(t *testing.T, code int, errorType, response string) {
	t.Helper()
	span := e.spans["HTTP POST"]
	var gotError, gotResponse string
	for _, attr := range span.Attributes {
		switch attr.Key {
		case "error.type":
			gotError = attr.Value.StringValue
		case "http.response.status_code":
			gotResponse = attr.Value.IntValue
		}
	}
	if span.Status.Code != code || gotError != errorType || gotResponse != response {
		t.Errorf("HTTP POST: status=%d error.type=%q http.response.status_code=%q; want %d, %q, %q",
			span.Status.Code, gotError, gotResponse, code, errorType, response)
	}
}

func (e *bloodExport) checkSpans(t *testing.T, claimParent string) {
	t.Helper()
	const claim = "adapter.claim.request"
	for _, name := range []string{claim, "adapter.notification_registration.request", "adapter.release.request"} {
		span := e.spans[name]
		if len(span.TraceID) != 32 || len(span.SpanID) != 16 {
			t.Errorf("missing or invalid %s span", name)
		}
	}
	if span := e.spans[claim]; claimParent != "00-"+span.TraceID+"-"+span.SpanID+"-01" {
		t.Error("broker claim traceparent does not match exported claim span")
	}
	for name := range e.spans {
		if strings.Contains(name, "heartbeat") {
			t.Errorf("unexpected heartbeat span %q", name)
		}
	}
	parent, child := e.spans["adapter.notification.handle"], e.spans["HTTP POST"]
	if len(parent.TraceID) != 32 || len(parent.SpanID) != 16 || len(child.SpanID) != 16 ||
		child.TraceID != parent.TraceID || child.ParentSpanID != parent.SpanID || child.SpanID == parent.SpanID {
		t.Error("expected HTTP POST as a child of adapter.notification.handle")
	}
}

type bloodSpan struct {
	Name         string `json:"name"`
	TraceID      string `json:"traceId"`
	SpanID       string `json:"spanId"`
	ParentSpanID string `json:"parentSpanId"`
	Status       struct {
		Code int `json:"code"`
	} `json:"status"`
	Attributes []struct {
		Key   string `json:"key"`
		Value struct {
			StringValue string `json:"stringValue"`
			IntValue    string `json:"intValue"`
		} `json:"value"`
	} `json:"attributes"`
}

// Blood sends one resource and one instrumentation scope per HTTP request.
type bloodBatch struct {
	ResourceSpans [1]struct {
		ScopeSpans [1]struct {
			Spans []bloodSpan `json:"spans"`
		} `json:"scopeSpans"`
	} `json:"resourceSpans"`
	ResourceLogs [1]struct {
		ScopeLogs [1]struct {
			LogRecords []struct {
				Body struct {
					StringValue string `json:"stringValue"`
				} `json:"body"`
			} `json:"logRecords"`
		} `json:"scopeLogs"`
	} `json:"resourceLogs"`
	ResourceMetrics [1]struct {
		ScopeMetrics [1]struct {
			Metrics []struct {
				Name  string `json:"name"`
				Gauge struct {
					DataPoints [1]struct {
						AsDouble float64 `json:"asDouble"`
					} `json:"dataPoints"`
				} `json:"gauge"`
			} `json:"metrics"`
		} `json:"scopeMetrics"`
	} `json:"resourceMetrics"`
}

type bloodExport struct {
	mu      sync.Mutex
	sampled sync.Once
	uptime  chan struct{}
	spans   map[string]bloodSpan
	enabled bool
}

func (e *bloodExport) record(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
	if err != nil || r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
		t.Error("invalid OTLP/HTTP JSON request")
		return
	}
	headers, _ := json.Marshal(r.Header)
	checkBloodRedaction(t, string(headers)+string(body))
	var batch bloodBatch
	if json.Unmarshal(body, &batch) != nil {
		t.Error("malformed OTLP JSON")
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	switch r.RequestURI {
	case "/v1/traces":
		for _, span := range batch.ResourceSpans[0].ScopeSpans[0].Spans {
			e.spans[span.Name] = span
		}
	case "/v1/logs":
		for _, record := range batch.ResourceLogs[0].ScopeLogs[0].LogRecords {
			e.enabled = e.enabled || record.Body.StringValue == "telemetry.enabled"
		}
	case "/v1/metrics":
		for _, metric := range batch.ResourceMetrics[0].ScopeMetrics[0].Metrics {
			if metric.Name == "process.uptime" && metric.Gauge.DataPoints[0].AsDouble > 0 {
				e.sampled.Do(func() { close(e.uptime) })
			}
		}
	default:
		t.Error("unexpected OTLP endpoint")
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, "{}")
}
