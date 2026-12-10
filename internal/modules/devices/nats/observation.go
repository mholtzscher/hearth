package nats

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	platformnats "github.com/mholtzscher/hearth/internal/platform/nats"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

const observationFutureClockThreshold = time.Minute

type ObservationProjector interface {
	ProjectObservation(
		context.Context,
		string,
		adapters.RuntimeID,
		devices.Observation,
		time.Time,
	) (devices.ProjectionResult, error)
}

// observationClass is the Observation wire vocabulary shared consumer code
// uses for diagnostics. An Observation is State evidence, so invalid, consume,
// and processing failures all report under observation.*.
func observationClass() consumerClass {
	return consumerClass{
		kind:         "observation",
		invalidEvent: "observation.invalid",
		failureEvent: "observation.processing_failed",
		idKey:        "observation_id",
		spanName:     "devices.observation.ingest",
	}
}

// StartObservationConsumer subscribes the Observation consumer and starts
// reporting its activity. Nil dependencies fail before any subscription, and a
// subscription that cannot activate leaves no consumer running.
//
//nolint:dupl // Keep this consumer's lifecycle and diagnostic policy visible here.
func StartObservationConsumer(
	baseContext context.Context,
	consumer jetstream.Consumer,
	validator *contractsv1.Validator,
	projector ObservationProjector,
	logger *slog.Logger,
) (*platformnats.Consumer, error) {
	if validator == nil {
		return nil, errors.New("observation validator is required")
	}
	if projector == nil {
		return nil, errors.New("observation handler is required")
	}
	if baseContext == nil {
		baseContext = context.Background()
	}
	logger = defaultLogger(logger)

	managed, err := platformnats.StartConsumer(
		consumer,
		func(message jetstream.Msg) {
			handleObservationMessage(baseContext, message, validator, projector, logger)
		},
		platformnats.ConsumerOptions{
			OnConsumeError: func(consumeErr error) {
				code, level := platformnats.ClassifyConsumeError(consumeErr)
				logger.LogAttrs(baseContext, level, "observation consume error",
					slog.String(transportEventKey, "observation.processing_failed"),
					slog.String("stage", "consume"),
					slog.String(transportErrorCodeKey, code),
				)
			},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("start observation consumer: %w", err)
	}
	return managed, nil
}

func handleObservationMessage(
	baseContext context.Context,
	message jetstream.Msg,
	validator *contractsv1.Validator,
	projector ObservationProjector,
	logger *slog.Logger,
) {
	opened, ok := openConsumerMessage(baseContext, message, logger, observationClass())
	if !ok {
		return
	}
	message = opened.message
	defer opened.span.End()
	ctx := opened.operation
	metadata := opened.metadata

	envelope, decodeErr := natswire.Decode[observation](validator, contractsv1.ObservationSchemaID, message.Data())
	if decodeErr != nil {
		opened.reject("observation_decode_failed", "")
		return
	}
	route, routeErr := natswire.ParseObservationSubject(message.Subject())
	if routeErr != nil {
		opened.reject("observation_route_failed", envelope.ID)
		return
	}
	if route.EntityID != envelope.Data.EntityID {
		opened.reject("observation_entity_mismatch", envelope.ID)
		return
	}
	recordObservationIdentity(opened.span, route.EntityID, envelope.ID, envelope.Data.RefreshForCommand)
	if message.Headers().Get(natsgo.MsgIdHdr) != envelope.ID {
		opened.reject("observation_msg_id_mismatch", envelope.ID)
		return
	}
	if envelope.CausationID != nil &&
		(envelope.Data.RefreshForCommand == nil || *envelope.CausationID != *envelope.Data.RefreshForCommand) {
		opened.reject("observation_causation_mismatch", envelope.ID)
		return
	}

	adapterReceivedAt, parseErr := time.Parse(time.RFC3339Nano, envelope.Data.AdapterReceivedAt)
	if parseErr != nil {
		opened.reject("adapter_received_at_parse_failed", envelope.ID)
		return
	}
	var sourceUpdatedAt *time.Time
	if envelope.Data.SourceUpdatedAt != nil {
		parsed, sourceTimeErr := time.Parse(time.RFC3339Nano, *envelope.Data.SourceUpdatedAt)
		if sourceTimeErr != nil {
			opened.reject("source_updated_at_parse_failed", envelope.ID)
			return
		}
		sourceUpdatedAt = &parsed
	}
	domain, domainErr := domainObservation(
		envelope, adapterReceivedAt, sourceUpdatedAt, deviceFactTraceFromHeaders(message.Headers()),
	)
	if domainErr != nil {
		opened.reject("observation_identity_failed", envelope.ID)
		return
	}
	result, projectionErr := projector.ProjectObservation(
		ctx, route.AdapterID, adapters.RuntimeID(route.RuntimeID), domain, metadata.Timestamp.UTC(),
	)
	if projectionErr != nil {
		logger.ErrorContext(ctx, "project observation",
			slog.Uint64("stream_sequence", metadata.Sequence.Stream),
			slog.String("observation_id", envelope.ID),
			slog.String("adapter_id", route.AdapterID),
			slog.String("entity_id", route.EntityID),
			slog.String(transportEventKey, "observation.processing_failed"),
			slog.String("stage", "commit"),
			slog.String(transportErrorCodeKey, "projection_failed"),
		)
		markSpanFailed(opened.span, "projection_failed")
		return
	}
	// A slow diagnostic sink must not delay acknowledgement of committed input.
	ackErr := message.Ack()
	observeObservationTiming(ctx, logger, envelope.ID, route, adapterReceivedAt, metadata.Timestamp)
	logObservationProjected(ctx, logger, envelope, route, domain, result)
	if ackErr != nil {
		logger.ErrorContext(ctx, "acknowledge projected observation",
			slog.Uint64("stream_sequence", metadata.Sequence.Stream),
			slog.String("observation_id", envelope.ID),
			slog.String(transportEventKey, "observation.processing_failed"),
			slog.String("stage", "ack"),
			slog.String(transportErrorCodeKey, "ack_failed"),
		)
	}
}

// logObservationProjected records the committed projection disposition at
// Debug with safe identity fields only; State values are never logged. The
// handler attempts Ack before calling it, so it is retained regardless of
// the Ack outcome.
func logObservationProjected(
	ctx context.Context,
	logger *slog.Logger,
	envelope natswire.Envelope[observation],
	route natswire.ObservationRoute,
	domain devices.Observation,
	result devices.ProjectionResult,
) {
	attributes := []slog.Attr{
		slog.String(transportEventKey, "observation.projected"),
		slog.String("observation_id", envelope.ID),
		slog.String("adapter_id", route.AdapterID),
		slog.String("entity_id", route.EntityID),
		slog.String("disposition", string(result.Disposition)),
	}
	if envelope.CorrelationID != "" {
		attributes = append(attributes, slog.String("correlation_id", envelope.CorrelationID))
	}
	if domain.RefreshForCommand != nil {
		attributes = append(attributes, slog.String("command_id", string(*domain.RefreshForCommand)))
	}
	if result.Rejection != nil {
		attributes = append(attributes, slog.String("rejection_code", string(*result.Rejection)))
	}
	logger.LogAttrs(ctx, slog.LevelDebug, "observation projected", attributes...)
}

func domainObservation(
	envelope natswire.Envelope[observation],
	adapterReceivedAt time.Time,
	sourceUpdatedAt *time.Time,
	trace devices.DeviceFactTraceContext,
) (devices.Observation, error) {
	observationID, observationIDErr := devices.ParseObservationID(envelope.ID)
	if observationIDErr != nil {
		return devices.Observation{}, observationIDErr
	}
	entityID, entityIDErr := devices.ParseEntityID(envelope.Data.EntityID)
	if entityIDErr != nil {
		return devices.Observation{}, entityIDErr
	}
	correlationID, correlationIDErr := devices.ParseCorrelationID(envelope.CorrelationID)
	if correlationIDErr != nil {
		return devices.Observation{}, correlationIDErr
	}
	domain := devices.Observation{
		ID:                observationID,
		EntityID:          entityID,
		Value:             append(devices.Value(nil), envelope.Data.Value...),
		CorrelationID:     correlationID,
		AdapterReceivedAt: adapterReceivedAt,
		Trace:             trace,
	}
	if sourceUpdatedAt != nil {
		cloned := *sourceUpdatedAt
		domain.SourceUpdatedAt = &cloned
	}
	if envelope.Data.RefreshForCommand != nil {
		commandID, commandIDErr := devices.ParseCommandID(*envelope.Data.RefreshForCommand)
		if commandIDErr != nil {
			return devices.Observation{}, commandIDErr
		}
		domain.RefreshForCommand = &commandID
	}
	return domain, nil
}

// observeObservationTiming records the Observation's ingest lag and warns when
// the Adapter's clock runs ahead of Core's receive time.
func observeObservationTiming(
	ctx context.Context,
	logger *slog.Logger,
	observationID string,
	route natswire.ObservationRoute,
	adapterReceivedAt, storedAt time.Time,
) {
	recordIngestLag(ctx, route.AdapterID, "observation", adapterReceivedAt, storedAt)
	if adapterReceivedAt.After(storedAt.Add(observationFutureClockThreshold)) {
		logger.WarnContext(ctx, "adapter observation clock is ahead of core receive time",
			slog.String("observation_id", observationID),
			slog.String("adapter_id", route.AdapterID),
			slog.String("entity_id", route.EntityID),
			slog.String(transportEventKey, "observation.clock_skew"),
			slog.String("adapter_received_at", adapterReceivedAt.UTC().Format(time.RFC3339Nano)),
			slog.String("observed_at", storedAt.UTC().Format(time.RFC3339Nano)),
		)
	}
}

// recordObservationIdentity identifies an Observation on its ingest span,
// including the Command it answers, so a Command's await span leads here.
func recordObservationIdentity(span trace.Span, entityID, observationID string, commandID *string) {
	span.SetAttributes(
		attribute.String("hearth.entity.id", entityID),
		attribute.String("hearth.observation.id", observationID),
	)
	if commandID != nil {
		span.SetAttributes(attribute.String("hearth.command.id", *commandID))
	}
}
