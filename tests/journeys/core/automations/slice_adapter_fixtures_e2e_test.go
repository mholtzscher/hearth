//go:build e2e

package automations_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"

	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest/scripted"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

const (
	sliceAdapterID = "simulator"
	// sliceEntityEventSinglePress and sliceEntityEventDoublePress are the
	// synthetic Entity Event names the slice Devices advertise in support and
	// tests report.
	sliceEntityEventSinglePress = "single_press"
	sliceEntityEventDoublePress = "double_press"
)

// sliceAdapter is one running simulator adapter bound to Core: its registered
// power and event-source Entity identities, the live Session and simulator used
// to publish trigger evidence, and a stop that joins the command subscription.
// Both fact families share one adapter because A14 proves the same
// producer→broker→admission→Command path for an Observation and an Entity Event.
type sliceAdapter struct {
	powerEntityID string
	eventEntityID string
	session       *adapter.Session
	runtime       *scripted.Runtime
	stop          func()
}

func (slice sliceAdapter) publish(ctx context.Context) (adapter.ObservationID, error) {
	return slice.session.PublishObservation(ctx, adapter.Observation{
		EntityID: slice.powerEntityID, Value: json.RawMessage("true"),
		AdapterReceivedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func (slice sliceAdapter) emit(ctx context.Context, name string) (adapter.EntityEventID, error) {
	publication, err := slice.runtime.PublishNow(
		ctx, slice.eventEntityID, json.RawMessage(fmt.Sprintf(`{"name":%q}`, name)),
	)
	return publication.EventID, err
}

func sliceEntityEventsDevice(bindingKey, name string) scripted.DeviceSpec {
	return scripted.DeviceSpec{
		BindingKey: bindingKey,
		Name:       name,
		Kind:       "light",
		Entities: []scripted.EntitySpec{
			{
				Key:  "power",
				Name: "Power",
				Type: "hearth.power/v1",
				Support: map[string]any{
					"state":      map[string]any{},
					"operations": map[string]any{"set": map[string]any{}},
				},
				Initial: false,
			},
			{
				Key:  "events",
				Name: "Events",
				Type: "hearth.enumevent/v1",
				Support: map[string]any{
					"state":      map[string]any{},
					"operations": map[string]any{},
					"events": map[string]any{
						"names": []any{sliceEntityEventSinglePress, sliceEntityEventDoublePress},
					},
				},
			},
		},
	}
}

func startSliceAdapter(
	ctx context.Context,
	t *testing.T,
	server *natsserver.Server,
	httpAddress string,
) sliceAdapter {
	t.Helper()
	session, err := adapter.Connect(ctx, adapter.Config{
		AdapterID: sliceAdapterID, SoftwareName: "hearth-automation-slice",
		SoftwareVersion: "0.1.0", NATSURL: server.ClientURL(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	scriptedRuntime, err := scripted.New(session, []scripted.DeviceSpec{
		sliceEntityEventsDevice("office-light", "Office light"),
	})
	if err != nil {
		t.Fatal(err)
	}
	registrations := scriptedRuntime.Registrations()
	bindings := make([]adapter.Binding, 0, len(registrations))
	for _, registration := range registrations {
		binding, registerErr := session.Register(ctx, registration)
		if registerErr != nil {
			t.Fatal(registerErr)
		}
		bindings = append(bindings, binding)
	}
	if attachErr := scriptedRuntime.Attach(bindings); attachErr != nil {
		t.Fatal(attachErr)
	}
	powerEntityID := string(bindingEntityID(t, bindings[0], "power"))
	eventEntityID := string(bindingEntityID(t, bindings[0], "events"))
	if powerEntityID == eventEntityID {
		t.Fatalf("registration reused one Entity ID for power and events: %s", powerEntityID)
	}
	if initializeErr := scriptedRuntime.Initialize(ctx); initializeErr != nil {
		t.Fatal(initializeErr)
	}
	serveContext, stopServe := context.WithCancel(ctx)
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = session.ServeCommands(serveContext, scriptedRuntime.CommandHandler())
	}()
	// The command subject needs the Adapter runtime identity Core assigned, so
	// the barrier reads it from the running Core instead of guessing.
	runtimeID := waitForAdapterRuntime(ctx, t, httpAddress, sliceAdapterID)
	waitForCommandSubscription(t, server, sliceAdapterID, runtimeID, powerEntityID)
	return sliceAdapter{
		powerEntityID: powerEntityID,
		eventEntityID: eventEntityID,
		session:       session,
		runtime:       scriptedRuntime,
		stop: func() {
			stopServe()
			<-served
			if closeErr := session.Close(); closeErr != nil {
				t.Errorf("close slice Adapter Session: %v", closeErr)
			}
		},
	}
}

func waitForAdapterRuntime(
	ctx context.Context,
	t *testing.T,
	httpAddress, adapterID string,
) string {
	t.Helper()
	var runtimeID string
	coreharness.Eventually(t, 10*time.Second, func() (bool, error) {
		response := sliceRequest(ctx, t, http.MethodGet, httpAddress, "/v1/adapters/"+adapterID, nil)
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return false, nil
		}
		var body struct {
			Health struct {
				Runtime *struct {
					ID string `json:"id"`
				} `json:"runtime"`
			} `json:"health"`
		}
		if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
			return false, err
		}
		if body.Health.Runtime == nil || body.Health.Runtime.ID == "" {
			return false, nil
		}
		runtimeID = body.Health.Runtime.ID
		return true, nil
	})
	if runtimeID == "" {
		t.Fatal("adapter never reported a runtime identity")
	}
	return runtimeID
}

func waitForCommandSubscription(
	t *testing.T,
	server *natsserver.Server,
	adapterID, runtimeID, entityID string,
) {
	t.Helper()
	subject, err := natswire.CommandSubject(adapterID, runtimeID, entityID, "set")
	if err != nil {
		t.Fatal(err)
	}
	coreharness.Eventually(t, 10*time.Second, func() (bool, error) {
		subscriptions, subscriptionsErr := server.Subsz(&natsserver.SubszOptions{
			Subscriptions: true,
			Test:          subject,
		})
		if subscriptionsErr != nil {
			return false, subscriptionsErr
		}
		return subscriptions.Total > 0, nil
	})
}
