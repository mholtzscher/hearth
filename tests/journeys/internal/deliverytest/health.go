//go:build integration

// Package deliverytest sets up delivery infrastructure for integration journeys.
package deliverytest

import (
	"context"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	adaptersnats "github.com/mholtzscher/hearth/internal/modules/adapters/nats"
	adapterssqlite "github.com/mholtzscher/hearth/internal/modules/adapters/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
)

// StartHealth starts Adapter health delivery and drains the relay before the consumer at cleanup.
func StartHealth(
	t *testing.T,
	connection *natsgo.Conn,
	validator *contractsv1.Validator,
	healthStore *adapterssqlite.AdapterRepository,
	service *devices.Service,
) {
	t.Helper()
	ctx := context.Background()
	js, err := jetstream.New(connection)
	if err != nil {
		t.Fatal(err)
	}
	if err = adaptersnats.ProvisionHealthStream(ctx, js); err != nil {
		t.Fatal(err)
	}
	durable, err := devicesnats.ProvisionAdapterHealthConsumer(ctx, js, adaptersnats.HealthStreamName)
	if err != nil {
		t.Fatal(err)
	}
	if err = healthStore.QueueCurrentHealthSnapshots(ctx, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	consumer, err := devicesnats.StartAdapterHealthConsumer(ctx, durable, validator, service, nil)
	if err != nil {
		t.Fatal(err)
	}
	relay, err := adaptersnats.StartHealthRelay(js, healthStore, validator, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		const shutdownTimeout = 10 * time.Second
		shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if drainErr := relay.Drain(shutdown); drainErr != nil {
			t.Error(drainErr)
			_ = relay.Stop(context.Background())
		}
		if drainErr := consumer.Drain(shutdown); drainErr != nil {
			t.Error(drainErr)
			consumer.Stop()
			_ = consumer.Drain(context.Background())
		}
	})
}
