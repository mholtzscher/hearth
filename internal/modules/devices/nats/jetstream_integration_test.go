//go:build integration

package nats //nolint:testpackage // Tests exercise package-private JetStream configuration.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

func TestProvisionObservationResourcesCreatesAndValidatesRuntimeConfiguration(t *testing.T) {
	t.Parallel()
	_, _, js := startJetStream(t)
	consumer, provisionErr := ProvisionObservationResources(context.Background(), js)
	if provisionErr != nil {
		t.Fatal(provisionErr)
	}
	const (
		streamName   = "HEARTH_OBSERVATIONS_V1"
		consumerName = "hearthd-state-runtime-v1"
		subject      = "hearth.v1.adapter.*.runtime.*.observation.*"
	)
	info, err := consumer.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if config := info.Config; info.Stream != streamName || config.Name != consumerName ||
		config.Durable != consumerName || config.FilterSubject != subject ||
		config.AckPolicy != jetstream.AckExplicitPolicy || config.AckWait != 30*time.Second ||
		config.MaxAckPending != 1 || config.MaxDeliver != -1 ||
		config.DeliverPolicy != jetstream.DeliverAllPolicy || config.ReplayPolicy != jetstream.ReplayInstantPolicy {
		t.Fatalf("consumer = %#v", config)
	}
	stream, streamErr := js.Stream(t.Context(), streamName)
	if streamErr != nil {
		t.Fatal(streamErr)
	}
	if config := stream.CachedInfo().Config; config.Name != streamName ||
		len(config.Subjects) != 1 || config.Subjects[0] != subject ||
		config.Storage != jetstream.FileStorage || config.Retention != jetstream.LimitsPolicy ||
		config.MaxAge != 7*24*time.Hour || config.MaxBytes != 1<<30 || config.Discard != jetstream.DiscardOld ||
		config.MaxMsgs != -1 || config.MaxMsgsPerSubject != -1 || config.MaxMsgSize != -1 || config.NoAck {
		t.Fatalf("stream = %#v", config)
	}
	if _, provisionAgainErr := ProvisionObservationResources(context.Background(), js); provisionAgainErr != nil {
		t.Fatalf("second provisioning: %v", provisionAgainErr)
	}
	if validationErr := ValidateObservationResources(context.Background(), js); validationErr != nil {
		t.Fatal(validationErr)
	}
}

func TestProvisionObservationResourcesRejectsMismatchedExistingConfiguration(t *testing.T) {
	t.Parallel()
	t.Run("consumer allows concurrent deliveries", func(t *testing.T) {
		t.Parallel()
		_, _, js := startJetStream(t)
		stream, err := js.CreateStream(t.Context(), observationStreamConfig())
		if err != nil {
			t.Fatal(err)
		}
		config := observationConsumerConfig()
		config.MaxAckPending = 2
		if _, createErr := stream.CreateConsumer(t.Context(), config); createErr != nil {
			t.Fatal(createErr)
		}
		_, err = ProvisionObservationResources(t.Context(), js)
		if err == nil || !strings.Contains(err.Error(), "observation consumer configuration does not match") {
			t.Fatalf("provisioning error = %v", err)
		}
	})
	tests := []struct {
		name   string
		mutate func(*jetstream.StreamConfig)
	}{
		{"pre-runtime subject", func(config *jetstream.StreamConfig) {
			config.Subjects = []string{"hearth.v1.adapter.*.observation.>"}
		}},
		{"max bytes", func(config *jetstream.StreamConfig) { config.MaxBytes = 42 }},
		{"max messages", func(config *jetstream.StreamConfig) { config.MaxMsgs = 1 }},
		{"max messages per subject", func(config *jetstream.StreamConfig) { config.MaxMsgsPerSubject = 1 }},
		{"max message size", func(config *jetstream.StreamConfig) { config.MaxMsgSize = 1024 }},
		{"no acknowledgements", func(config *jetstream.StreamConfig) { config.NoAck = true }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, _, js := startJetStream(t)
			config := observationStreamConfig()
			test.mutate(&config)
			if _, err := js.CreateStream(context.Background(), config); err != nil {
				t.Fatal(err)
			}
			_, err := ProvisionObservationResources(context.Background(), js)
			if err == nil || !strings.Contains(err.Error(), "does not match") {
				t.Fatalf("provisioning error = %v", err)
			}
		})
	}
}
