//go:build integration

package homekit_test

import (
	"context"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

const homeKitFactStreamName = "HEARTH_DEVICE_FACTS_V1"

// createFactStream provisions the same durable Device Fact surface the bridge
// reads in production, without importing the root module's stream owner.
func createFactStream(ctx context.Context, t *testing.T, js jetstream.JetStream) jetstream.Stream {
	t.Helper()
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{
		Name: homeKitFactStreamName, Subjects: []string{natswire.DeviceFactWildcard()},
		Storage: jetstream.FileStorage, Retention: jetstream.LimitsPolicy,
	})
	if err != nil {
		t.Fatal(err)
	}
	return stream
}
