//go:build integration

package nats //nolint:testpackage // Tests exercise package-private consumer lifecycle.

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// Both Fact families must reach admission with their mapped evidence intact.
func TestDeviceFactConsumerAdmitsBothFactFamilies(t *testing.T) {
	t.Parallel()
	js := startDeviceFactServer(t)
	validator := testValidator(t)
	receiver := newFakeDeviceFactReceiver()
	_, consumer := startDeviceFactConsumer(t, js, receiver)

	publishDeviceFact(t, js, observationWire(t, validator, testFactOneID))
	publishDeviceFact(t, js, entityEventFactMessage(t, validator, defaultEntityEventFactInput()))

	facts := receiver.waitForCall(t, 2)
	assertObservationFact(t, facts[0], testFactOneID, testObservationID, testEntityAID)
	assertEntityEventFact(t, facts[1], testFactTwoID, testEntityEventID, testEntityAID)
	waitForConsumerInfo(t, consumer, func(info *jetstream.ConsumerInfo) bool {
		return info.AckFloor.Stream == 2 && info.NumAckPending == 0
	})
}

// First provisioning must start at the stream tail, not replay retained Facts.
func TestDeviceFactConsumerStartsAtStreamTailOnFirstProvision(t *testing.T) {
	t.Parallel()
	js := startDeviceFactServer(t)
	validator := testValidator(t)
	publishDeviceFact(t, js, observationWire(t, validator, testFactOneID))

	receiver := newFakeDeviceFactReceiver()
	_, consumer := startDeviceFactConsumer(t, js, receiver)
	waitForConsumerInfo(t, consumer, func(info *jetstream.ConsumerInfo) bool {
		return info.Config.DeliverPolicy == jetstream.DeliverNewPolicy && info.NumPending == 0
	})

	publishDeviceFact(t, js, observationWire(t, validator, testFactTwoID))
	facts := receiver.waitForCall(t, 1)
	if facts[0].(automations.ObservationFact).FactID != devices.DeviceFactID(testFactTwoID) {
		t.Fatalf("delivered fact %q, want only the fact published after the tail",
			facts[0].(automations.ObservationFact).FactID)
	}
	if count := receiver.callCount(); count != 1 {
		t.Fatalf("admitted %d facts, want only the post-tail fact", count)
	}
}

// Restart must resume unacknowledged Facts without replaying acknowledged ones.
func TestDeviceFactConsumerResumesAcknowledgeFloorAfterRestart(t *testing.T) {
	t.Parallel()
	js := startDeviceFactServer(t)
	validator := testValidator(t)
	receiver := newFakeDeviceFactReceiver()

	first, firstBroker := startDeviceFactConsumer(t, js, receiver)
	publishDeviceFact(t, js, observationWire(t, validator, testFactOneID))
	receiver.waitForCall(t, 1)
	waitForConsumerInfo(t, firstBroker, func(info *jetstream.ConsumerInfo) bool {
		return info.AckFloor.Stream == 1 && info.NumAckPending == 0
	})
	if err := first.Drain(context.Background()); err != nil {
		t.Fatalf("drain first consumer: %v", err)
	}

	publishDeviceFact(t, js, observationWire(t, validator, testFactTwoID))
	_, secondBroker := startDeviceFactConsumer(t, js, receiver)
	facts := receiver.waitForCall(t, 2)
	if facts[1].(automations.ObservationFact).FactID != devices.DeviceFactID(testFactTwoID) {
		t.Fatalf("resumed fact %q, want only the unacknowledged fact",
			facts[1].(automations.ObservationFact).FactID)
	}
	waitForConsumerInfo(t, secondBroker, func(info *jetstream.ConsumerInfo) bool {
		return info.AckFloor.Stream == 2 && info.NumAckPending == 0
	})
}

// Transient admission failure must cause delayed redelivery, not acknowledgement.
func TestDeviceFactConsumerRedeliversTransientAdmissionFailure(t *testing.T) {
	t.Parallel()
	js := startDeviceFactServer(t)
	validator := testValidator(t)
	receiver := newFakeDeviceFactReceiver()
	receiver.failNext(1, errors.New("sqlite unavailable"))
	_, consumer := startDeviceFactConsumer(t, js, receiver)

	publishDeviceFact(t, js, observationWire(t, validator, testFactOneID))
	facts := receiver.waitForCall(t, 2)
	for index, fact := range facts {
		if fact.(automations.ObservationFact).FactID != devices.DeviceFactID(testFactOneID) {
			t.Fatalf(
				"delivery %d fact id = %q, want %q",
				index,
				fact.(automations.ObservationFact).FactID,
				testFactOneID,
			)
		}
	}
	waitForConsumerInfo(t, consumer, func(info *jetstream.ConsumerInfo) bool {
		return info.AckFloor.Stream == 1 && info.NumAckPending == 0
	})
}

// Malformed Facts must be terminated so later valid Facts can reach admission.
func TestDeviceFactConsumerTerminatesMalformedFactThroughBroker(t *testing.T) {
	t.Parallel()
	js := startDeviceFactServer(t)
	validator := testValidator(t)
	receiver := newFakeDeviceFactReceiver()
	_, consumer := startDeviceFactConsumer(t, js, receiver)

	publishDeviceFact(t, js, testDeviceFactMessage{
		subject:   rawDeviceFactSubject(testEntityAID, "observation", "applied"),
		messageID: testFactOneID,
		payload:   []byte(`{"id":`),
	})
	publishDeviceFact(t, js, observationWire(t, validator, testFactTwoID))
	facts := receiver.waitForCall(t, 1)
	if facts[0].(automations.ObservationFact).FactID != devices.DeviceFactID(testFactTwoID) {
		t.Fatalf("admitted fact %q, want only the valid fact", facts[0].(automations.ObservationFact).FactID)
	}
	waitForConsumerInfo(t, consumer, func(info *jetstream.ConsumerInfo) bool {
		return info.NumAckPending == 0 && info.NumPending == 0 && receiver.callCount() == 1
	})
}

// Drain must stop admission and clear consumer activity.
func TestDeviceFactConsumerDrainStopsDelivery(t *testing.T) {
	t.Parallel()
	js := startDeviceFactServer(t)
	validator := testValidator(t)
	receiver := newFakeDeviceFactReceiver()
	running, consumer := startDeviceFactConsumer(t, js, receiver)

	publishDeviceFact(t, js, observationWire(t, validator, testFactOneID))
	receiver.waitForCall(t, 1)
	waitForConsumerInfo(t, consumer, func(info *jetstream.ConsumerInfo) bool {
		return info.AckFloor.Stream == 1 && info.NumAckPending == 0
	})
	if !running.Active() {
		t.Fatal("a live consumer reports itself inactive")
	}
	drainDeviceFactConsumer(t, running)
	if running.Active() {
		t.Fatal("a drained consumer still reports itself active")
	}
	select {
	case <-running.Closed():
	default:
		t.Fatal("a drained consumer did not report itself closed")
	}

	publishDeviceFact(t, js, observationWire(t, validator, testFactTwoID))
	waitForConsumerInfo(t, consumer, func(info *jetstream.ConsumerInfo) bool {
		return info.NumPending == 1 && info.NumAckPending == 0
	})
	if count := receiver.callCount(); count != 1 {
		t.Fatalf("a drained consumer admitted %d facts, want only the pre-drain fact", count)
	}
}

// The callback must wait for admission before acknowledging or admitting the next Fact.
func TestDeviceFactConsumerAdmitsSynchronously(t *testing.T) {
	t.Parallel()
	js := startDeviceFactServer(t)
	validator := testValidator(t)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	entered := make(chan struct{}, 1)
	receiver := newFakeDeviceFactReceiver()
	receiver.onReceive = func(_ context.Context, fact automations.DeviceFact) {
		observation, ok := fact.(automations.ObservationFact)
		if !ok || observation.FactID != devices.DeviceFactID(testFactOneID) {
			return
		}
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
	}
	_, consumer := startDeviceFactConsumer(t, js, receiver)

	publishDeviceFact(t, js, observationWire(t, validator, testFactOneID))
	select {
	case <-entered:
	case <-time.After(testLiveness):
		t.Fatal("the first fact never reached admission")
	}
	publishDeviceFact(t, js, observationWire(t, validator, testFactTwoID))
	waitForConsumerInfo(t, consumer, func(info *jetstream.ConsumerInfo) bool {
		return info.NumAckPending == 1 && info.NumPending == 1
	})
	if count := receiver.callCount(); count != 1 {
		t.Fatalf("admitted %d facts while the first was blocked, want 1", count)
	}

	unblock()
	facts := receiver.waitForCall(t, 2)
	if facts[1].(automations.ObservationFact).FactID != devices.DeviceFactID(testFactTwoID) {
		t.Fatalf("second fact id = %q, want %q", facts[1].(automations.ObservationFact).FactID, testFactTwoID)
	}
}
