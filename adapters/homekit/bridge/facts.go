package homekit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"

	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

const (
	deviceFactStream      = "HEARTH_DEVICE_FACTS_V1"
	observationFactFilter = "hearth.v1.core.fact.entity.*.observation.*"
	entityEventFactFilter = "hearth.v1.core.fact.entity.*.entity-event.*"
	factInactiveThreshold = 2 * time.Minute
)

// Fact is a validated Device Fact delivery: an ObservationFact or an
// EntityEventFact.
type Fact interface{ deviceFact() }

// ObservationFact is a validated Observation delivery. The HTTP read remains
// authoritative for inventory and availability.
type ObservationFact struct {
	EntityID      string
	ObservationID string
	Value         json.RawMessage
	ObservedAt    time.Time
}

// EntityEventFact is a validated Entity Event delivery, such as a button press.
type EntityEventFact struct {
	EntityID   string
	EventID    string
	Name       string
	ReportedAt time.Time
}

func (ObservationFact) deviceFact() {}
func (EntityEventFact) deviceFact() {}

// FactSource opens an ephemeral stream reader for each reconciliation generation.
type FactSource struct {
	js        jetstream.JetStream
	validator *contractsv1.Validator
	logger    *slog.Logger
}

// NewFactSource prepares schema validation without creating broker resources.
func NewFactSource(js jetstream.JetStream, logger *slog.Logger) (*FactSource, error) {
	if js == nil || logger == nil {
		return nil, errors.New("Device Fact source requires JetStream and a logger")
	}
	validator, err := contractsv1.Compile()
	if err != nil {
		return nil, fmt.Errorf("compile Device Fact schema: %w", err)
	}
	return &FactSource{js: js, validator: validator, logger: logger}, nil
}

// Open creates the consumer before the runtime reads HTTP inventory. Pending
// deliveries stay in JetStream until the runtime starts taking messages.
func (source *FactSource) Open(ctx context.Context) (*FactFeed, error) {
	stream, err := source.js.Stream(ctx, deviceFactStream)
	if err != nil {
		return nil, fmt.Errorf("get Device Fact stream: %w", err)
	}
	consumer, err := stream.CreateConsumer(ctx, jetstream.ConsumerConfig{
		DeliverPolicy:     jetstream.DeliverNewPolicy,
		AckPolicy:         jetstream.AckExplicitPolicy,
		MaxAckPending:     1,
		FilterSubjects:    []string{observationFactFilter, entityEventFactFilter},
		InactiveThreshold: factInactiveThreshold,
	})
	if err != nil {
		return nil, fmt.Errorf("create Device Fact consumer: %w", err)
	}
	return &FactFeed{source: source, stream: stream, consumer: consumer}, nil
}

// FactFeed owns one ephemeral consumer. Use Run once and Close after Run returns.
type FactFeed struct {
	source        *FactSource
	stream        jetstream.Stream
	consumer      jetstream.Consumer
	watchesEntity func(string) bool
}

// Run delivers matching Facts in broker order. A broken consumer ends the
// generation so the runtime can open a new feed and reload HTTP inventory.
func (feed *FactFeed) Run(ctx context.Context, deliver func(context.Context, Fact) error) error {
	reader, err := feed.consumer.Messages(
		jetstream.PullMaxMessages(1), jetstream.WithMessagesErrOnMissingHeartbeat(true),
	)
	if err != nil {
		return fmt.Errorf("open Device Fact iterator: %w", err)
	}
	defer reader.Stop()
	for {
		message, nextErr := reader.Next(jetstream.NextContext(ctx))
		if nextErr != nil {
			return fmt.Errorf("receive Device Fact: %w", nextErr)
		}
		if applyErr := feed.apply(ctx, message, deliver); applyErr != nil {
			return applyErr
		}
	}
}

// Close removes the consumer. An already deleted consumer is not an error.
func (feed *FactFeed) Close(ctx context.Context) error {
	err := feed.stream.DeleteConsumer(ctx, feed.consumer.CachedInfo().Name)
	if err != nil && !errors.Is(err, jetstream.ErrConsumerNotFound) {
		return fmt.Errorf("delete Device Fact consumer: %w", err)
	}
	return nil
}

func (feed *FactFeed) apply(
	ctx context.Context, message jetstream.Msg, deliver func(context.Context, Fact) error,
) error {
	route, routeErr := natswire.ParseDeviceFactSubject(message.Subject())
	if routeErr == nil && feed.watchesEntity != nil && !feed.watchesEntity(route.EntityID) {
		return acknowledgeFact(message)
	}
	ctx, span := natswire.StartConsumerSpan(ctx, "adapter.homekit.fact.apply", message.Headers())
	defer span.End()
	message = natswire.TraceSettlement(span, message)
	fact, err := decodeFact(
		feed.source.validator, route, routeErr, message.Headers().Get(jetstream.MsgIDHeader), message.Data(),
	)
	if err != nil {
		feed.source.logger.WarnContext(ctx, "Device Fact discarded",
			slog.String("event", "homekit.fact_discarded"), slog.String("error_code", "invalid_fact"))
	} else {
		span.SetAttributes(attribute.String("hearth.entity.id", factEntityID(fact)))
		if err = deliver(ctx, fact); err != nil {
			return err
		}
	}
	return acknowledgeFact(message)
}

func acknowledgeFact(message jetstream.Msg) error {
	if err := message.Ack(); err != nil {
		return fmt.Errorf("acknowledge Device Fact: %w", err)
	}
	return nil
}

// factEntityID returns the canonical Entity ID one Fact applies to.
func factEntityID(fact Fact) string {
	switch fact := fact.(type) {
	case ObservationFact:
		return fact.EntityID
	case EntityEventFact:
		return fact.EntityID
	default:
		return ""
	}
}

func decodeFact(
	validator *contractsv1.Validator, route natswire.DeviceFactRoute, err error, messageID string, payload []byte,
) (Fact, error) {
	if err != nil {
		return nil, errors.New("expected a Device Fact subject")
	}
	if route.Family == natswire.DeviceFactFamilyEntityEvent {
		return decodeEntityEventFact(validator, route, messageID, payload)
	}
	return decodeObservationFact(validator, route, messageID, payload)
}

type observationFactData struct {
	ObservationID string          `json:"observation_id"`
	EntityID      string          `json:"entity_id"`
	Disposition   string          `json:"disposition"`
	Value         json.RawMessage `json:"value"`
	ObservedAt    time.Time       `json:"observed_at"`
}

func decodeObservationFact(
	validator *contractsv1.Validator, route natswire.DeviceFactRoute, messageID string, payload []byte,
) (ObservationFact, error) {
	envelope, err := natswire.Decode[observationFactData](validator, contractsv1.ObservationFactSchemaID, payload)
	if err != nil {
		return ObservationFact{}, errors.New("invalid Observation Fact envelope")
	}
	data := envelope.Data
	if route.EntityID != data.EntityID || route.Variant != data.Disposition || messageID != envelope.ID ||
		envelope.CausationID == nil || *envelope.CausationID != data.ObservationID {
		return ObservationFact{}, errors.New("mismatched Observation Fact routing or evidence")
	}
	return ObservationFact{
		EntityID: data.EntityID, ObservationID: data.ObservationID, Value: data.Value, ObservedAt: data.ObservedAt,
	}, nil
}

type entityEventFactData struct {
	EventID    string    `json:"event_id"`
	EntityID   string    `json:"entity_id"`
	Name       string    `json:"name"`
	ReportedAt time.Time `json:"reported_at"`
}

func decodeEntityEventFact(
	validator *contractsv1.Validator, route natswire.DeviceFactRoute, messageID string, payload []byte,
) (EntityEventFact, error) {
	envelope, err := natswire.Decode[entityEventFactData](validator, contractsv1.EntityEventFactSchemaID, payload)
	if err != nil {
		return EntityEventFact{}, errors.New("invalid Entity Event Fact envelope")
	}
	data := envelope.Data
	if route.EntityID != data.EntityID || route.Variant != data.Name || messageID != envelope.ID ||
		envelope.CausationID == nil || *envelope.CausationID != data.EventID {
		return EntityEventFact{}, errors.New("mismatched Entity Event Fact routing or evidence")
	}
	return EntityEventFact{
		EntityID: data.EntityID, EventID: data.EventID, Name: data.Name, ReportedAt: data.ReportedAt,
	}, nil
}
