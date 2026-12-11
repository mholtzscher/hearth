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
	"github.com/mholtzscher/hearth/internal/process/lifecycle"
)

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
		return readinessError{code: "dependencies_uninitialized"}
	}
	for _, worker := range readiness.automationWorkers {
		if worker == nil {
			return readinessError{code: "automation_scheduler_uninitialized"}
		}
		select {
		case <-worker.Closed():
			return readinessError{code: "automation_scheduler_inactive"}
		default:
		}
	}
	if err := readiness.database.PingContext(ctx); err != nil {
		// Keep the cause: a caller's deadline is its own reason, not proof
		// SQLite is unavailable. The wrapped error stays private.
		return readinessError{code: "sqlite_unavailable", err: err}
	}
	if !readiness.connection.IsConnected() {
		return readinessError{code: "nats_disconnected"}
	}
	// Stream compatibility is independent of backlog or subscribers. Only public
	// readiness considers the relay's current delivery/lifecycle state.
	if err := devicesnats.ValidateDeviceFactStream(ctx, readiness.jetstream); err != nil {
		return readinessError{code: "device_fact_stream_invalid", err: err}
	}
	if delivery && (!readiness.relay.Active() || readiness.relay.Fault() != nil) {
		return readinessError{code: "device_fact_relay_unavailable"}
	}
	if err := devicesnats.ValidateObservationResources(ctx, readiness.jetstream); err != nil {
		return readinessError{code: "observation_resources_invalid", err: err}
	}
	// Entity Event resources are validated for configuration compatibility and
	// current consumption, never for backlog: an empty page of unread history
	// is not a readiness failure and readiness never gates ingestion.
	if err := devicesnats.ValidateEntityEventResources(ctx, readiness.jetstream); err != nil {
		return readinessError{code: "entity_event_resources_invalid", err: err}
	}
	if !readiness.observationConsumer.Active() {
		return readinessError{code: "observation_consumer_inactive"}
	}
	if !readiness.entityEventConsumer.Active() {
		return readinessError{code: "entity_event_consumer_inactive"}
	}
	// The automations-owned Device Fact consumer is validated against its exact
	// broker configuration and live consumption. Its backlog is never a
	// readiness failure: automatic admission recovers what the stream retained.
	if err := automationsnats.ValidateDeviceFactConsumer(
		ctx, readiness.jetstream, devicesnats.DeviceFactStreamName,
	); err != nil {
		return readinessError{code: "automation_consumer_invalid", err: err}
	}
	if !readiness.automationConsumer.Active() {
		return readinessError{code: "automation_consumer_inactive"}
	}
	return nil
}

// readinessError names why Core is not ready with a fixed code, so readiness
// metrics can say which dependency failed without exposing error text. The
// wrapped cause, when present, stays private.
type readinessError struct {
	code string
	err  error
}

func (fault readinessError) Error() string {
	return "core not ready: " + fault.code
}

func (fault readinessError) Unwrap() error { return fault.err }

// readinessReason returns the fixed code of a readiness failure, or
// "unknown" for an error the check did not classify. A check that ran out of
// its caller's budget reports readiness_timeout, because that says nothing
// about the dependency it was reading.
func readinessReason(err error) string {
	fault, ok := errors.AsType[readinessError](err)
	if !ok {
		return "unknown"
	}
	if errors.Is(fault.err, context.DeadlineExceeded) {
		return "readiness_timeout"
	}
	return fault.code
}
