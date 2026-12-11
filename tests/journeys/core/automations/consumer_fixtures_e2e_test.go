//go:build e2e

package automations_test

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	automationsnats "github.com/mholtzscher/hearth/internal/modules/automations/nats"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

func deviceFactConsumer(ctx context.Context, t *testing.T, js jetstream.JetStream) jetstream.Consumer {
	t.Helper()
	consumer, err := js.Consumer(ctx, devicesnats.DeviceFactStreamName, automationsnats.DeviceFactConsumerName)
	if err != nil {
		t.Fatalf("get automation device fact consumer: %v", err)
	}
	return consumer
}

func deviceFactConsumerInfo(
	ctx context.Context,
	t *testing.T,
	consumer jetstream.Consumer,
) *jetstream.ConsumerInfo {
	t.Helper()
	info, err := consumer.Info(ctx)
	if err != nil {
		t.Fatalf("read automation device fact consumer: %v", err)
	}
	return info
}

func waitForDeviceFactConsumerIdle(
	ctx context.Context,
	t *testing.T,
	consumer jetstream.Consumer,
) {
	t.Helper()
	coreharness.Eventually(t, 15*time.Second, func() (bool, error) {
		info, err := consumer.Info(ctx)
		if err != nil {
			return false, err
		}
		return info.NumPending == 0 && info.NumAckPending == 0, nil
	})
}

func waitForDeviceFactConsumerPending(
	ctx context.Context,
	t *testing.T,
	consumer jetstream.Consumer,
	pending uint64,
) {
	t.Helper()
	coreharness.Eventually(t, 15*time.Second, func() (bool, error) {
		info, err := consumer.Info(ctx)
		if err != nil {
			return false, err
		}
		return info.NumPending == pending && info.NumAckPending == 0, nil
	})
}

func assertSameConsumerDrained(
	ctx context.Context,
	t *testing.T,
	consumer jetstream.Consumer,
	before *jetstream.ConsumerInfo,
) {
	t.Helper()
	after := deviceFactConsumerInfo(ctx, t, consumer)
	if !after.Created.Equal(before.Created) {
		t.Fatalf("durable consumer was recreated: created %s, want %s", after.Created, before.Created)
	}
	if after.Config.DeliverPolicy != jetstream.DeliverNewPolicy {
		t.Fatalf("consumer DeliverPolicy = %v, want DeliverNew", after.Config.DeliverPolicy)
	}
	if after.NumPending != 0 || after.NumAckPending != 0 {
		t.Fatalf("consumer still holds work: %d pending, %d unacknowledged",
			after.NumPending, after.NumAckPending)
	}
	if after.AckFloor.Stream < 2 {
		t.Fatalf("consumer ack floor = %d, want at least the two recovered facts",
			after.AckFloor.Stream)
	}
}
