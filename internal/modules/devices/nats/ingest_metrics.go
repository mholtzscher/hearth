package nats

import (
	"context"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

// meterName is the instrumentation scope for Devices transport metrics.
const meterName = "github.com/mholtzscher/hearth/internal/modules/devices/nats"

// ingestLag records how long a report took from the Adapter's receive time to
// JetStream storage, by Adapter and report family. Clock skew can make it
// negative; negative values are recorded as zero, and the clock-skew warning
// covers the rest.
func recordIngestLag(ctx context.Context, adapterID, family string, adapterReceivedAt, storedAt time.Time) {
	ingestLagHistogram().Record(ctx, max(storedAt.Sub(adapterReceivedAt).Seconds(), 0),
		metric.WithAttributes(
			attribute.String("hearth.adapter.id", adapterID),
			attribute.String("hearth.fact.family", family),
		))
}

//nolint:gochecknoglobals // Built once on the global MeterProvider, which is itself process-wide.
var ingestLagHistogram = sync.OnceValue(func() metric.Float64Histogram {
	// Buckets span local delivery (milliseconds) to an Adapter replaying a
	// backlog after an outage (a minute).
	boundaries := []float64{
		0.005,
		0.01,
		0.025,
		0.05,
		0.1,
		0.25,
		0.5,
		1,
		2.5,
		5,
		10,
		30,
		60,
	}
	histogram, err := otel.Meter(meterName).Float64Histogram("hearth.ingest.lag",
		metric.WithDescription("Time from an Adapter receiving a report to JetStream storing it."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(boundaries...))
	if err != nil {
		return noop.Float64Histogram{}
	}
	return histogram
})
