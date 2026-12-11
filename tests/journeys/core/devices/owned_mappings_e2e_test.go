//go:build e2e

package devices_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"

	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

func TestRunListsOwnedMappingsAndDrainsEndpoint(t *testing.T) { //nolint:paralleltest // Runs a complete Core process.
	server := coreharness.StartNATS(t)

	probeSubject, err := natswire.OwnedMappingsSubject(
		"inventory-probe", "run_01890f47-7a6b-7c4d-8e9f-0123456789ab",
	)
	if err != nil {
		t.Fatal(err)
	}
	core := coreharness.Start(t, coreharness.Config(t, server.ClientURL()))

	waitForOwnedMappingsServer(t, server, probeSubject, core)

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
	core.Stop(t)

	waitForOwnedMappingsSubscriptionCount(t, server, probeSubject, 0)
}

func waitForOwnedMappingsServer(
	t *testing.T,
	server *natsserver.Server,
	probeSubject string,
	core *coreharness.Core,
) {
	t.Helper()
	coreharness.Eventually(t, 30*time.Second, func() (bool, error) {
		select {
		case <-core.Done():
			return false, errors.Join(errors.New("Core exited before owned mappings"), core.Err())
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
	coreharness.Eventually(t, 5*time.Second, func() (bool, error) {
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
