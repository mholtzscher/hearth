package nats

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	platformnats "github.com/mholtzscher/hearth/internal/platform/nats"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

// Shared log field keys; event values remain searchable literals at each log site.
const (
	transportEventKey     = "event"
	transportErrorCodeKey = "error_code"
)

// Device Fact diagnostic stages and fixed codes; a diagnostic never carries a
// payload, a full subject, or upstream error text.
const (
	transportStageConsume   = "consume"
	transportStageMetadata  = "metadata"
	transportStageAdmission = "admission"
	transportStageAck       = "ack"
	transportStageNak       = "nak"
	transportStageTerm      = "term"
)

const (
	transportCodeConsumerError       = "consumer_error"
	transportCodeConsumerFault       = "consumer_fault"
	transportCodeMetadataUnavailable = "metadata_unavailable"
	transportCodeAdmissionFailed     = "admission_failed"
	transportCodeAckFailed           = "ack_failed"
	transportCodeNakFailed           = "nak_failed"
	transportCodeTermFailed          = "term_failed"
)

// DeviceFactReceiver admits a mapped Fact synchronously within the context deadline.
type DeviceFactReceiver interface {
	ReceiveDeviceFact(context.Context, automations.DeviceFact) (automations.AdmissionOutcome, error)
}

// AdmissionGate optionally lets the consumer close its receiver's admission after unexpected termination.
type AdmissionGate interface {
	StopAdmission()
}

// StartDeviceFactConsumer subscribes with strict Fact decoding and trace
// propagation, acknowledging only after synchronous admission succeeds.
func StartDeviceFactConsumer(
	baseContext context.Context,
	consumer jetstream.Consumer,
	receiver DeviceFactReceiver,
	validator *contractsv1.Validator,
	logger *slog.Logger,
) (*platformnats.Consumer, error) {
	switch {
	case consumer == nil:
		return nil, errors.New("device fact consumer is required")
	case receiver == nil:
		return nil, errors.New("device fact receiver is required")
	case validator == nil:
		return nil, errors.New("device fact validator is required")
	}
	if baseContext == nil {
		baseContext = context.Background()
	}
	logger = defaultLogger(logger)

	managed, err := platformnats.StartConsumer(
		consumer,
		func(message jetstream.Msg) {
			handleDeviceFactMessage(baseContext, message, validator, receiver, logger)
		},
		platformnats.ConsumerOptions{
			OnConsumeError: func(consumeErr error) {
				code, level := platformnats.ClassifyConsumeError(consumeErr)
				logger.LogAttrs(baseContext, level, "automation device fact consume error",
					slog.String(transportEventKey, "automation.fact_processing_failed"),
					slog.String("stage", transportStageConsume),
					slog.String(transportErrorCodeKey, code),
				)
			},
			// Close admission before diagnostics can block fault reporting.
			OnUnexpectedTermination: func() {
				if gate, ok := receiver.(AdmissionGate); ok {
					gate.StopAdmission()
				}
				logger.ErrorContext(baseContext, "automation device fact consumer terminated unexpectedly",
					slog.String(transportEventKey, "automation.fact_processing_failed"),
					slog.String("stage", transportStageConsume),
					slog.String(transportErrorCodeKey, transportCodeConsumerFault),
				)
			},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("start device fact consumer: %w", err)
	}
	return managed, nil
}

// DeviceFactConsumeSpan names the root span of each Device Fact admission
// trace. The Collector's tail_sampling/hearth policies in
// deployments/clickstack/otel/custom.config.yaml key on it, and
// collector_config_test.go keeps them in sync.
const DeviceFactConsumeSpan = "automations.device_fact.consume"

// MatchedAutomationsAttribute counts the Automations a Device Fact matched on
// its consume span.
const MatchedAutomationsAttribute = "hearth.automation.matched"

// RunsStartedAttribute counts the Runs a Device Fact started from its consume
// span.
const RunsStartedAttribute = "hearth.automation.runs_started"

// handleDeviceFactMessage maps and admits exactly one received Device Fact,
// terminating deterministic malformed input and negatively acknowledging transient failures.
func handleDeviceFactMessage(
	baseContext context.Context,
	message jetstream.Msg,
	validator *contractsv1.Validator,
	receiver DeviceFactReceiver,
	logger *slog.Logger,
) {
	// Start the consumer span before mapping so every diagnostic and the
	// admission call itself belong to it. The span links to the ingest trace
	// that produced the Fact rather than extending it.
	ctx, span := natswire.StartConsumerSpan(baseContext, DeviceFactConsumeSpan, message.Headers())
	defer span.End()
	message = natswire.TraceSettlement(span, message)
	metadata, metadataErr := message.Metadata()
	if metadataErr != nil {
		markSpanFailed(span, transportCodeMetadataUnavailable)
		logger.ErrorContext(ctx, "read automation device fact metadata",
			slog.String(transportEventKey, "automation.fact_processing_failed"),
			slog.String("stage", transportStageMetadata),
			slog.String(transportErrorCodeKey, transportCodeMetadataUnavailable),
		)
		return
	}
	wire := deviceFactWireMessage{
		subject:   message.Subject(),
		messageID: message.Headers().Get(natsgo.MsgIdHdr),
		payload:   message.Data(),
	}
	fact, mapErr := mapDeviceFactMessage(validator, wire)
	if mapErr != nil {
		terminateDeviceFactMessage(
			ctx, message, logger, metadata.Sequence.Stream, rejectionCode(mapErr), "malformed",
		)
		return
	}
	admissionContext, cancelAdmission := context.WithTimeout(ctx, DeviceFactAdmissionTimeout)
	defer cancelAdmission()
	span.SetAttributes(deviceFactSpanAttributes(fact)...)
	outcome, admissionErr := receiver.ReceiveDeviceFact(admissionContext, fact)
	span.SetAttributes(
		attribute.Int(MatchedAutomationsAttribute, outcome.MatchedAutomations),
		attribute.Int(RunsStartedAttribute, outcome.StartedRuns),
	)
	if admissionErr != nil {
		resolveDeviceFactAdmissionFailure(
			ctx, message, logger, metadata.Sequence.Stream, fact, admissionErr,
		)
		return
	}
	// Admission committed; acknowledge immediately so a slow diagnostic sink
	// cannot delay it. The service owns the admitted-outcome diagnostics.
	if ackErr := message.Ack(); ackErr != nil {
		logDeviceFactFailure(
			ctx, logger, metadata.Sequence.Stream, fact, transportStageAck, transportCodeAckFailed,
		)
	}
}

// resolveDeviceFactAdmissionFailure terminates invalid Facts; other failures
// receive a delayed Nak for redelivery.
func resolveDeviceFactAdmissionFailure(
	ctx context.Context,
	message jetstream.Msg,
	logger *slog.Logger,
	streamSequence uint64,
	fact automations.DeviceFact,
	admissionErr error,
) {
	if isDeterministicDeviceFactFailure(admissionErr) {
		terminateDeviceFactMessage(
			ctx, message, logger, streamSequence, rejectionCode(admissionErr), "inadmissible",
		)
		return
	}
	markSpanFailed(trace.SpanFromContext(ctx), transportCodeAdmissionFailed)
	nakErr := message.NakWithDelay(DeviceFactConsumerNakDelay)
	logDeviceFactFailure(
		ctx, logger, streamSequence, fact, transportStageAdmission, transportCodeAdmissionFailed,
	)
	if nakErr != nil {
		logger.ErrorContext(ctx, "negatively acknowledge automation device fact",
			slog.Uint64("stream_sequence", streamSequence),
			slog.String(transportEventKey, "automation.fact_processing_failed"),
			slog.String("stage", transportStageNak),
			slog.String(transportErrorCodeKey, transportCodeNakFailed),
		)
	}
}

// isDeterministicDeviceFactFailure reports whether one admission error is
// permanent for this Fact's bytes.
func isDeterministicDeviceFactFailure(err error) bool {
	return errors.Is(err, automations.ErrInvalidDeviceFact)
}

// terminateDeviceFactMessage terminates one deterministic malformed or
// inadmissible message and records the fixed rejection code at Warn.
func terminateDeviceFactMessage(
	ctx context.Context,
	message jetstream.Msg,
	logger *slog.Logger,
	streamSequence uint64,
	code string,
	stage string,
) {
	markSpanFailed(trace.SpanFromContext(ctx), code)
	termErr := message.Term()
	logger.WarnContext(ctx, "terminating rejected automation device fact",
		slog.Uint64("stream_sequence", streamSequence),
		slog.Int("payload_size", len(message.Data())),
		slog.String("stage", stage),
		slog.String(transportEventKey, "automation.fact_invalid"),
		slog.String(transportErrorCodeKey, code),
	)
	if termErr != nil {
		logger.ErrorContext(ctx, "terminate rejected automation device fact",
			slog.Uint64("stream_sequence", streamSequence),
			slog.String(transportEventKey, "automation.fact_invalid"),
			slog.String("stage", transportStageTerm),
			slog.String(transportErrorCodeKey, transportCodeTermFailed),
		)
	}
}

// logDeviceFactFailure records one transient admission, ack, or nak failure with
// the Fact's safe identity fields.
func logDeviceFactFailure(
	ctx context.Context,
	logger *slog.Logger,
	streamSequence uint64,
	fact automations.DeviceFact,
	stage string,
	code string,
) {
	attributes := []slog.Attr{
		slog.Uint64("stream_sequence", streamSequence),
		slog.String(transportEventKey, "automation.fact_processing_failed"),
		slog.String("stage", stage),
		slog.String(transportErrorCodeKey, code),
	}
	attributes = append(attributes, deviceFactAttributes(fact)...)
	logger.LogAttrs(ctx, slog.LevelError, "process automation device fact", attributes...)
}

// deviceFactAttributes returns Fact identity, family, and variant without payload values.
func deviceFactAttributes(fact automations.DeviceFact) []slog.Attr {
	switch fact := fact.(type) {
	case automations.ObservationFact:
		return []slog.Attr{
			slog.String("fact_id", string(fact.FactID)),
			slog.String("family", string(automations.DeviceFactObservation)),
			slog.String("variant", string(fact.Disposition)),
		}
	case automations.EntityEventFact:
		return []slog.Attr{
			slog.String("fact_id", string(fact.FactID)),
			slog.String("family", string(automations.DeviceFactEntityEvent)),
			slog.String("variant", string(fact.Name)),
		}
	default:
		return nil
	}
}

// defaultLogger guarantees no message can lose its diagnostics to a nil logger.
func defaultLogger(logger *slog.Logger) *slog.Logger {
	if logger == nil {
		return slog.Default().With(slog.String("component", "automations.nats"))
	}
	return logger
}

// deviceFactSpanAttributes identifies a Fact on its consume span.
func deviceFactSpanAttributes(fact automations.DeviceFact) []attribute.KeyValue {
	switch fact := fact.(type) {
	case automations.ObservationFact:
		return []attribute.KeyValue{
			attribute.String("hearth.fact.id", string(fact.FactID)),
			attribute.String("hearth.fact.family", string(automations.DeviceFactObservation)),
			attribute.String("hearth.entity.id", string(fact.EntityID)),
		}
	case automations.EntityEventFact:
		return []attribute.KeyValue{
			attribute.String("hearth.fact.id", string(fact.FactID)),
			attribute.String("hearth.fact.family", string(automations.DeviceFactEntityEvent)),
			attribute.String("hearth.entity.id", string(fact.EntityID)),
		}
	default:
		return nil
	}
}

// markSpanFailed records a fixed failure code as the consumer span's status.
func markSpanFailed(span trace.Span, errorCode string) {
	span.SetAttributes(attribute.String("error.type", errorCode))
	span.SetStatus(codes.Error, errorCode)
}
