//go:build integration || e2e

// Package mosquittotest starts a disposable real Mosquitto broker for this
// adapter's MQTT transport integration tests.
package mosquittotest

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/testcontainers/testcontainers-go"
	testmosquitto "github.com/testcontainers/testcontainers-go/modules/mosquitto"
)

// MosquittoImage pins the disposable MQTT test broker image so local and CI
// integration tests exercise the same version.
const MosquittoImage = "eclipse-mosquitto:2.1.2-alpine"

const (
	mosquittoContainerPort = "1883/tcp"
	containerStopTimeout   = 30 * time.Second
	mosquittoConfig        = "listener 1883\n" +
		"allow_anonymous true\n" +
		"persistence false\n" +
		"log_dest stdout\n"
)

// Mosquitto is one disposable Mosquitto container owned by a single test.
type Mosquitto struct {
	container *testmosquitto.Container
	url       string
	stop      sync.Once
}

// StartMosquitto starts a disposable Mosquitto container on a Docker-assigned
// loopback host port and registers test cleanup. It always requires a working
// container runtime: without one the test fails instead of skipping, so
// real-broker coverage can never go silently unexercised.
func StartMosquitto(t *testing.T) *Mosquitto {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), containerStopTimeout)
	defer cancel()
	configPath := filepath.Join(t.TempDir(), "mosquitto.conf")
	if err := os.WriteFile(configPath, []byte(mosquittoConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	mosquittoContainer, err := testmosquitto.Run(
		ctx,
		MosquittoImage,
		testmosquitto.WithConfigFile(configPath),
		loopbackMosquittoPort(),
	)
	broker := &Mosquitto{container: mosquittoContainer}
	t.Cleanup(broker.Stop)
	if err != nil {
		t.Fatalf("start real Mosquitto test broker: %v", err)
	}
	broker.url, err = mosquittoContainer.BrokerURL(ctx)
	if err != nil {
		broker.Stop()
		t.Fatalf("resolve real Mosquitto test broker URL: %v", err)
	}
	return broker
}

// URL returns the broker's Paho-compatible mqtt:// connection URL.
func (broker *Mosquitto) URL() string {
	return broker.url
}

// Stop removes the broker container. It is idempotent and bounded so a test
// that ends the broker early and test cleanup can both call it.
func (broker *Mosquitto) Stop() {
	broker.stop.Do(func() {
		if broker.container == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), containerStopTimeout)
		defer cancel()
		_ = broker.container.Terminate(ctx)
	})
}

func loopbackMosquittoPort() testcontainers.ContainerCustomizer {
	return testcontainers.WithHostConfigModifier(func(hostConfig *container.HostConfig) {
		hostConfig.PortBindings = network.PortMap{
			network.MustParsePort(mosquittoContainerPort): {
				{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"},
			},
		}
	})
}
