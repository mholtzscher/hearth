package hearthd

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	adaptersnats "github.com/mholtzscher/hearth/internal/modules/adapters/nats"
	adapterssqlite "github.com/mholtzscher/hearth/internal/modules/adapters/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/agent"
	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationsnats "github.com/mholtzscher/hearth/internal/modules/automations/nats"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/dashboards"
	dashboardssqlite "github.com/mholtzscher/hearth/internal/modules/dashboards/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
	devicessqlite "github.com/mholtzscher/hearth/internal/modules/devices/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/household"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
	notificationsnats "github.com/mholtzscher/hearth/internal/modules/notifications/nats"
	notificationssqlite "github.com/mholtzscher/hearth/internal/modules/notifications/sqlite"
	platformdb "github.com/mholtzscher/hearth/internal/platform/db"
	"github.com/mholtzscher/hearth/internal/platform/mcpapi"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
)

const (
	shutdownTimeout       = 5 * time.Second
	httpReadHeaderTimeout = 5 * time.Second
	natsReconnectWait     = 250 * time.Millisecond
)

// runStageError identifies the startup stage that failed without echoing
// configuration values or upstream connection details.
type runStageError struct {
	stage string
	err   error
}

func (err *runStageError) Error() string {
	return "hearthd stage " + err.stage + " failed: " + err.err.Error()
}

func (err *runStageError) Unwrap() error { return err.err }

// startAgentService builds the required household agent from the already-built
// MCP catalog, dialed over an in-memory transport, and native view authoring.
// It registers nothing; newHTTPHandler owns every route. A missing secret, a
// catalog problem, or an unusable model configuration fails startup loudly
// instead of serving a tool-less or credential-less agent.
func startAgentService(
	ctx context.Context,
	config Config,
	mcpServer *mcpapi.Server,
	viewAuthoring agent.ViewAuthoring,
	householdDigest agent.HouseholdDigestReader,
	database *sql.DB,
	logger *slog.Logger,
) (*agent.Service, error) {
	apiKey, keyErr := config.LoadAgentAPIKey()
	if keyErr != nil {
		return nil, keyErr
	}
	agentTools, err := agent.MCPTools(ctx, mcpServer)
	if err != nil {
		return nil, err
	}
	return agent.NewService(ctx, agent.Config{
		DB:            database,
		Tools:         agentTools,
		ViewAuthoring: viewAuthoring,
		Model: agent.ModelConfig{
			Provider:        config.Agent.Provider.Effective(),
			APIKey:          apiKey,
			Model:           config.EffectiveAgentModel(),
			BaseURL:         config.Agent.BaseURL,
			ReasoningEffort: config.Agent.ReasoningEffort,
			ServiceTier:     config.Agent.ServiceTier,
		},
		ChatModel:       config.Agent.ChatModel,
		MaxIterations:   config.Agent.MaxIterations,
		Retention:       config.EffectiveAgentHistoryRetention(),
		Logger:          logger,
		HouseholdDigest: householdDigest,
		TurnTimeout:     config.EffectiveAgentTurnTimeout(),
	})
}

// ErrorStage reports the failed startup stage carried by err, or "run" when
// the error carries no stage. Executables use it for the process.failed stage
// field without logging the underlying error text.
func ErrorStage(err error) string {
	if stageErr, ok := errors.AsType[*runStageError](err); ok {
		return stageErr.stage
	}
	return "run"
}

func failStage(stage string, err error) error {
	if err == nil {
		return nil
	}
	return &runStageError{stage: stage, err: err}
}

func Run(
	ctx context.Context,
	config Config,
	logger *slog.Logger,
) error {
	return runWithOptions(ctx, config, logger, runOptions{})
}

// RunOnListener runs Core like Run but serves HTTP on an already-bound
// listener, which it owns and closes. Embedders such as the evaluation worker
// use it to run several isolated Cores on ephemeral ports.
func RunOnListener(ctx context.Context, config Config, logger *slog.Logger, listener net.Listener) error {
	return runWithOptions(ctx, config, logger, runOptions{httpListener: listener})
}

// runOptions supplies per-instance lifecycle dependencies for process tests.
// Run uses the configured address and the production shutdown deadline.
type runOptions struct {
	httpListener        net.Listener
	httpShutdownTimeout time.Duration
}

//nolint:funlen,gocognit,gocyclo,cyclop // Linear startup keeps dependency order explicit.
func runWithOptions(
	ctx context.Context,
	config Config,
	logger *slog.Logger,
	options runOptions,
) (runErr error) {
	// The startup span records each stage as an event and ends once Core
	// serves HTTP. It stays out of ctx: workers started here must not become
	// its children.
	_, startup := otel.Tracer(coreTracerName).Start(ctx, "core.startup", trace.WithNewRoot())
	defer func() { endStartupSpan(startup, runErr) }()
	// Take ownership before validation so even early startup failures release
	// a listener supplied by the caller.
	if options.httpListener != nil {
		defer func() { _ = options.httpListener.Close() }()
	}
	if err := config.Validate(); err != nil {
		return failStage("validate_config", err)
	}
	householdLocation, locationErr := config.LoadHouseholdTimezone()
	if locationErr != nil {
		return failStage("load_household_timezone", locationErr)
	}
	// Validate already rejected unknown values; empty selects metric.
	unitSystem, _ := household.ParseUnitSystem(config.HouseholdUnitSystem)
	householdSettings := household.Settings{Timezone: config.HouseholdTimezone, UnitSystem: unitSystem}
	if logger == nil {
		logger = slog.Default()
	}
	processLogger := logger.With(slog.String("component", "process"))
	coreLogger := logger.With(slog.String("component", "core"))
	devicesLogger := logger.With(slog.String("component", "devices"))
	automationsLogger := logger.With(slog.String("component", "automations"))
	agentLogger := logger.With(slog.String("component", "agent"))
	natsLogger := logger.With(slog.String("component", "nats"))
	shutdown := &coreShutdown{
		runContext: ctx, logger: processLogger, httpShutdownTimeout: options.httpShutdownTimeout,
	}
	// Register resources as they start so this defer also handles partial startup.
	// Preserve the original failure; shutdown logs any cleanup failures.
	defer func() {
		if shutdownErr := shutdown.run(); shutdownErr != nil && runErr == nil {
			runErr = shutdownErr
		}
	}()
	catalog, catalogErr := devices.NewBuiltinTypeCatalog()
	if catalogErr != nil {
		return failStage("load_type_catalog", catalogErr)
	}
	database, openErr := platformdb.Open(ctx, config.SQLitePath)
	if openErr != nil {
		return failStage("open_database", openErr)
	}
	shutdown.database = database
	if err := platformdb.Migrate(ctx, database); err != nil {
		return failStage("migrate_database", err)
	}
	logStartupStage(ctx, coreLogger, startup, "database_migrated")
	repository := devicessqlite.NewDeviceRepository(database, catalog)
	adapterRepository := adapterssqlite.NewAdapterRepository(database)
	adapterService := adapters.NewService(adapterssqlite.AdapterStores(adapterRepository), adapters.Dependencies{
		Logger: logger.With(slog.String("component", "adapters")),
		// Retirement's ownership count reads Devices-owned tables through Devices' repository.
		Ownership: repository,
	})
	startupTime := time.Now().UTC()
	// Interrupted records are committed before either transport opens; their
	// Command history is authoritative and no Device Fact is published for Core's
	// own startup interruption.
	if err := repository.InterruptActiveCommands(ctx, startupTime); err != nil {
		return failStage("interrupt_commands", fmt.Errorf("interrupt active commands: %w", err))
	}
	logStartupStage(ctx, coreLogger, startup, "active_commands_interrupted")
	// Interrupt Automation Runs before opening transports, so stale Runs cannot
	// advance. The service is constructed later; recovery needs only the repository.
	automationRepository := automationssqlite.NewAutomationRepository(
		database, automations.Dependencies{},
	)
	if err := automationRepository.ResetPendingHeldStates(ctx); err != nil {
		return failStage("reset_held_states", fmt.Errorf("reset pending held states: %w", err))
	}
	if err := automationRepository.InterruptActiveRuns(
		ctx, startupTime, automations.FailureCoreRestarted,
	); err != nil {
		return failStage("interrupt_automations", fmt.Errorf("interrupt active automation runs: %w", err))
	}
	automationsLogger.WarnContext(ctx, "automation runs interrupted",
		slog.String("event", "automation.run_interrupted"),
		slog.String("reason", automations.FailureCoreRestarted),
	)
	logStartupStage(ctx, coreLogger, startup, "active_automation_runs_interrupted")

	connection, connectErr := connectCoreNATS(ctx, config.NATSURL, natsLogger)
	if connectErr != nil {
		return mapStartupCancellation(ctx, connectErr)
	}
	shutdown.connection = connection
	validator, compileErr := contractsv1.Compile()
	if compileErr != nil {
		return failStage("compile_schemas", fmt.Errorf("compile wire schemas: %w", compileErr))
	}
	js, jetStreamErr := jetstream.New(connection)
	if jetStreamErr != nil {
		return failStage(
			"provision_jetstream",
			fmt.Errorf("create JetStream client: %w", jetStreamErr),
		)
	}
	// The Device Fact stream is provisioned and validated before the relay and
	// before any transport that can commit a fact, so a wrong stream
	// configuration fails startup instead of accepting evidence that nothing can
	// publish durably.
	if streamErr := devicesnats.ProvisionDeviceFactStream(ctx, js); streamErr != nil {
		return mapStartupCancellation(ctx, failStage("provision_jetstream", streamErr))
	}
	if streamErr := adaptersnats.ProvisionHealthStream(ctx, js); streamErr != nil {
		return mapStartupCancellation(ctx, failStage("provision_adapter_health", streamErr))
	}
	healthDurable, healthProvisionErr := devicesnats.ProvisionAdapterHealthConsumer(
		ctx,
		js,
		adaptersnats.HealthStreamName,
	)
	if healthProvisionErr != nil {
		return mapStartupCancellation(ctx, failStage("provision_adapter_health", healthProvisionErr))
	}
	if syncErr := adapterRepository.QueueCurrentHealthSnapshots(ctx, time.Now().UTC()); syncErr != nil {
		return mapStartupCancellation(ctx, failStage("bootstrap_adapter_health", syncErr))
	}
	healthRelay, healthRelayErr := adaptersnats.StartHealthRelay(js, adapterRepository, validator, natsLogger)
	if healthRelayErr != nil {
		return failStage("start_adapter_health", healthRelayErr)
	}
	shutdown.healthRelay = healthRelay
	// Start the outbox relay before fact producers. At shutdown it drains after
	// the consumers, while NATS and SQLite are still available.
	relay, relayErr := devicesnats.StartDeviceFactRelay(js, repository, validator, natsLogger)
	if relayErr != nil {
		return failStage("start_device_facts", relayErr)
	}
	shutdown.relay = relay
	commandSender := devicesnats.NewCommandSender(connection, validator)
	deviceStores := devicessqlite.DeviceStores(repository)
	deviceStores.AdapterReads = adapterService
	service := devices.NewService(
		deviceStores,
		commandSender,
		catalog,
		devices.Dependencies{
			Logger:      devicesLogger,
			DeviceFacts: relay,
			// Retention policy is injected once here; the shared history pruning
			// worker calls PruneHistory with a sweep time and no window.
			ObservationRetention: config.EffectiveObservationRetention(),
		},
	)
	shutdown.deviceService = service
	healthContext, cancelHealthCallbacks := context.WithCancel(context.WithoutCancel(ctx))
	shutdown.cancelHealthCallbacks = cancelHealthCallbacks
	healthConsumer, healthConsumerErr := devicesnats.StartAdapterHealthConsumer(
		healthContext,
		healthDurable,
		validator,
		service,
		natsLogger,
	)
	if healthConsumerErr != nil {
		return failStage("start_adapter_health_consumer", healthConsumerErr)
	}
	shutdown.healthConsumer = healthConsumer
	// Notification recovery commits before either public transport opens. It
	// never resends interrupted attempts. Later write failures affect only their
	// own attempts, not module admission or shared dependency readiness.
	notificationService, notificationErr := notifications.NewService(ctx,
		notificationssqlite.NewRepository(database), notificationsnats.NewSender(connection, validator))
	if notificationErr != nil {
		return mapStartupCancellation(ctx, failStage("recover_notifications", notificationErr))
	}
	shutdown.notificationService = notificationService
	functionService, functionErr := adapters.NewFunctionService(
		ctx,
		adapterRepository,
		adaptersnats.NewFunctionInvoker(connection, validator),
	)
	if functionErr != nil {
		return mapStartupCancellation(ctx, failStage("recover_adapter_functions", functionErr))
	}
	shutdown.functionService = functionService
	// The devices service implements the read-only devices-facing seam the
	// automations module consumes, so construction order is devices first.
	automationService := automations.NewService(
		automationRepository,
		service,
		automations.Dependencies{
			Functions:          functionService,
			Notifications:      notificationService,
			Logger:             automationsLogger,
			HistoryRetention:   config.EffectiveAutomationHistoryRetention(),
			HeldStateStartupAt: startupTime,
			HouseholdLocation:  householdLocation,
		},
	)
	shutdown.automationService = automationService
	durable, provisionErr := devicesnats.ProvisionObservationResources(ctx, js)
	if provisionErr != nil {
		return mapStartupCancellation(ctx, failStage("provision_jetstream", provisionErr))
	}
	// Both durable resources are provisioned and validated before any
	// transport starts, so a configured stream or consumer mismatch fails
	// startup instead of accepting traffic it cannot record.
	entityEventConsumer, entityEventProvisionErr := devicesnats.ProvisionEntityEventResources(ctx, js)
	if entityEventProvisionErr != nil {
		return mapStartupCancellation(ctx, failStage("provision_jetstream", entityEventProvisionErr))
	}
	// The automation consumer rides the Device Fact stream, which devices owns.
	// Provisioning validates the exact live configuration before any transport
	// starts, so a mismatched durable consumer fails startup instead of
	// admitting facts under unexpected delivery semantics.
	automationDurable, automationProvisionErr := automationsnats.ProvisionDeviceFactConsumer(
		ctx, js, devicesnats.DeviceFactStreamName,
	)
	if automationProvisionErr != nil {
		return mapStartupCancellation(ctx, failStage("provision_jetstream", automationProvisionErr))
	}
	logStartupStage(ctx, coreLogger, startup, "jetstream_provisioned")
	// Keep Command dependencies alive until admitted workers finish. Consumers
	// own separate contexts because their callbacks drain after these
	// dependencies. The agent's MCP client and server sessions ride this context
	// too, so they close after the agent drains and before SQLite closes.
	dependencyContext, cancelDependencies := context.WithCancel(context.WithoutCancel(ctx))
	shutdown.cancelDependencies = cancelDependencies
	// Build the MCP catalog first, then the required agent from it, then HTTP:
	// the agent bridges the shared catalog and takes private view authoring
	// directly from Dashboards.
	dashboardService := dashboards.NewService(
		dashboardssqlite.NewRepository(database), service, service,
		dashboards.WithDisplayUnits(newDevicesPresenter(householdSettings)),
	)
	mcpServer := newMCPServer(
		service,
		automationService,
		notificationService,
		adapterService,
		functionService,
		coreLogger,
		newDevicesPresenter(householdSettings),
	)
	// Without a digest reader the agent reports starter questions as off, so a
	// manual refresh is refused as well as the schedule.
	var householdDigest agent.HouseholdDigestReader
	if config.StarterQuestionsEnabled() {
		householdDigest = newHouseholdDigestReader(service, automationService, householdSettings, householdLocation)
	}
	agentService, agentErr := startAgentService(
		dependencyContext, config, mcpServer, dashboardService, householdDigest, database, agentLogger,
	)
	if agentErr != nil {
		return mapStartupCancellation(ctx, failStage("start_agent", agentErr))
	}
	shutdown.agentService = agentService
	logStartupStage(ctx, coreLogger, startup, "agent_started")
	// Startup recovery has already interrupted stale Commands and Runs, so the
	// shared retention worker can start. Its first pass runs inside the worker,
	// not before readiness or serving, and later passes run hourly until
	// shutdown joins the worker before SQLite closes.
	shutdown.historyPruneWorker = startHistoryPruning(
		dependencyContext, coreLogger, service, automationService, agentService, notificationService, functionService,
	)
	// Starter questions send a household digest to the model provider on a
	// schedule; operators can turn them off.
	if config.StarterQuestionsEnabled() {
		shutdown.starterQuestionWorker = startStarterQuestionRefresh(
			dependencyContext, agentLogger, agentService, config.EffectiveStarterQuestionRefreshInterval(),
		)
	}
	shutdown.heldStateWorker = startHeldStateScheduling(
		dependencyContext, automationsLogger, automationService, nil, nil,
	)
	scheduleWorker, scheduleErr := startScheduleScheduling(
		dependencyContext, coreLogger, automationService, nil, nil,
	)
	if scheduleErr != nil {
		return mapStartupCancellation(ctx, failStage("start_automation_schedule", scheduleErr))
	}
	shutdown.scheduleWorker = scheduleWorker
	consumers := newCoreConsumers(ctx)
	shutdown.consumers = consumers
	// Start automatic admission before inbound Fact producers. A new consumer
	// starts at the tail; an existing one resumes its durable acknowledgement floor.
	automationFactConsumers := newAutomationConsumers(ctx, automationsLogger)
	shutdown.automationConsumers = automationFactConsumers
	sessions, sessionErr := adaptersnats.StartSessionServer(
		connection,
		validator,
		adapterService,
		adapterService,
		natsLogger,
	)
	if sessionErr != nil {
		return failStage("start_transports", sessionErr)
	}
	shutdown.runtimeIngress = sessions
	notificationRegistrations, notificationRegistrationErr := notificationsnats.StartRegistrationServer(
		connection, validator, notificationService, natsLogger,
	)
	if notificationRegistrationErr != nil {
		return failStage("start_transports", notificationRegistrationErr)
	}
	shutdown.notificationRegistrations = notificationRegistrations
	functionRegistrations, functionRegistrationErr := adaptersnats.StartFunctionRegistrationServer(
		connection,
		validator,
		functionService,
		natsLogger,
	)
	if functionRegistrationErr != nil {
		return failStage("start_transports", functionRegistrationErr)
	}
	shutdown.functionRegistrations = functionRegistrations
	availability, availabilityErr := devicesnats.StartEntityAvailabilityServer(
		connection, validator, service, natsLogger,
	)
	if availabilityErr != nil {
		return failStage("start_transports", availabilityErr)
	}
	shutdown.transports = append(shutdown.transports, registeredDrain{
		stage: "drain_availability_server", drain: availability,
	})
	registrations, registrationErr := devicesnats.StartRegistrationServer(connection, validator, service, natsLogger)
	if registrationErr != nil {
		return failStage("start_transports", registrationErr)
	}
	shutdown.transports = append(shutdown.transports, registeredDrain{
		stage: "drain_registration_server", drain: registrations,
	})
	ownedMappings, ownedMappingsErr := devicesnats.StartOwnedMappingsServer(
		connection, validator, service, natsLogger,
	)
	if ownedMappingsErr != nil {
		return failStage("start_transports", ownedMappingsErr)
	}
	shutdown.transports = append(shutdown.transports, registeredDrain{
		stage: "drain_owned_mappings_server", drain: ownedMappings,
	})
	enablement, enablementErr := devicesnats.StartEntityEnablementServer(connection, validator, service, natsLogger)
	if enablementErr != nil {
		return failStage("start_transports", enablementErr)
	}
	shutdown.transports = append(shutdown.transports, registeredDrain{
		stage: "drain_enablement_server", drain: enablement,
	})
	logStartupStage(ctx, coreLogger, startup, "nats_servers_started")
	if automationErr := automationFactConsumers.start(
		automationDurable,
		automationService,
		validator,
	); automationErr != nil {
		return mapStartupCancellation(ctx, failStage("start_automation_consumer", automationErr))
	}
	logStartupStage(ctx, coreLogger, startup, "automation_consumer_started")
	if observationErr := consumers.startObservations(
		durable,
		validator,
		service,
		natsLogger,
	); observationErr != nil {
		return mapStartupCancellation(ctx, failStage("start_observation_consumer", observationErr))
	}
	logStartupStage(ctx, coreLogger, startup, "observation_consumer_started")
	// Entity Events stop before the observation consumer, the NATS connection,
	// and SQLite, so a report is never committed after its dependencies close.
	// Unprocessed or unacknowledged events stay in the stream for the next Core
	// process.
	if entityEventErr := consumers.startEntityEvents(
		entityEventConsumer,
		validator,
		service,
		natsLogger,
	); entityEventErr != nil {
		return mapStartupCancellation(ctx, failStage("start_entity_event_consumer", entityEventErr))
	}
	logStartupStage(ctx, coreLogger, startup, "entity_event_consumer_started")

	readiness := NewRuntimeReadiness(
		database, connection, js,
		consumers.observations, consumers.entityEvents, relay,
		automationFactConsumers,
		shutdown.heldStateWorker,
		shutdown.scheduleWorker,
	)
	healthSupervisor := startHealthSupervisor(
		dependencyContext,
		sourceReadiness{runtime: readiness},
		adapterService,
		coreLogger,
	)
	shutdown.healthSupervisor = healthSupervisor
	publicReadiness := &healthProjectionReadiness{
		base:      readiness,
		jetstream: js,
		relay:     healthRelay,
		consumer:  healthConsumer,
	}
	metricsRegistration, metricsErr := registerCoreMetrics(coreMetricSources{
		deviceFacts:   repository.DeviceFactBacklog,
		healthUpdates: adapterRepository.HealthUpdateBacklog,
		jetstream:     js,
		readiness:     publicReadiness,
		adapters:      adapterService,
		now:           time.Now,
	})
	if metricsErr != nil {
		return failStage("register_metrics", metricsErr)
	}
	shutdown.metrics = metricsRegistration
	handler, _ := newHTTPHandler(
		logger,
		service,
		automationService,
		notificationService,
		adapterService,
		functionService,
		agentService,
		publicReadiness,
		service,
		automationService,
		functionService,
		mcpServer,
		dashboardService, householdSettings,
	)
	return serveHTTP(ctx, config, shutdown, handler, coreLogger, options.httpListener, startup)
}

// serveHTTP binds the configured address, serves the assembled handler, and
// returns when the process context is canceled or the server stops. Binding
// explicitly keeps http_listening truthful: a bind failure never produces that
// event. Deferred shutdown keeps HTTP serving draining readiness until workers
// finish, so cancellation is a clean stop rather than a staged failure.
// Serving ends the startup span.
func serveHTTP(
	ctx context.Context,
	config Config,
	shutdown *coreShutdown,
	handler http.Handler,
	logger *slog.Logger,
	listener net.Listener,
	startup trace.Span,
) error {
	if listener == nil {
		var listenErr error
		listener, listenErr = (&net.ListenConfig{}).Listen(ctx, "tcp", config.HTTPAddr)
		if listenErr != nil {
			return failStage("http_listen", listenErr)
		}
	}
	logger.InfoContext(
		ctx,
		"core HTTP listening",
		slog.String("event", "core.http_listening"),
		slog.String("http_addr", listener.Addr().String()),
	)
	server := &http.Server{Handler: handler, ReadHeaderTimeout: httpReadHeaderTimeout}
	shutdown.server = server
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.Serve(listener)
	}()
	startup.End()

	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return failStage("serve_http", fmt.Errorf("serve HTTP: %w", err))
		}
		return nil
	case <-shutdown.heldStateWorker.Closed():
		workerErr := shutdown.heldStateWorker.Wait(context.Background())
		if workerErr == nil {
			workerErr = errors.New("held-state scheduler stopped unexpectedly")
		}
		return failStage("held_state_scheduler", workerErr)
	case <-shutdown.scheduleWorker.Closed():
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		workerErr := shutdown.scheduleWorker.Wait(context.Background())
		if workerErr == nil {
			workerErr = errors.New("automation schedule worker stopped unexpectedly")
		}
		return failStage("automation_schedule", workerErr)
	case <-ctx.Done():
		return nil
	}
}

// endStartupSpan marks a startup that failed before serving with its stage as
// error.type and ends the span. After Core serves, the span has already ended
// and this does nothing.
func endStartupSpan(startup trace.Span, err error) {
	if !startup.IsRecording() {
		return
	}
	if err != nil {
		code := "startup_failed"
		if stageErr, ok := errors.AsType[*runStageError](err); ok {
			code = stageErr.stage
		}
		startup.SetAttributes(attribute.String("error.type", code))
		startup.SetStatus(codes.Error, code)
	}
	startup.End()
}

// mapStartupCancellation returns [context.Canceled] when an explicit shutdown
// interrupts startup, preserving staged deadline and dependency failures.
func mapStartupCancellation(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return context.Canceled
	}
	return err
}

// logStartupStage emits one core.startup_stage_completed record and startup
// span event for a finished startup step; failures return through failStage
// instead.
func logStartupStage(ctx context.Context, logger *slog.Logger, startup trace.Span, stage string) {
	startup.AddEvent("core.startup_stage_completed", trace.WithAttributes(attribute.String("hearth.stage", stage)))
	logger.InfoContext(
		ctx,
		"core startup stage completed",
		slog.String("event", "core.startup_stage_completed"),
		slog.String("stage", stage),
	)
}

// logCleanupFailure records a failed deferred cleanup step without changing the
// caller's return semantics; successful cleanup stays silent.
func logCleanupFailure(ctx context.Context, logger *slog.Logger, stage string, err error) {
	if err == nil {
		return
	}
	logger.WarnContext(
		ctx,
		"process cleanup failed",
		slog.String("event", "process.cleanup_failed"),
		slog.String("stage", stage),
		slog.String("error_code", "cleanup_failed"),
	)
}

// connectCoreNATS opens Core's shared connection with unlimited reconnects.
// Bound socket writes: nats.go holds its connection mutex during writes, so a
// stalled write would also block readiness, Fact freshness checks, and shutdown.
func connectCoreNATS(
	ctx context.Context,
	url string,
	logger *slog.Logger,
) (*natsgo.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, failStage("connect_nats", err)
	}
	if logger == nil {
		logger = slog.Default()
	}
	logger = logger.With(slog.String("dependency", "nats"))
	options := []natsgo.Option{
		natsgo.Name("hearthd"),
		natsgo.MaxReconnects(-1),
		natsgo.ReconnectWait(natsReconnectWait),
		natsgo.FlusherTimeout(devicesnats.CoreNATSWriteTimeout),
		natsgo.DisconnectErrHandler(func(_ *natsgo.Conn, disconnectErr error) {
			if disconnectErr == nil || ctx.Err() != nil {
				return
			}
			logger.WarnContext(
				ctx,
				"NATS disconnected",
				slog.String("event", "dependency.disconnected"),
				slog.String("error_code", "nats_disconnected"),
			)
		}),
		natsgo.ReconnectHandler(func(_ *natsgo.Conn) {
			if ctx.Err() != nil {
				return
			}
			logger.InfoContext(
				ctx, "NATS reconnected", slog.String("event", "dependency.reconnected"),
			)
		}),
		natsgo.ErrorHandler(func(_ *natsgo.Conn, _ *natsgo.Subscription, _ error) {
			if ctx.Err() != nil {
				return
			}
			logger.ErrorContext(ctx, "NATS operation failed",
				slog.String("event", "dependency.operation_failed"),
				slog.String("error_code", "nats_async_error"),
			)
		}),
		natsgo.ClosedHandler(func(_ *natsgo.Conn) {
			logger.DebugContext(
				ctx, "NATS connection closed", slog.String("event", "dependency.closed"),
			)
		}),
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, failStage("connect_nats", context.DeadlineExceeded)
		}
		options = append(options, natsgo.Timeout(remaining))
	}
	connection, err := natsgo.Connect(url, options...)
	if err != nil {
		return nil, failStage("connect_nats", fmt.Errorf("connect to NATS: %w", err))
	}
	logger.InfoContext(
		ctx, "NATS connected", slog.String("event", "dependency.connected"),
	)
	return connection, nil
}
