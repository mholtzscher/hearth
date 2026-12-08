package hearthd

import (
	"context"
	"database/sql"
	"errors"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	automationsnats "github.com/mholtzscher/hearth/internal/modules/automations/nats"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
	platformnats "github.com/mholtzscher/hearth/internal/platform/nats"
	"github.com/mholtzscher/hearth/internal/processkit/lifecycle"
)

// ReadinessChecker reports whether the Core runtime can currently serve work.
type ReadinessChecker interface {
	Check(context.Context) error
}

// RuntimeReadiness checks Core infrastructure, resources, and consumer activity.
type RuntimeReadiness struct {
	database            *sql.DB
	connection          *natsgo.Conn
	jetstream           jetstream.JetStream
	observationConsumer *platformnats.Consumer
	entityEventConsumer *platformnats.Consumer
	relay               *devicesnats.DeviceFactRelay
	automationConsumer  automationActivity
	automationWorkers   []*lifecycle.WorkerHandle
}

// NewRuntimeReadiness assembles the readiness dependencies. One shared NATS
// connection carries every Core subscription and every Device Fact publication,
// so a Core process either has the broker or does not; readiness never requires
// a subscriber, a consumer Core does not own, or an empty backlog.
func NewRuntimeReadiness(
	database *sql.DB,
	connection *natsgo.Conn,
	js jetstream.JetStream,
	observationConsumer *platformnats.Consumer,
	entityEventConsumer *platformnats.Consumer,
	relay *devicesnats.DeviceFactRelay,
	automationConsumer automationActivity,
	automationWorkers ...*lifecycle.WorkerHandle,
) *RuntimeReadiness {
	readiness := &RuntimeReadiness{
		database: database, connection: connection, jetstream: js,
		observationConsumer: observationConsumer, entityEventConsumer: entityEventConsumer,
		relay: relay, automationConsumer: automationConsumer,
	}
	readiness.automationWorkers = automationWorkers
	return readiness
}

// Check verifies every dependency required for Core readiness in dependency order.
func (readiness *RuntimeReadiness) Check(ctx context.Context) error {
	return readiness.check(ctx, true)
}

// sourceReadiness excludes relay delivery state from canonical lease expiry.
// Public readiness still checks both publishers; a derived delivery failure must
// not prevent the supervisor from recording authoritative Adapter health.
type sourceReadiness struct{ runtime *RuntimeReadiness }

func (readiness sourceReadiness) Check(ctx context.Context) error {
	return readiness.runtime.check(ctx, false)
}

func (readiness *RuntimeReadiness) check(ctx context.Context, delivery bool) error {
	if readiness == nil || readiness.database == nil || readiness.connection == nil ||
		readiness.jetstream == nil || readiness.relay == nil || readiness.automationConsumer == nil {
		return errors.New("runtime dependencies are not initialized")
	}
	for _, worker := range readiness.automationWorkers {
		if worker == nil {
			return errors.New("automation scheduler is not initialized")
		}
		select {
		case <-worker.Closed():
			return errors.New("automation scheduler is inactive")
		default:
		}
	}
	if err := readiness.database.PingContext(ctx); err != nil {
		return errors.New("SQLite is unavailable")
	}
	if !readiness.connection.IsConnected() {
		return errors.New("NATS is disconnected")
	}
	// Stream compatibility is independent of backlog or subscribers. Only public
	// readiness considers the relay's current delivery/lifecycle state.
	if err := devicesnats.ValidateDeviceFactStream(ctx, readiness.jetstream); err != nil {
		return err
	}
	if delivery && (!readiness.relay.Active() || readiness.relay.Fault() != nil) {
		return errors.New("device fact relay is unavailable")
	}
	if err := devicesnats.ValidateObservationResources(ctx, readiness.jetstream); err != nil {
		return err
	}
	// Entity Event resources are validated for configuration compatibility and
	// current consumption, never for backlog: an empty page of unread history
	// is not a readiness failure and readiness never gates ingestion.
	if err := devicesnats.ValidateEntityEventResources(ctx, readiness.jetstream); err != nil {
		return err
	}
	if !readiness.observationConsumer.Active() {
		return errors.New("observation consumer is inactive")
	}
	if !readiness.entityEventConsumer.Active() {
		return errors.New("entity event consumer is inactive")
	}
	// The automations-owned Device Fact consumer is validated against its exact
	// broker configuration and live consumption. Its backlog is never a
	// readiness failure: automatic admission recovers what the stream retained.
	if err := automationsnats.ValidateDeviceFactConsumer(
		ctx, readiness.jetstream, devicesnats.DeviceFactStreamName,
	); err != nil {
		return err
	}
	if !readiness.automationConsumer.Active() {
		return errors.New("automation device fact consumer is inactive")
	}
	return nil
}
