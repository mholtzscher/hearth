//go:build integration

package hearthd //nolint:testpackage // Test exercises package-private application assembly and lifecycle.

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"

	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

func TestRunListsOwnedMappingsAndDrainsEndpoint(t *testing.T) { //nolint:paralleltest // Runs a complete Core process.
	server := natstest.StartServer(t)

	probeSubject, err := natswire.OwnedMappingsSubject(
		"inventory-probe", "run_01890f47-7a6b-7c4d-8e9f-0123456789ab",
	)
	if err != nil {
		t.Fatal(err)
	}
	httpAddress, httpOptions := reserveLoopbackListener(t)
	databasePath := dbtest.MigratedPath(t)
	agentConfig := requiredAgentConfig(t)
	runErrors := make(chan error, 1)
	runDone := make(chan struct{})
	// Core lives until explicit shutdown, independently of the operation budget.
	runContext, stopCore := context.WithCancel(context.Background())
	go func() {
		defer close(runDone)
		runErrors <- runWithOptions(runContext, Config{HouseholdTimezone: "UTC",
			HTTPAddr:   httpAddress,
			NATSURL:    server.ClientURL(),
			SQLitePath: databasePath,
			Agent:      agentConfig,
		}, slog.New(slog.DiscardHandler), httpOptions)
	}()
	t.Cleanup(func() {
		stopCore()
		select {
		case <-runDone:
		case <-time.After(5 * time.Second):
			t.Error("hearthd did not stop")
		}
	})

	waitForOwnedMappingsServer(t, server, probeSubject, runErrors)

	// Startup has its own bounded wait; give the mapping workflow a fresh budget.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, err := adapter.Connect(ctx, adapter.Config{
		AdapterID: "inventory-owner", SoftwareName: "inventory-test",
		SoftwareVersion: "0.1.0", NATSURL: server.ClientURL(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	binding, err := session.Register(ctx, adapter.Registration{
		BindingKey: "office-light",
		Device:     adapter.DeviceDescriptor{Name: "Office light", Kind: "light"},
		Entities: []adapter.EntityDescriptor{{
			Key: "power", ExternalID: "office-light.power", Name: "Power", Type: "hearth.power/v1",
			Support: json.RawMessage(`{"state":{},"operations":{"set":{}}}`),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := session.ListOwnedMappings(ctx, adapter.OwnedMappingPageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.NextCursor != "" {
		t.Fatalf("owned mappings page = %#v", page)
	}
	mapping := page.Items[0]
	if mapping.BindingKey != binding.BindingKey || mapping.DeviceID != binding.DeviceID ||
		mapping.EntityKey != binding.Entities[0].Key || mapping.EntityID != binding.Entities[0].EntityID {
		t.Fatalf("owned mapping = %#v, binding = %#v", mapping, binding)
	}

	if closeErr := session.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	stopCoreAndWait(t, stopCore, runErrors)

	waitForOwnedMappingsSubscriptionCount(t, server, probeSubject, 0)
}

func waitForOwnedMappingsServer(
	t *testing.T,
	server *natsserver.Server,
	probeSubject string,
	runErrors <-chan error,
) {
	t.Helper()
	waitForMatrixCondition(t, 30*time.Second, func() (bool, error) {
		select {
		case runErr := <-runErrors:
			if runErr != nil {
				return false, runErr
			}
			return false, context.Canceled
		default:
		}
		subscriptions, err := server.Subsz(&natsserver.SubszOptions{
			Subscriptions: true,
			Test:          probeSubject,
		})
		if err != nil {
			return false, err
		}
		return subscriptions.Total == 1, nil
	})
}

func waitForOwnedMappingsSubscriptionCount(
	t *testing.T,
	server *natsserver.Server,
	probeSubject string,
	want int,
) {
	t.Helper()
	waitForMatrixCondition(t, 5*time.Second, func() (bool, error) {
		subscriptions, err := server.Subsz(&natsserver.SubszOptions{
			Subscriptions: true,
			Test:          probeSubject,
		})
		if err != nil {
			return false, err
		}
		return subscriptions.Total == want, nil
	})
}

func stopCoreAndWait(t *testing.T, stopCore context.CancelFunc, runErrors <-chan error) {
	t.Helper()
	stopCore()
	select {
	case err := <-runErrors:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("hearthd did not stop")
	}
}
