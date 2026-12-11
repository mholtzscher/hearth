//go:build integration

package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import (
	"context"
	"testing"
	"time"

	adaptersnats "github.com/mholtzscher/hearth/internal/modules/adapters/nats"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
)

// TestHealthProjectionReadinessReportsEachDeliveryFault protects the fixed
// readiness reasons for derived delivery. hearth.core.ready is the only place
// an operator learns which half of readiness failed, so each live fault must
// keep its own code rather than publishing "unknown".
func TestHealthProjectionReadinessReportsEachDeliveryFault(t *testing.T) {
	t.Parallel()
	t.Run("ready", func(t *testing.T) {
		t.Parallel()
		fixture := startedHealthDeliveryFixture(t)
		if err := fixture.readiness().Check(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("relay inactive", func(t *testing.T) {
		t.Parallel()
		fixture := startedHealthDeliveryFixture(t)
		drainContext, cancelDrain := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelDrain()
		if err := fixture.relay.Drain(drainContext); err != nil {
			t.Fatal(err)
		}
		assertReadinessReason(t, fixture.readiness(), "health_relay_unavailable")
	})
	t.Run("consumer inactive", func(t *testing.T) {
		t.Parallel()
		fixture := startedHealthDeliveryFixture(t)
		fixture.consumer.Stop()
		select {
		case <-fixture.consumer.Closed():
		case <-time.After(3 * time.Second):
			t.Fatal("health consumer did not stop")
		}
		assertReadinessReason(t, fixture.readiness(), "health_consumer_inactive")
	})
	t.Run("health stream invalid", func(t *testing.T) {
		t.Parallel()
		fixture := startedHealthDeliveryFixture(t)
		ctx := t.Context()
		stream, err := fixture.js.Stream(ctx, adaptersnats.HealthStreamName)
		if err != nil {
			t.Fatal(err)
		}
		info, err := stream.Info(ctx)
		if err != nil {
			t.Fatal(err)
		}
		config := info.Config
		config.MaxAge = time.Hour
		if _, updateErr := fixture.js.UpdateStream(ctx, config); updateErr != nil {
			t.Fatal(updateErr)
		}
		assertReadinessReason(t, fixture.readiness(), "health_stream_invalid")
	})
	t.Run("adapter health consumer invalid", func(t *testing.T) {
		t.Parallel()
		fixture := startedHealthDeliveryFixture(t)
		ctx := t.Context()
		consumer, err := fixture.js.Consumer(
			ctx, adaptersnats.HealthStreamName, devicesnats.AdapterHealthConsumerName,
		)
		if err != nil {
			t.Fatal(err)
		}
		info, err := consumer.Info(ctx)
		if err != nil {
			t.Fatal(err)
		}
		config := info.Config
		config.AckWait = 15 * time.Second
		if _, updateErr := fixture.js.UpdateConsumer(
			ctx, adaptersnats.HealthStreamName, config,
		); updateErr != nil {
			t.Fatal(updateErr)
		}
		assertReadinessReason(t, fixture.readiness(), "adapter_health_consumer_invalid")
	})
}

func startedHealthDeliveryFixture(t *testing.T) *healthDeliveryFixture {
	t.Helper()
	fixture := newHealthDeliveryFixture(t)
	fixture.start(t)
	return fixture
}

func (f *healthDeliveryFixture) readiness() *healthProjectionReadiness {
	return &healthProjectionReadiness{
		base: readinessStub{}, jetstream: f.js, relay: f.relay, consumer: f.consumer,
	}
}

func assertReadinessReason(t *testing.T, readiness ReadinessChecker, want string) {
	t.Helper()
	if got := readinessReason(readiness.Check(t.Context())); got != want {
		t.Fatalf("readiness reason = %q, want %q", got, want)
	}
}
