package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/household"
	"github.com/mholtzscher/hearth/internal/platform/mcpapi"
	"github.com/mholtzscher/hearth/internal/platform/outbox"
)

type adapterListerStub struct{ items []adapters.AdapterInstance }

func (stub adapterListerStub) ListAdapters(
	context.Context, adapters.ListAdaptersParams,
) (adapters.Page[adapters.AdapterInstance], error) {
	return adapters.Page[adapters.AdapterInstance]{Items: stub.items}, nil
}

type readinessStub struct{ err error }

func (stub readinessStub) Check(context.Context) error { return stub.err }

type readinessFunc func(context.Context) error

func (check readinessFunc) Check(ctx context.Context) error { return check(ctx) }

type adapterListerFunc func(context.Context, adapters.ListAdaptersParams) (
	adapters.Page[adapters.AdapterInstance], error,
)

func (list adapterListerFunc) ListAdapters(
	ctx context.Context, params adapters.ListAdaptersParams,
) (adapters.Page[adapters.AdapterInstance], error) {
	return list(ctx, params)
}

// readLog records the order in which one metric collection read its sources.
type readLog struct {
	mutex sync.Mutex
	names []string
}

func (log *readLog) add(name string) {
	log.mutex.Lock()
	defer log.mutex.Unlock()
	log.names = append(log.names, name)
}

func (log *readLog) first() string {
	log.mutex.Lock()
	defer log.mutex.Unlock()
	if len(log.names) == 0 {
		return ""
	}
	return log.names[0]
}

// This test protects Core's state metrics: outbox backlog, Adapter health as a
// one-hot series, lease time remaining, and readiness with a fixed reason, so
// "is something backing up or unhealthy" has a time series. A failing read
// skips only its own observation.
//
//nolint:paralleltest // Replaces the process-wide MeterProvider.
func TestCoreMetricsReportBacklogHealthAndReadiness(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	// The global delegate binds once, so restore a no-op provider rather than
	// the previous one and keep later tests from recording into this reader.
	t.Cleanup(func() { otel.SetMeterProvider(noop.NewMeterProvider()) })

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	oldest := now.Add(-90 * time.Second)
	registration, err := registerCoreMetrics(coreMetricSources{
		deviceFacts: func(context.Context) (outbox.Backlog, error) {
			return outbox.Backlog{Pending: 3, OldestAt: &oldest}, nil
		},
		healthUpdates: func(context.Context) (outbox.Backlog, error) {
			return outbox.Backlog{}, errors.New("SQLite busy")
		},
		readiness: readinessStub{err: readinessError{code: "nats_disconnected"}},
		adapters: adapterListerStub{items: []adapters.AdapterInstance{{
			ID: "zigbee", Health: adapters.AdapterHealth{
				Status:  adapters.AdapterHealthUnhealthy,
				Runtime: &adapters.RuntimeEvidence{LeaseExpiresAt: now.Add(10 * time.Second)},
			},
		}}},
		now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registration.Unregister() })

	var data metricdata.ResourceMetrics
	if collectErr := reader.Collect(context.Background(), &data); collectErr != nil {
		t.Fatal(collectErr)
	}
	points := map[string][]metricPoint{}
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			points[m.Name] = gaugePoints(m)
		}
	}
	assertPoint(t, points["hearth.outbox.pending"], attribute.String("hearth.outbox", "device_facts"), 3)
	assertPoint(t, points["hearth.outbox.oldest_age"], attribute.String("hearth.outbox", "device_facts"), 90)
	if len(points["hearth.outbox.pending"]) != 1 {
		t.Fatalf("pending points = %v, want only the readable outbox", points["hearth.outbox.pending"])
	}
	assertPoint(t, points["hearth.adapter.health"], attribute.String("hearth.adapter.health.status", "unhealthy"), 1)
	assertPoint(t, points["hearth.adapter.health"], attribute.String("hearth.adapter.health.status", "healthy"), 0)
	assertPoint(t, points["hearth.adapter.lease.remaining"], attribute.String("hearth.adapter.id", "zigbee"), 10)
	assertPoint(t, points["hearth.core.ready"], attribute.String("hearth.readiness.reason", "nats_disconnected"), 0)
}

type metricPoint struct {
	attrs attribute.Set
	value float64
}

func gaugePoints(m metricdata.Metrics) []metricPoint {
	var points []metricPoint
	switch data := m.Data.(type) {
	case metricdata.Gauge[int64]:
		for _, point := range data.DataPoints {
			points = append(points, metricPoint{attrs: point.Attributes, value: float64(point.Value)})
		}
	case metricdata.Gauge[float64]:
		for _, point := range data.DataPoints {
			points = append(points, metricPoint{attrs: point.Attributes, value: point.Value})
		}
	}
	return points
}

func assertPoint(t *testing.T, points []metricPoint, attr attribute.KeyValue, want float64) {
	t.Helper()
	for _, point := range points {
		if value, ok := point.attrs.Value(attr.Key); ok && value == attr.Value {
			if point.value != want {
				t.Fatalf("%s=%s = %v, want %v", attr.Key, attr.Value.String(), point.value, want)
			}
			return
		}
	}
	t.Fatalf("no point with %s=%s in %v", attr.Key, attr.Value.String(), points)
}

// This test protects readiness reasons: classified failures keep their fixed
// code through wrapping, and anything else is "unknown".
func TestReadinessReason(t *testing.T) {
	t.Parallel()
	wrapped := fmtWrap(readinessError{code: "sqlite_unavailable"})
	if got := readinessReason(wrapped); got != "sqlite_unavailable" {
		t.Fatalf("readinessReason(wrapped) = %q", got)
	}
	if got := readinessReason(errors.New("other")); got != "unknown" {
		t.Fatalf("readinessReason(other) = %q, want unknown", got)
	}
	// A budget deadline says nothing about SQLite, so it must not be reported
	// as sqlite_unavailable.
	timedOut := fmtWrap(readinessError{code: "sqlite_unavailable", err: context.DeadlineExceeded})
	if got := readinessReason(timedOut); got != "readiness_timeout" {
		t.Fatalf("readinessReason(deadline) = %q, want readiness_timeout", got)
	}
}

func fmtWrap(err error) error { return errors.Join(errors.New("context"), err) }

// TestCoreMetricsReadsReadinessFirstAndBudgetsEachGroup protects the reason a
// slow state read must never produce: readiness has its own budget before any
// backlog read, and a timed-out backlog skips only its own points while later
// groups still read with fresh context.
//
//nolint:paralleltest // Replaces the process-wide MeterProvider.
func TestCoreMetricsReadsReadinessFirstAndBudgetsEachGroup(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(noop.NewMeterProvider()) })

	reads := &readLog{}
	const budget = 25 * time.Millisecond
	backlogExpired := false
	adapterSawLiveContext := false
	registration, err := registerCoreMetrics(coreMetricSources{
		readTimeout: budget,
		deviceFacts: func(ctx context.Context) (outbox.Backlog, error) {
			reads.add("backlog")
			<-ctx.Done()
			backlogExpired = true
			return outbox.Backlog{}, ctx.Err()
		},
		healthUpdates: func(context.Context) (outbox.Backlog, error) {
			return outbox.Backlog{}, nil
		},
		readiness: readinessFunc(func(ctx context.Context) error {
			reads.add("readiness")
			return ctx.Err()
		}),
		adapters: adapterListerFunc(func(
			ctx context.Context, _ adapters.ListAdaptersParams,
		) (adapters.Page[adapters.AdapterInstance], error) {
			reads.add("adapters")
			adapterSawLiveContext = ctx.Err() == nil
			return adapters.Page[adapters.AdapterInstance]{}, nil
		}),
		now: time.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registration.Unregister() })

	var data metricdata.ResourceMetrics
	if collectErr := reader.Collect(context.Background(), &data); collectErr != nil {
		t.Fatal(collectErr)
	}
	if first := reads.first(); first != "readiness" {
		t.Fatalf("first metric read = %q, want readiness", first)
	}
	if !backlogExpired {
		t.Fatal("backlog read never saw its own deadline")
	}
	if !adapterSawLiveContext {
		t.Fatal("adapter read inherited the expired backlog budget")
	}
	points := map[string][]metricPoint{}
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			points[m.Name] = gaugePoints(m)
		}
	}
	assertPoint(t, points["hearth.core.ready"],
		attribute.String("hearth.readiness.reason", "ready"), 1)
	if len(points["hearth.outbox.pending"]) != 1 {
		t.Fatalf("pending points = %v, want only the readable outbox", points["hearth.outbox.pending"])
	}
	assertPoint(t, points["hearth.outbox.pending"],
		attribute.String("hearth.outbox", "adapter_health"), 0)
}

// TestReadinessReasonAgreesBetweenReadyzAndGauge proves /readyz and
// hearth.core.ready consume one readiness value: the same closed admission gate
// yields 503 and the gate's own reason code in the gauge.
//
//nolint:paralleltest // Replaces the process-wide MeterProvider.
func TestReadinessReasonAgreesBetweenReadyzAndGauge(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(noop.NewMeterProvider()) })

	readiness := NewCoreReadiness(
		&testReadiness{},
		&stubDevices{admissionClosed: true},
		&stubAutomations{},
		&stubFunctions{},
		&stubAgent{},
	)
	registration, err := registerCoreMetrics(coreMetricSources{
		deviceFacts:   func(context.Context) (outbox.Backlog, error) { return outbox.Backlog{}, nil },
		healthUpdates: func(context.Context) (outbox.Backlog, error) { return outbox.Backlog{}, nil },
		readiness:     readiness,
		adapters:      adapterListerStub{},
		now:           time.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registration.Unregister() })

	var data metricdata.ResourceMetrics
	if collectErr := reader.Collect(context.Background(), &data); collectErr != nil {
		t.Fatal(collectErr)
	}
	var readyPoints []metricPoint
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name == "hearth.core.ready" {
				readyPoints = gaugePoints(m)
			}
		}
	}
	assertPoint(t, readyPoints,
		attribute.String("hearth.readiness.reason", "command_admission_closed"), 0)

	handler, _ := newHTTPHandler(
		nil,
		&stubDevices{},
		&stubAutomations{},
		&stubNotifications{},
		&stubDevices{},
		&stubFunctions{},
		&stubAgent{},
		readiness,
		mcpapi.New(mcpapi.Config{Name: mcpName, Version: mcpVersion}), nil, household.Settings{},
	)
	response := appRequest(handler, "/readyz")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if body := strings.TrimSpace(response.Body.String()); body != `{"status":"not_ready"}` {
		t.Fatalf("readyz body = %s, want a bare status", body)
	}
}
