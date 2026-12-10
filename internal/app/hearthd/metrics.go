package hearthd

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	adaptersnats "github.com/mholtzscher/hearth/internal/modules/adapters/nats"
	automationsnats "github.com/mholtzscher/hearth/internal/modules/automations/nats"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
	"github.com/mholtzscher/hearth/internal/platform/outbox"
)

// metricsMeterName is the instrumentation scope for Core's state metrics.
const metricsMeterName = "github.com/mholtzscher/hearth/internal/app/hearthd"

// metricsReadTimeout bounds the reads one collection makes, so a stuck broker
// or a busy SQLite connection cannot stall the metric reader.
const metricsReadTimeout = 2 * time.Second

// adapterListLimit is the page size of the adapter health read.
const adapterListLimit = 200

type backlogReader func(context.Context) (outbox.Backlog, error)

type adapterLister interface {
	ListAdapters(context.Context, adapters.ListAdaptersParams) (adapters.Page[adapters.AdapterInstance], error)
}

// coreMetricSources supplies the state Core's observable gauges read on each
// collection. Readiness is the public runtime check.
type coreMetricSources struct {
	deviceFacts   backlogReader
	healthUpdates backlogReader
	jetstream     jetstream.JetStream
	readiness     ReadinessChecker
	adapters      adapterLister
	now           func() time.Time
}

// durableConsumer names one JetStream durable consumer Core owns.
type durableConsumer struct {
	stream, name string
}

func coreDurableConsumers() []durableConsumer {
	return []durableConsumer{
		{devicesnats.ObservationStreamName, devicesnats.ObservationConsumerName},
		{devicesnats.EntityEventStreamName, devicesnats.EntityEventConsumerName},
		{devicesnats.DeviceFactStreamName, automationsnats.DeviceFactConsumerName},
		{adaptersnats.HealthStreamName, devicesnats.AdapterHealthConsumerName},
	}
}

// coreInstruments are Core's observable gauges.
type coreInstruments struct {
	pending, consumerPending, consumerAckPending, consumerRedelivered, adapterHealth, ready metric.Int64ObservableGauge
	oldestAge, leaseRemaining                                                               metric.Float64ObservableGauge
}

func (instruments coreInstruments) observables() []metric.Observable {
	return []metric.Observable{
		instruments.pending, instruments.oldestAge, instruments.consumerPending, instruments.consumerAckPending,
		instruments.consumerRedelivered, instruments.adapterHealth, instruments.leaseRemaining, instruments.ready,
	}
}

func newCoreInstruments(meter metric.Meter) (coreInstruments, error) {
	var instruments coreInstruments
	var errs [8]error
	instruments.pending, errs[0] = meter.Int64ObservableGauge("hearth.outbox.pending",
		metric.WithDescription("Rows an outbox has not yet published."), metric.WithUnit("{row}"))
	instruments.oldestAge, errs[1] = meter.Float64ObservableGauge("hearth.outbox.oldest_age",
		metric.WithDescription("Age of the oldest unpublished outbox row."), metric.WithUnit("s"))
	instruments.consumerPending, errs[2] = meter.Int64ObservableGauge("hearth.nats.consumer.pending",
		metric.WithDescription("Messages a durable consumer has not yet received."), metric.WithUnit("{message}"))
	instruments.consumerAckPending, errs[3] = meter.Int64ObservableGauge("hearth.nats.consumer.ack_pending",
		metric.WithDescription("Messages delivered to a durable consumer and not yet acknowledged."),
		metric.WithUnit("{message}"))
	instruments.consumerRedelivered, errs[4] = meter.Int64ObservableGauge("hearth.nats.consumer.redelivered",
		metric.WithDescription("Messages a durable consumer is redelivering."), metric.WithUnit("{message}"))
	instruments.adapterHealth, errs[5] = meter.Int64ObservableGauge("hearth.adapter.health",
		metric.WithDescription("1 for an Adapter's current health status, 0 for the others."))
	instruments.leaseRemaining, errs[6] = meter.Float64ObservableGauge("hearth.adapter.lease.remaining",
		metric.WithDescription("Time until an Adapter's runtime lease expires."), metric.WithUnit("s"))
	instruments.ready, errs[7] = meter.Int64ObservableGauge("hearth.core.ready",
		metric.WithDescription("1 while Core's runtime dependencies are ready, 0 with a reason otherwise."))
	return instruments, errors.Join(errs[:]...)
}

// registerCoreMetrics registers Core's state metrics on the global
// MeterProvider: outbox backlog, durable consumer depth, Adapter health, and
// readiness. These are states, not requests, so traces cannot answer them.
// Each read failure skips its own observation without failing the others.
// The returned registration is unregistered at shutdown.
func registerCoreMetrics(sources coreMetricSources) (metric.Registration, error) {
	meter := otel.Meter(metricsMeterName)
	instruments, err := newCoreInstruments(meter)
	if err != nil {
		return nil, err
	}
	return meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		ctx, cancel := context.WithTimeout(ctx, metricsReadTimeout)
		defer cancel()
		now := sources.now()
		observeBacklogs(ctx, sources, observer, instruments, now)
		observeConsumers(ctx, sources, observer, instruments)
		observeAdapterHealth(ctx, sources, observer, instruments.adapterHealth, instruments.leaseRemaining, now)
		observeReadiness(ctx, sources, observer, instruments.ready)
		return nil
	}, instruments.observables()...)
}

func observeBacklogs(
	ctx context.Context,
	sources coreMetricSources,
	observer metric.Observer,
	instruments coreInstruments,
	now time.Time,
) {
	for outboxName, read := range map[string]backlogReader{
		"device_facts": sources.deviceFacts, "adapter_health": sources.healthUpdates,
	} {
		backlog, err := read(ctx)
		if err != nil {
			continue
		}
		attrs := metric.WithAttributes(attribute.String("hearth.outbox", outboxName))
		observer.ObserveInt64(instruments.pending, backlog.Pending, attrs)
		age := 0.0
		if backlog.OldestAt != nil {
			age = max(now.Sub(*backlog.OldestAt).Seconds(), 0)
		}
		observer.ObserveFloat64(instruments.oldestAge, age, attrs)
	}
}

func observeConsumers(
	ctx context.Context, sources coreMetricSources, observer metric.Observer, instruments coreInstruments,
) {
	if sources.jetstream == nil {
		return
	}
	for _, durable := range coreDurableConsumers() {
		consumer, err := sources.jetstream.Consumer(ctx, durable.stream, durable.name)
		if err != nil {
			continue
		}
		info, err := consumer.Info(ctx)
		if err != nil {
			continue
		}
		attrs := metric.WithAttributes(attribute.String("messaging.consumer.group.name", durable.name))
		observer.ObserveInt64(instruments.consumerPending, saturatingInt64(info.NumPending), attrs)
		observer.ObserveInt64(instruments.consumerAckPending, int64(info.NumAckPending), attrs)
		observer.ObserveInt64(instruments.consumerRedelivered, int64(info.NumRedelivered), attrs)
	}
}

func observeReadiness(
	ctx context.Context, sources coreMetricSources, observer metric.Observer, ready metric.Int64ObservableGauge,
) {
	if err := sources.readiness.Check(ctx); err != nil {
		observer.ObserveInt64(ready, 0,
			metric.WithAttributes(attribute.String("hearth.readiness.reason", readinessReason(err))))
		return
	}
	observer.ObserveInt64(ready, 1, metric.WithAttributes(attribute.String("hearth.readiness.reason", "ready")))
}

// observeAdapterHealth reports each active Adapter's health one-hot, so a
// status change is a step in a time series, plus its lease time remaining.
func observeAdapterHealth(
	ctx context.Context,
	sources coreMetricSources,
	observer metric.Observer,
	health metric.Int64ObservableGauge,
	lease metric.Float64ObservableGauge,
	now time.Time,
) {
	page, err := sources.adapters.ListAdapters(ctx, adapters.ListAdaptersParams{Limit: adapterListLimit})
	if err != nil {
		return
	}
	statuses := []adapters.AdapterHealthStatus{
		adapters.AdapterHealthHealthy, adapters.AdapterHealthUnknown, adapters.AdapterHealthUnhealthy,
	}
	for _, instance := range page.Items {
		for _, status := range statuses {
			value := int64(0)
			if instance.Health.Status == status {
				value = 1
			}
			observer.ObserveInt64(health, value, metric.WithAttributes(
				attribute.String("hearth.adapter.id", instance.ID),
				attribute.String("hearth.adapter.health.status", string(status)),
			))
		}
		if runtime := instance.Health.Runtime; runtime != nil {
			observer.ObserveFloat64(lease, runtime.LeaseExpiresAt.Sub(now).Seconds(),
				metric.WithAttributes(attribute.String("hearth.adapter.id", instance.ID)))
		}
	}
}

// saturatingInt64 converts a JetStream counter, clamping values that do not fit.
func saturatingInt64(value uint64) int64 {
	if value > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(value)
}
