package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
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

// This test protects Core's state metrics: outbox backlog, Adapter health as a
// one-hot series, lease time remaining, and readiness with a fixed reason, so
// "is something backing up or unhealthy" has a time series. A failing read
// skips only its own observation.
//
//nolint:paralleltest // Replaces the process-wide MeterProvider.
func TestCoreMetricsReportBacklogHealthAndReadiness(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(previous) })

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
}

func fmtWrap(err error) error { return errors.Join(errors.New("context"), err) }
