package zigbee2mqtt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

type mappingKey struct {
	binding string
	entity  string
}

type runtimeDevice struct {
	bindingKey  string
	ieeeAddress string
	friendly    string
	entities    []runtimeEntity
}

type routeSnapshot struct {
	routes        map[string]commandRoute
	refreshRoutes map[string]commandRoute
	devices       map[string]runtimeDevice
}

// reconcile registers discovered devices under ctx. parent is the run context
// whose cancellation is Adapter shutdown, so the reconcile span records
// shutdown as cancellation rather than as success.
func (z2m *Adapter) reconcile(
	parent context.Context,
	ctx context.Context,
	generation uint64,
	connection mqttConnection,
	disconnect context.CancelCauseFunc,
	state *connectionSync,
) (err error) {
	if state.inventory == nil {
		return nil
	}

	ctx, span := adapter.StartCycle(ctx, "adapter.reconcile")
	discovered := len(state.inventory.Devices) + len(state.inventory.Rejections)
	registered := 0
	defer func() {
		span.SetAttributes(
			attribute.Int("hearth.reconcile.discovered", discovered),
			attribute.Int("hearth.reconcile.registered", registered),
			attribute.Int("hearth.reconcile.rejected", discovered-registered),
		)
		// A completed reconcile succeeded even if shutdown began just after it.
		if err == nil {
			adapter.EndCycle(span, "")
			return
		}
		adapter.FinishCycle(parent, span, cycleErrorCode(err))
	}()

	snapshot, err := z2m.buildRouteSnapshot(ctx, generation, *state.inventory)
	if err != nil {
		return err
	}
	revision, err := z2m.activateRoutes(ctx, generation, connection, disconnect, snapshot)
	if err != nil {
		return err
	}
	state.snapshot = snapshot
	state.routeRevision = revision
	registered = len(snapshot.devices)
	if err = z2m.session.SetHealth(ctx, adapter.HealthReport{
		Status: adapter.HealthHealthy, SourceObservedAt: time.Now().UTC(),
	}); err != nil {
		_ = z2m.invalidateRoutes(ctx, generation, err)
		state.snapshot = routeSnapshot{routes: make(map[string]commandRoute), devices: make(map[string]runtimeDevice)}
		state.routeRevision = 0
		return &sessionOperationError{operation: "report healthy Zigbee2MQTT bridge", err: err}
	}
	if err = z2m.replayPendingAvailability(ctx, state, snapshot); err != nil {
		return err
	}
	if err = z2m.replayPendingState(ctx, generation, state); err != nil {
		return err
	}
	if err = z2m.requestCurrentState(ctx, connection, *state.inventory, snapshot); err != nil {
		return err
	}
	z2m.logReconcileCompleted(ctx, snapshot, discovered-registered)
	return nil
}

func (z2m *Adapter) activateRoutes(
	ctx context.Context,
	generation uint64,
	connection mqttConnection,
	disconnect context.CancelCauseFunc,
	snapshot routeSnapshot,
) (uint64, error) {
	result := make(chan routeActivationResult, 1)
	event := routesActivated{
		generation: generation,
		connection: connection,
		disconnect: disconnect,
		snapshot:   snapshot,
		result:     result,
	}
	select {
	case z2m.runtimeEvents <- event:
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-z2m.runtimeDone:
		return 0, errors.New("Zigbee2MQTT runtime stopped")
	}
	select {
	case activation := <-result:
		return activation.revision, activation.err
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-z2m.runtimeDone:
		return 0, errors.New("Zigbee2MQTT runtime stopped")
	}
}

func (z2m *Adapter) buildRouteSnapshot(
	ctx context.Context,
	generation uint64,
	inventory inventoryDiscovery,
) (routeSnapshot, error) {
	snapshot := routeSnapshot{
		routes: make(map[string]commandRoute), devices: make(map[string]runtimeDevice),
		refreshRoutes: make(map[string]commandRoute),
	}
	for _, rejection := range inventory.Rejections {
		z2m.logIsolatedDevice(ctx, rejection.Code)
	}
	for _, device := range inventory.Devices {
		binding, registerErr := z2m.session.Register(ctx, device.Registration)
		if registerErr != nil {
			if rejected, ok := errors.AsType[*adapter.RegistrationRejectedError](registerErr); ok {
				z2m.logIsolatedDevice(ctx, string(rejected.Code))
				continue
			}
			return routeSnapshot{}, &sessionOperationError{
				operation: "register Zigbee2MQTT Device",
				err:       registerErr,
			}
		}
		for _, entity := range binding.Entities {
			z2m.rememberMapping(adapter.OwnedMapping{
				BindingKey: binding.BindingKey,
				DeviceID:   binding.DeviceID,
				EntityKey:  entity.Key,
				EntityID:   entity.EntityID,
			})
		}
		runtime, runtimeErr := runtimeDeviceFromBinding(device, binding)
		if runtimeErr != nil {
			z2m.logIsolatedDevice(ctx, "invalid_registration")
			continue
		}
		snapshot.devices[runtime.friendly] = runtime
		for _, entity := range runtime.entities {
			route := commandRoute{
				entityID: entity.entityID, ieeeAddress: runtime.ieeeAddress, friendlyName: runtime.friendly,
				entity: entity, connectionGeneration: generation,
			}
			snapshot.refreshRoutes[entity.entityID] = route
			if entity.plan.TranslateCommand == nil {
				continue
			}
			snapshot.routes[entity.entityID] = route
		}
	}
	return snapshot, nil
}

func (z2m *Adapter) replayPendingAvailability(
	ctx context.Context,
	state *connectionSync,
	snapshot routeSnapshot,
) error {
	for _, entry := range state.pending {
		if _, kind := classifyDeviceTopic(
			z2m.config.BaseTopic,
			entry.message.Topic,
			snapshot.devices,
		); kind == deviceTopicAvailability {
			if err := z2m.cacheAvailability(state, entry.message, snapshot.devices); err != nil {
				z2m.logger.WarnContext(
					ctx,
					"ignored invalid Zigbee2MQTT availability",
					slog.String(eventKey, "adapter.availability_ignored"),
					slog.String("error_code", "invalid_availability"),
				)
			}
		}
	}
	return z2m.reportReconciledAvailability(ctx, *state.inventory, snapshot, state.availability)
}

// replayPendingState replays the queued State and preserved Event occurrence
// messages in upstream arrival order, then clears the queue. Availability was
// already replayed into one reconciled evidence batch, so it is skipped here.
func (z2m *Adapter) replayPendingState(
	ctx context.Context,
	generation uint64,
	state *connectionSync,
) error {
	for _, entry := range state.pending {
		if _, kind := classifyDeviceTopic(
			z2m.config.BaseTopic,
			entry.message.Topic,
			state.snapshot.devices,
		); kind == deviceTopicState {
			if err := z2m.processDeviceMessage(ctx, generation, state, entry.message); err != nil {
				return err
			}
		}
	}
	state.clearPending()
	return nil
}

func (z2m *Adapter) requestCurrentState(
	ctx context.Context,
	connection mqttConnection,
	inventory inventoryDiscovery,
	snapshot routeSnapshot,
) error {
	for _, discovered := range inventory.Devices {
		device, exists := snapshot.devices[discovered.FriendlyName]
		if !exists {
			continue
		}
		for _, entity := range device.entities {
			if len(entity.plan.GetProperties) == 0 {
				continue
			}
			if err := publishGet(
				ctx,
				connection,
				z2m.config.BaseTopic,
				device.friendly,
				entity.plan.GetProperties,
			); err != nil {
				return err
			}
		}
	}
	return nil
}

func (z2m *Adapter) listOwnedMappings(ctx context.Context) ([]adapter.OwnedMapping, error) {
	var result []adapter.OwnedMapping
	cursor := ""
	seen := make(map[string]struct{})
	for {
		page, err := z2m.session.ListOwnedMappings(ctx, adapter.OwnedMappingPageRequest{
			Limit: mappingPageLimit, Cursor: cursor,
		})
		if err != nil {
			return nil, err
		}
		result = append(result, page.Items...)
		if page.NextCursor == "" {
			return result, nil
		}
		if page.NextCursor == cursor {
			return nil, errors.New("owned mapping pagination did not advance")
		}
		if _, duplicate := seen[page.NextCursor]; duplicate {
			return nil, errors.New("owned mapping pagination repeated a cursor")
		}
		seen[page.NextCursor] = struct{}{}
		cursor = page.NextCursor
	}
}

func runtimeDeviceFromBinding(device discoveredDevice, binding adapter.Binding) (runtimeDevice, error) {
	if binding.BindingKey != device.Registration.BindingKey {
		return runtimeDevice{}, errors.New("registration Binding key mismatch")
	}
	byKey := make(map[string]adapter.EntityBinding, len(binding.Entities))
	for _, entity := range binding.Entities {
		if entity.Key == "" || entity.EntityID == "" {
			return runtimeDevice{}, errors.New("registration returned an empty Entity mapping")
		}
		if _, duplicate := byKey[entity.Key]; duplicate {
			return runtimeDevice{}, errors.New("registration returned duplicate Entity keys")
		}
		byKey[entity.Key] = entity
	}
	runtime := runtimeDevice{
		bindingKey: device.Registration.BindingKey, ieeeAddress: device.IEEEAddress,
		friendly: device.FriendlyName, entities: make([]runtimeEntity, 0, len(device.Entities)),
	}
	for _, planned := range device.Entities {
		mapped, exists := byKey[planned.Descriptor.Key]
		if !exists {
			return runtimeDevice{}, fmt.Errorf("registration omitted Entity key %q", planned.Descriptor.Key)
		}
		runtime.entities = append(runtime.entities, runtimeEntity{plan: planned, entityID: mapped.EntityID})
	}
	return runtime, nil
}

func (z2m *Adapter) rememberMapping(mapping adapter.OwnedMapping) {
	key := mappingKey{binding: mapping.BindingKey, entity: mapping.EntityKey}
	if _, exists := z2m.knownMappings[key]; !exists {
		z2m.knownOrder = append(z2m.knownOrder, key)
	}
	z2m.knownMappings[key] = mapping
}

func publishGet(
	ctx context.Context,
	connection mqttConnection,
	base, friendly string,
	properties []string,
) error {
	values := make(map[string]string, len(properties))
	for _, property := range properties {
		values[property] = ""
	}
	payload, err := json.Marshal(values)
	if err != nil {
		return err
	}
	return connection.Publish(ctx, base+"/"+friendly+"/get", mqttQoS, false, payload)
}
