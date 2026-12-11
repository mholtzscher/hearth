//go:build integration

package homekit //nolint:testpackage // Tests the Session owner with downstream bridge startup isolated.

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/natsfixture"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

func TestRunClaimsBeforeBridgeStartAndReleasesOnCancel(t *testing.T) {
	t.Parallel()
	broker := natsfixture.StartServer(t)
	peer := startSessionPeer(t, broker.ClientURL())

	config := Config{
		AdapterID: "homekit-test", NATSURL: new(broker.ClientURL()),
		CoreURL: "http://127.0.0.1:8080", DataDir: t.TempDir(),
	}
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan bool, 1)
	done := make(chan error, 1)
	go func() {
		done <- runSession(ctx, config, slog.New(slog.DiscardHandler),
			func(ctx context.Context, _ Config, _ *adapter.Session, _ *slog.Logger) error {
				started <- peer.claimed.Load()
				<-ctx.Done()
				return ctx.Err()
			})
	}()
	joined := false
	defer func() {
		cancel()
		if joined {
			return
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("Adapter Run did not join")
		}
	}()

	select {
	case claimedBeforeBridge := <-started:
		require.True(t, claimedBeforeBridge, "bridge started before the Adapter claimed its Session")
	case <-time.After(5 * time.Second):
		t.Fatal("Adapter Run did not start the bridge")
	}
	claim := peer.awaitClaim(t)
	assert.Equal(t, config.AdapterID, claim.AdapterID)
	assert.Equal(t, SoftwareName, claim.SoftwareName)
	assert.Equal(t, telemetry.Version, claim.SoftwareVersion)

	cancel()
	select {
	case runErr := <-done:
		joined = true
		require.NoError(t, runErr)
	case <-time.After(5 * time.Second):
		t.Fatal("Adapter Run did not release the Session")
	}
	assert.Equal(t, claim.RuntimeID, peer.awaitRelease(t))
}
