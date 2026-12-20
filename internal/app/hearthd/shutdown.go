package hearthd

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	adaptersnats "github.com/mholtzscher/hearth/internal/modules/adapters/nats"
	"github.com/mholtzscher/hearth/internal/modules/agent"
	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
	notificationsnats "github.com/mholtzscher/hearth/internal/modules/notifications/nats"
	platformnats "github.com/mholtzscher/hearth/internal/platform/nats"
	"github.com/mholtzscher/hearth/internal/process/lifecycle"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
)

// registeredDrain is one started request/reply transport paired with the
// process.cleanup_failed stage its drain reports under.
type registeredDrain struct {
	stage string
	drain interface {
		Drain() error
		Close(context.Context) error
	}
}

// coreShutdown owns every started resource. Run calls it once on cancellation
// or error; nil fields represent resources that never started. Its explicit
// order keeps dependencies alive until admitted work finishes, joins the
// history pruning worker before SQLite closes, and keeps HTTP serving draining
// readiness until then. Cleanup continues after errors.
type coreShutdown struct {
	runContext                context.Context
	logger                    *slog.Logger
	readDatabase              *sql.DB
	database                  *sql.DB
	connection                *natsgo.Conn
	relay                     *devicesnats.DeviceFactRelay
	consumers                 *coreConsumers
	automationConsumers       *automationConsumers
	automationService         *automations.Service
	deviceService             *devices.Service
	agentService              *agent.Service
	notificationService       *notifications.Service
	notificationRegistrations *notificationsnats.RegistrationServer
	functionService           *adapters.FunctionService
	functionRegistrations     *adaptersnats.FunctionRegistrationServer
	cancelDependencies        context.CancelFunc
	historyPruneWorker        *lifecycle.WorkerHandle
	starterQuestionWorker     *lifecycle.WorkerHandle
	heldStateWorker           *lifecycle.WorkerHandle
	scheduleWorker            *lifecycle.WorkerHandle
	healthSupervisor          *healthSupervisor
	metrics                   metric.Registration
	runtimeIngress            *adaptersnats.SessionServer
	healthRelay               *adaptersnats.HealthRelay
	healthConsumer            *platformnats.Consumer
	cancelHealthCallbacks     context.CancelFunc
	server                    *http.Server
	httpShutdownTimeout       time.Duration
	transports                []registeredDrain
}

// run closes admission, joins work, then withdraws dependencies, returning the
// first cleanup error. Run's single defer is its only production caller.
func (shutdown *coreShutdown) run() error {
	var firstErr error
	// The shutdown span is a timing span that records each finished stage as an
	// event, so a slow drain shows which stage held it. Stage failures stay in
	// the cleanup log; the span never classifies them.
	_, span := otel.Tracer(coreTracerName).Start(shutdown.runContext, "core.shutdown", trace.WithNewRoot())
	defer span.End()
	fail := func(stage string, err error) {
		logCleanupFailure(shutdown.runContext, shutdown.logger, stage, err)
		span.AddEvent("core.shutdown_stage_completed", trace.WithAttributes(attribute.String("hearth.stage", stage)))
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if shutdown.scheduleWorker != nil {
		fail("stop_automation_schedule", shutdown.scheduleWorker.Stop(context.Background()))
	}
	if shutdown.heldStateWorker != nil {
		fail("stop_held_state_scheduler", shutdown.heldStateWorker.Stop(context.Background()))
	}
	if shutdown.automationConsumers != nil {
		shutdown.automationConsumers.close()
	}
	// Close admission before joining work: a drained worker must not be able to
	// admit new work, and a still-draining dependency must keep serving the
	// workers that already hold a reservation.
	shutdown.closeAdmissionAndJoinWorkers()
	if shutdown.functionRegistrations != nil {
		fail("drain_function_registration", shutdown.functionRegistrations.Drain())
		fail("close_function_registration", shutdown.functionRegistrations.Close(context.Background()))
	}
	// Canceling the dependency context closes the agent's MCP client and server
	// sessions: no joined turn can call a tool after this point.
	if shutdown.cancelDependencies != nil {
		shutdown.cancelDependencies()
	}
	fail("stop_history_pruning", shutdown.stopHistoryPruning())
	fail("stop_starter_questions", shutdown.stopStarterQuestions())
	if shutdown.healthSupervisor != nil {
		shutdown.healthSupervisor.Stop()
	}
	fail("unregister_metrics", shutdown.stopMetrics())
	shutdown.stopHealthDelivery(fail)
	if shutdown.server != nil {
		fail("shutdown_http", shutdown.stopHTTP())
	}
	if shutdown.consumers != nil {
		shutdown.consumers.close()
	}
	if shutdown.relay != nil {
		fail("drain_device_facts", shutdown.drainDeviceFacts())
	}
	for _, transport := range slices.Backward(shutdown.transports) {
		fail(transport.stage, transport.drain.Drain())
		// Drain is deliberately nonblocking. Join locally tracked callbacks even
		// when NATS already closed, before SQLite or other dependencies disappear.
		fail(transport.stage, transport.drain.Close(context.Background()))
	}
	if shutdown.notificationRegistrations != nil {
		fail("close_notification_registration", shutdown.notificationRegistrations.Close(context.Background()))
	}
	if shutdown.connection != nil {
		drainErr := shutdown.connection.Drain()
		if errors.Is(drainErr, natsgo.ErrConnectionClosed) {
			drainErr = nil
		}
		if drainErr != nil {
			drainErr = fmt.Errorf("drain NATS connection: %w", drainErr)
		}
		fail("drain_nats", drainErr)
		shutdown.connection.Close()
	}
	shutdown.closeDatabases(fail)
	return firstErr
}

func (shutdown *coreShutdown) closeDatabases(fail func(string, error)) {
	if shutdown.readDatabase != nil {
		fail("close_read_database", shutdown.readDatabase.Close())
	}
	if shutdown.database != nil {
		fail("close_database", shutdown.database.Close())
	}
}

// stopMetrics unregisters the state metrics, which read SQLite and JetStream,
// before either closes.
func (shutdown *coreShutdown) stopMetrics() error {
	if shutdown.metrics == nil {
		return nil
	}
	return shutdown.metrics.Unregister()
}

func (shutdown *coreShutdown) drainDeviceFacts() error {
	drainContext, cancelDrain := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelDrain()
	err := shutdown.relay.Drain(drainContext)
	// A deadline cancels but does not prove publication joined. Keep NATS and
	// SQLite alive until the worker actually returns.
	if err != nil {
		_ = shutdown.relay.Stop(context.Background())
	}
	return err
}

// stopHealthDelivery closes source admission before draining derived work. No
// timed-out wait permits dependency closure before actual worker completion.
func (shutdown *coreShutdown) stopHealthDelivery(fail func(string, error)) {
	if shutdown.runtimeIngress != nil {
		fail("drain_session_server", shutdown.runtimeIngress.Drain())
		fail("close_session_server", shutdown.runtimeIngress.Close(context.Background()))
	}
	if shutdown.healthRelay != nil {
		drainContext, cancelDrain := context.WithTimeout(context.Background(), shutdownTimeout)
		drainErr := shutdown.healthRelay.Drain(drainContext)
		cancelDrain()
		fail("drain_adapter_health", drainErr)
		if drainErr != nil {
			_ = shutdown.healthRelay.Stop(context.Background())
		}
	}
	if shutdown.healthConsumer != nil {
		drainContext, cancelDrain := context.WithTimeout(context.Background(), shutdownTimeout)
		drainErr := shutdown.healthConsumer.Drain(drainContext)
		cancelDrain()
		fail("drain_adapter_health_consumer", drainErr)
		if drainErr != nil {
			shutdown.healthConsumer.Stop()
			_ = shutdown.healthConsumer.Drain(context.Background())
		}
	}
	if shutdown.cancelHealthCallbacks != nil {
		shutdown.cancelHealthCallbacks()
	}
}

// closeAdmissionAndJoinWorkers closes every admission gate, then joins admitted
// work in dependency order. The agent drains first because one of its turns
// reaches Devices and Automations through the MCP catalog, so no turn may still
// be running when those modules begin to drain. Process cancellation is
// deliberately ignored: admitted work runs to its own deadline.
func (shutdown *coreShutdown) closeAdmissionAndJoinWorkers() {
	if shutdown.functionService != nil {
		shutdown.functionService.ClosePublicAdmission()
	}
	if shutdown.notificationService != nil {
		shutdown.notificationService.ClosePublicAdmission()
	}
	if shutdown.agentService != nil {
		shutdown.agentService.StopAdmission()
	}
	if shutdown.automationService != nil {
		shutdown.automationService.StopAdmission()
	}
	if shutdown.deviceService != nil {
		shutdown.deviceService.StopAdmission()
	}
	if shutdown.agentService != nil {
		_ = shutdown.agentService.Drain(context.Background())
	}
	// Join Automation Runs before Commands because their Steps depend on Commands.
	if shutdown.automationService != nil {
		_ = shutdown.automationService.Drain(context.Background())
	}
	// Reserved Function calls stay admissible until their Automation workers join.
	if shutdown.functionService != nil {
		_ = shutdown.functionService.Drain(context.Background())
	}
	// Reserved notification identities can still be sent by admitted Runs until
	// Automation drain completes. Join their evidence before withdrawing NATS/DB.
	if shutdown.notificationService != nil {
		_ = shutdown.notificationService.Drain(context.Background())
	}
	if shutdown.deviceService != nil {
		_ = shutdown.deviceService.Drain(context.Background())
	}
}

// stopHistoryPruning joins the retention worker before SQLite closes. Its
// context is already canceled by run, and Stop waits unbounded so no pruning
// transaction can be in flight once the database closes. A never-started worker
// is a no-op.
func (shutdown *coreShutdown) stopHistoryPruning() error {
	if shutdown.historyPruneWorker == nil {
		return nil
	}
	return shutdown.historyPruneWorker.Stop(context.Background())
}

// stopStarterQuestions joins the starter question worker before SQLite closes.
// Its context is already canceled by run, which also cancels an in-flight model
// call. A never-started or disabled worker is a no-op.
func (shutdown *coreShutdown) stopStarterQuestions() error {
	if shutdown.starterQuestionWorker == nil {
		return nil
	}
	return shutdown.starterQuestionWorker.Stop(context.Background())
}

// stopHTTP force-closes connections when graceful shutdown times out. An
// unfinished request can outlast the window while net/http waits for headers;
// timing out is expected and does not turn cancellation into a process failure.
func (shutdown *coreShutdown) stopHTTP() error {
	timeout := shutdown.httpShutdownTimeout
	if timeout <= 0 {
		timeout = shutdownTimeout
	}
	shutdownContext, cancelShutdown := context.WithTimeout(context.Background(), timeout)
	shutdownErr := shutdown.server.Shutdown(shutdownContext)
	cancelShutdown()
	if shutdownErr == nil {
		return nil
	}
	if errors.Is(shutdownErr, context.DeadlineExceeded) {
		_ = shutdown.server.Close()
		return nil
	}
	return failStage("shutdown_http", fmt.Errorf("shutdown HTTP: %w", shutdownErr))
}

// coreConsumers owns Observation and Entity Event consumers. Their callback
// context survives process and dependency cancellation so in-flight records can
// commit during drain. It is canceled only after both consumers drain or stop.
type coreConsumers struct {
	callbackContext context.Context
	cancelCallbacks context.CancelFunc
	observations    *platformnats.Consumer
	entityEvents    *platformnats.Consumer
}

// newCoreConsumers gives both consumers a context detached from parent cancellation.
func newCoreConsumers(parent context.Context) *coreConsumers {
	callbackContext, cancelCallbacks := context.WithCancel(context.WithoutCancel(parent))
	return &coreConsumers{callbackContext: callbackContext, cancelCallbacks: cancelCallbacks}
}

// startObservations subscribes the Observation consumer under the consumer
// lifecycle context, so its projector keeps a live context through shutdown.
func (consumers *coreConsumers) startObservations(
	durable jetstream.Consumer,
	validator *contractsv1.Validator,
	projector devicesnats.ObservationProjector,
	logger *slog.Logger,
) error {
	observations, err := devicesnats.StartObservationConsumer(
		consumers.callbackContext, durable, validator, projector, logger,
	)
	if err != nil {
		return err
	}
	consumers.observations = observations
	return nil
}

// startEntityEvents subscribes the Entity Event consumer under the same
// consumer lifecycle context as the Observation consumer.
func (consumers *coreConsumers) startEntityEvents(
	durable jetstream.Consumer,
	validator *contractsv1.Validator,
	recorder devicesnats.EntityEventRecorder,
	logger *slog.Logger,
) error {
	entityEvents, err := devicesnats.StartEntityEventConsumer(
		consumers.callbackContext, durable, validator, recorder, logger,
	)
	if err != nil {
		return err
	}
	consumers.entityEvents = entityEvents
	return nil
}

// drain stops Entity Events before Observations, skipping consumers that never started.
func (consumers *coreConsumers) drain() {
	if consumers.entityEvents != nil {
		drainConsumer(consumers.entityEvents)
	}
	if consumers.observations != nil {
		drainConsumer(consumers.observations)
	}
}

// close drains before canceling callbacks so in-flight records can commit.
func (consumers *coreConsumers) close() {
	consumers.drain()
	consumers.cancelCallbacks()
}

// drainConsumer bounds the wait, not the callbacks. Unacknowledged input stays
// in the stream for restart; Stop cannot interrupt an already-started drain.
func drainConsumer(consumer *platformnats.Consumer) {
	drainContext, cancelDrain := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelDrain()
	_ = consumer.Drain(drainContext)
}
