# Z-Wave JS Adapter implementation spec

**Status:** Draft for review; D1-D5 implemented, and the schema-29 DTO assumptions were corrected against tagged upstream sources (see Evidence for source-derived DTO shapes)
**Type:** Feature plan
**Effort:** XL, approximately 5 to 8 focused days at 60% confidence
**Date:** 2026-09-15
**Baseline:** branch `zwave` at `c8abc58`
**Depends on:** the existing Adapter SDK, Adapter-owned mapping inventory, multi-Entity registration, Adapter health, and Entity availability
**Target evidence:** an existing household Z-Wave network managed by Z-Wave JS UI; one binary switch and one multilevel dimmer. Not yet collected: every shape in this spec is derived from upstream source and scripted fixtures, not from this household.

## Problem

Hearth cannot natively observe or control devices on the household's existing Z-Wave network. Re-pairing that network would be disruptive and would risk losing security-key continuity, so Hearth needs a first-party Adapter that uses the operator-managed Z-Wave JS UI service without taking ownership of the controller, network cache, security keys, inclusion, exclusion, or interviews.

The first useful slice is deliberately narrow: discover every ready Binary Switch and Multilevel Switch endpoint, preserve stable Hearth identity while the node remains in the same Z-Wave network, project power and native dimmer level, report health and availability, and execute observed Commands using a fresh post-dispatch poll. Z-Wave-specific node, endpoint, Command Class, and Value ID concepts remain private to the Adapter.

## Decision and scope

Add `hearth-adapter-zwavejs`, a stateless Go process that connects to the schema-versioned `@zwave-js/server` WebSocket exposed by Z-Wave JS UI:

```text
Hearth HTTP -> hearthd -> native Core NATS -> Go Adapter SDK Session
    -> hearth-adapter-zwavejs -> Z-Wave JS server WebSocket
    -> Z-Wave JS UI -> controller -> existing Z-Wave network -> device
```

Use API schema version 29. It supplies endpoint state, string interview stages, endpoint labels, `node.poll_value`, and structured `node.set_value` results while avoiding dependence on newer unrelated fields. Z-Wave JS server 3.10.1 declares `minSchemaVersion` 0 and `maxSchemaVersion` 50, so schema 29 sits inside the range it advertises. A server is compatible when its version frame contains `minSchemaVersion <= 29 <= maxSchemaVersion` and its `homeId` agrees with the start-listening snapshot.

The WebSocket boundary is preferred over Z-Wave JS UI's MQTT gateway because it provides:

- an explicit API schema compatibility range;
- correlated request/result messages;
- one `start_listening` operation that returns a complete snapshot and then enables events without an asynchronous gap in the server implementation;
- direct `node.poll_value` reads for fresh Command evidence;
- no second broker contract, retained-message policy, topic-mode setting, or MQTT API emulation.

The trade-off is that the embedded server has no authentication or TLS. V1 accepts only plain `ws://` on loopback or a trusted private network. Z-Wave JS UI, its WebSocket listener, Hearth NATS, and the Adapter must not be exposed to an untrusted network.

### V1 includes

- automatic discovery of every ready, always-listening, non-controller node endpoint with a valid Binary Switch or Multilevel Switch value pair;
- one Hearth Device per Z-Wave node, with root and endpoint-scoped Entities;
- `hearth.power/v1` for Binary Switch and Multilevel Switch power behavior;
- `hearth.brightness/v1` with native `maximum: 99` and `step: 1` for Multilevel Switch;
- startup and topology reconciliation against Adapter-owned mappings;
- ordinary Observations from snapshots and live `value added` or `value updated` events;
- Central Scene (Command Class 91) taps as Entity Events from event-only `hearth.enum_event/v1` Entities, published from live `value notification` events only;
- observed Commands accepted after a successful upstream set and satisfied only by a fresh correlated `node.poll_value` result;
- Adapter health and explicit per-Entity availability;
- scripted WebSocket integration tests, sanitized server transcripts, and read-only then explicitly approved real-device validation.

### V1 defers

- inclusion, exclusion, SmartStart, failed-node replacement, interviews, healing or route rebuilding, firmware updates, controller backup and restore, and security-key management;
- locks, covers, thermostats, fans, scenes, notifications, meters, sensors, configuration parameters, associations, and controller Events;
- Z-Wave Long Range-specific behavior beyond accepting a node ID that fits the protocol payload;
- automatic canonical-identity transfer after exclusion/re-inclusion or controller replacement;
- MQTT gateway, Socket.IO, REST, TLS, authentication, reverse-proxy configuration, and untrusted-network exposure;
- battery-powered or sleeping scene controllers (remotes), which stay excluded by the eligibility rules;
- sleeping or wake-up-queued actuators, transitions, dimmer values above 99, configurable level scaling, and optimistic Command satisfaction;
- a generic WebSocket platform package, Core changes, new Entity types, persistence changes, or a frontend change.

## Solution space and trade-offs

| Option | Strengths | Weaknesses | Decision |
|---|---|---|---|
| Z-Wave JS server WebSocket | Versioned schema, correlated RPC, atomic snapshot/listen shape, direct poll, existing Go WebSocket dependency | No auth/TLS; coupled to server schema | **Choose** |
| Z-Wave JS UI MQTT gateway | Familiar broker operations; retained values; Value ID topics | Unversioned topic contract, several required UI settings, awkward request correlation, retained-state races | Reject for v1 |
| Z-Wave JS UI Socket.IO | Full UI-facing API and authentication | Internal UI protocol, expiring JWT, weaker snapshot/subscription contract | Reject |
| One configured node | Smallest implementation | Avoids proving discovery and mapping reconciliation, then requires redesign | Reject |

| Chose | Over | Because |
|---|---|---|
| Native brightness 0–99 | Percent 0–100 | Hearth's observed outcome requires exact equality; 101 canonical values cannot round-trip through 100 native levels |
| All eligible nodes | An allowlist | Existing complete inventory and stable network/node identity make automatic discovery useful without adding configuration state |
| Poll results for Command evidence | Matching `value updated` events | Z-Wave JS server enables post-set value-update emission by default, so an event can be an upstream echo rather than a device read |
| One Device per node | One Device per endpoint | Endpoints are independently addressable Entities but still belong to one physical Z-Wave node |

## Operator and configuration contract

Owner: `adapters/zwavejs/app/config.go`.

```go
type Config struct {
    AdapterID string        `yaml:"adapter_id"`
    NATSURL   string        `yaml:"nats_url"`
    ZWaveJS   ZWaveJSConfig `yaml:"zwave_js"`
}

type ZWaveJSConfig struct {
    URL string `yaml:"url"`
}
```

Validation requires:

- `adapter_id` satisfies Hearth's subject-safe slug rule;
- `nats_url` satisfies existing NATS URL validation;
- `zwave_js.url` is an absolute lowercase `ws://` URL with an explicit host and port;
- the URL has no user info, query, or fragment and has either an empty path or `/`;
- `wss://`, credentials, tokens, and certificate fields are rejected in v1.

Example `configs/zwavejs.example.yaml`:

```yaml
adapter_id: zwavejs
nats_url: nats://127.0.0.1:4222
zwave_js:
  url: ws://127.0.0.1:3000
```

Z-Wave JS UI must have its Z-Wave JS server enabled and reachable only through a trusted network boundary. The Adapter never reads or receives S0/S2 keys. Z-Wave JS UI must already possess the controller's existing network cache and matching security keys; preserving those remains an operator responsibility.

Disabling optimistic value updates in Z-Wave JS UI is recommended to reduce transient upstream echoes, but it is not a correctness dependency: Command satisfaction uses only a correlated `node.poll_value` result. The Adapter never interprets target-value events as State.

## Upstream protocol contract

All DTOs are private to `adapters/zwavejs/provider`. JSON decoding ignores unknown fields but strictly validates every consumed field. The WebSocket read limit is 16 MiB; an oversized frame terminates that connection generation and reports the Adapter unhealthy.

### Handshake and result envelope

On connection the server sends:

```go
type serverVersion struct {
    Type             string `json:"type"`
    DriverVersion    string `json:"driverVersion"`
    ServerVersion    string `json:"serverVersion"`
    HomeID           *uint32 `json:"homeId"`
    MinSchemaVersion *int   `json:"minSchemaVersion"`
    MaxSchemaVersion *int   `json:"maxSchemaVersion"`
}

type requestEnvelope struct {
    MessageID string `json:"messageId"`
    Command   string `json:"command"`
}

type resultEnvelope struct {
    Type              string          `json:"type"`
    MessageID         string          `json:"messageId"`
    Success           bool            `json:"success"`
    Result            json.RawMessage `json:"result,omitempty"`
    ErrorCode         string          `json:"errorCode,omitempty"`
    ZWaveErrorCode    *int            `json:"zwaveErrorCode,omitempty"`
    ZWaveErrorMessage string          `json:"zwaveErrorMessage,omitempty"`
    // Emitted only from schema 32; decoded defensively and never required.
    ZWaveErrorCodeName string         `json:"zwaveErrorCodeName,omitempty"`
    Message           string          `json:"message,omitempty"`
}
```

**Corrected against source.** Schema 29 reports every failure through one shape only: `{"type":"result","success":false,"messageId":...,"errorCode":"zwave_error","zwaveErrorCode":<number>,"zwaveErrorMessage":"<text>"}`. `zwave-js-server@3.10.1` routes both `sendResultError` and `sendResultZWaveError` into that encoding while `schemaVersion <= 31`, so a schema-29 failure carries `zwaveErrorMessage` and never a bare `message`, and it carries no `zwaveErrorCodeName` (that field and the generic `message` field appear only from schema 32). A client must therefore read diagnostic text from `zwaveErrorMessage`.

The client requires the first frame to be `type:"version"`, requires a non-nil Home ID, verifies schema 29 compatibility, sends `initialize` with schema 29 and `additionalUserAgentComponents:{"hearth":"0.1.0"}`, waits for success, then sends `start_listening` and waits for the complete snapshot result.

Every request has a monotonically increasing decimal `messageId` unique within the connection. One reader goroutine owns frame reads, routes results to bounded one-shot waiters, and sends validated Events to the runtime coordinator. Unknown result IDs, duplicate results, malformed frames (including missing node inventories and consumed node Events without a positive node ID), unexpected binary frames, and event-queue overflow terminate the connection rather than silently losing protocol state. An explicit empty `nodes` array is valid; missing or `null` is not. The initial version frame and `initialize`/`start_listening` handshake have a bounded timeout so a silent peer enters the reconnect loop.

### Snapshot and node/value shapes

```go
type networkSnapshot struct {
    State struct {
        Controller controllerState `json:"controller"`
        Nodes      []nodeState     `json:"nodes"`
    } `json:"state"`
}

type controllerState struct {
    HomeID *uint32 `json:"homeId"`
}

type nodeState struct {
    NodeID         int             `json:"nodeId"`
    Ready          bool            `json:"ready"`
    Status         int             `json:"status"`
    InterviewStage string          `json:"interviewStage"`
    IsController   bool            `json:"isControllerNode"`
    IsListening    bool            `json:"isListening"`
    Name           string          `json:"name"`
    Location       string          `json:"location"`
    Label          string          `json:"label"`
    ManufacturerID *int            `json:"manufacturerId"`
    ProductType    *int            `json:"productType"`
    ProductID      *int            `json:"productId"`
    Endpoints      []endpointState `json:"endpoints"`
    Values         []valueState    `json:"values"`
}

type endpointState struct {
    Index         int    `json:"index"`
    EndpointLabel string `json:"endpointLabel"`
}

type valueID struct {
    CommandClass int             `json:"commandClass"`
    Endpoint     int             `json:"endpoint,omitempty"`
    Property     valueProperty   `json:"property"`
    PropertyKey  json.RawMessage `json:"propertyKey,omitempty"`
}

// valueProperty records a string property name, or records that the upstream
// name was a JSON number without failing the enclosing node frame.
type valueProperty struct {
    Name    string
    Numeric bool
}

type valueMetadata struct {
    Type      string   `json:"type"`
    Readable  bool     `json:"readable"`
    Writeable bool     `json:"writeable"`
    Min       *float64 `json:"min,omitempty"`
    Max       *float64 `json:"max,omitempty"`
}

type valueState struct {
    valueID
    Metadata valueMetadata  `json:"metadata"`
    Value    json.RawMessage `json:"value,omitempty"`
}
```

`propertyKey`, numeric property names, unknown metadata types, malformed metadata, non-finite numbers, duplicate Value IDs, duplicate endpoint indexes, and ambiguous current/target pairs isolate the affected endpoint capability. Binary planning requires metadata type `boolean`; multilevel planning requires metadata type `number`, including when a target has no current value from which a type could be inferred. Invalid candidates do not discard valid sibling endpoints. Unknown Command Classes and properties are ignored.

### Consumed commands

```go
type initializeRequest struct {
    requestEnvelope
    SchemaVersion                 int               `json:"schemaVersion"`
    AdditionalUserAgentComponents map[string]string `json:"additionalUserAgentComponents"`
}

type nodeSetValueRequest struct {
    requestEnvelope
    NodeID  int             `json:"nodeId"`
    ValueID valueID         `json:"valueId"`
    Value   json.RawMessage `json:"value"`
}

type nodeSetValueResult struct {
    Result struct {
        Status json.RawMessage `json:"status"`
    } `json:"result"`
}

type nodePollValueRequest struct {
    requestEnvelope
    NodeID  int     `json:"nodeId"`
    ValueID valueID `json:"valueId"`
}

type nodePollValueResult struct {
    Value json.RawMessage `json:"value,omitempty"`
}

```

Successful set statuses are exactly the numeric schema-29 encodings of `Working` (`1`), `SuccessUnsupervised` (`254`), and `Success` (`255`). Every other status, no status at all, and a string status are upstream rejections; success is never inferred from a non-empty result. A successful `node.set_value` frame is doubly wrapped because `SetValueResultType` is itself `{result: SetValueResult}` and the transport envelope adds another `result`: `{"type":"result","success":true,"messageId":...,"result":{"result":{"status":255}}}`. A `remainingDuration` or `message` property may accompany the status and is ignored by v1.

`node.poll_value` returns the freshly read value in its correlated result. It is the only upstream report eligible for Command-linked evidence. Topology changes are reconciled from a new `start_listening` snapshot on a new connection; the Adapter does not request `node.get_state`.

### Consumed events

```go
type serverEvent struct {
    Type  string `json:"type"`
    Event struct {
        Source string          `json:"source"`
        Event  string          `json:"event"`
        NodeID int             `json:"nodeId,omitempty"`
        Node   json.RawMessage `json:"node,omitempty"`
        State  json.RawMessage `json:"nodeState,omitempty"`
        Args   json.RawMessage `json:"args,omitempty"`
    } `json:"event"`
}

type valueEventArgs struct {
    valueID
    NewValue json.RawMessage `json:"newValue"`
}

// Central Scene taps use a separate decoder; valueEventArgs rejects every keyed Value ID.
type sceneEventArgs struct {
    Endpoint int
    Key      string          // propertyKey, a JSON string of decimal digits
    Value    json.RawMessage // "value" of a value notification
}
```

**Corrected against source.** Controller `node added` and `node removed` carry no top-level `nodeId`: the payload embeds the whole node dump under `event.node`, so the node ID is read from `event.node.nodeId`. Node-sourced Events (`ready`, `value updated`, `sleep`, and the rest) do carry `nodeId`, which is why this DTO keeps the field optional. Schema 29 `node removed` carries `reason` (`RemoveNodeReason`); the `replaced` boolean it replaced belongs to schema 28 and earlier. The `ready` Event carries its refreshed dump under `event.nodeState`.

V1 consumes controller `node added` and `node removed`, node `ready`, `interview completed`, `value added`, `value updated`, `value removed`, `metadata updated`, `wake up`, `sleep`, `alive`, and `dead`, plus node `value notification`. Node add/remove, ready/interview, removal/metadata, and status Events end the current connection generation; reconnect obtains a complete `start_listening` snapshot before restoring routes. A `value added` Event triggers this only for an unkeyed Binary Switch or Multilevel Switch `currentValue` or `targetValue`, including either half of an incomplete pair; a `value added` Event for a Central Scene `scene` Value with a decimal-digit `propertyKey` does the same, so a newly appearing scene gets planned; `slowRefresh` and unrelated values do not interrupt the connection. `value updated` Events project ordinary State and hint accepted Command polls without reconnecting. A node `value notification` Event for Command Class 91, property `scene`, and a string `propertyKey` is a tap and publishes one Entity Event (see Central Scene Entity Events); every other `value notification` is ignored with a bounded diagnostic. A `sleep` Event immediately invalidates all routes while reconciling so v1 cannot send wake-up-queued writes. Unknown Events are ignored with bounded diagnostics.

## Discovery, identity, and reconciliation

### Network identity

The normalized network identity is the lowercase, zero-padded eight-digit hexadecimal Home ID. The version frame and snapshot controller Home ID must agree.

At each Hearth runtime the Adapter first pages through `Session.ListOwnedMappings`. Existing Z-Wave Binding keys owned by this Adapter must all carry one network identity. If that identity differs from the connected Home ID, the Adapter reports `adapter.hearth-adapter-zwavejs.network_identity_mismatch`, registers nothing, publishes no Observations, and waits for the operator to restore the intended Z-Wave JS UI target or configure a new `adapter_id` for the other network.

This prevents accidentally repointing one Adapter instance at another controller from silently reusing node-number-shaped identities.

### Binding and Entity identity

For Home ID `1a2b3c4d`, node 23, root endpoint 0, and endpoint 1:

| Resource | Root | Endpoint 1 |
|---|---|---|
| Binding key | `zwave-1a2b3c4d-node-23` | same Binding |
| Device external ID | `1a2b3c4d/node/23` | same Device |
| Power Entity key | `power` | `power-ep1` |
| Brightness Entity key | `brightness` | `brightness-ep1` |
| Power external ID | `1a2b3c4d/node/23/ep/0/power` | `1a2b3c4d/node/23/ep/1/power` |
| Brightness external ID | `1a2b3c4d/node/23/ep/0/brightness` | `1a2b3c4d/node/23/ep/1/brightness` |

Node names, locations, labels, manufacturer/product identifiers, driver versions, and controller hardware identifiers never enter Binding keys or external IDs. They are mutable or non-unique metadata.

Exclusion/re-inclusion normally assigns a different node ID. When it does, v1 creates a new Binding and canonical Device; the old Device remains unavailable. A controller may later reuse a removed node's ID, and Z-Wave exposes no universal immutable physical-device identifier with which this stateless Adapter can distinguish an offline same-model replacement. V1 therefore defines identity as the Home-ID/node-ID network slot: reuse of the same slot reuses canonical identity. Before removing a node, the operator must disable its Hearth Entities; reusing that slot safely requires explicit reconciliation support, which is deferred. Product fingerprints are retained only as diagnostics and are never used for automatic rebinding.

### Eligibility and planning

A node is eligible when it is not the controller, `isListening` is true, `ready` is true, `interviewStage` is `Complete`, and at least one endpoint produces a valid plan. Command routes require `Awake` or `Alive` status. V1 excludes sleeping and frequently-listening actuators so Z-Wave JS cannot place a Hearth write into a wake-up queue that may execute after the Command deadline. A `sleep` or `dead` Event invalidates the current connection's routes; a new snapshot must prove eligibility before routing resumes.

Command Class constants are:

```go
const (
    commandClassBinarySwitch     = 37
    commandClassMultilevelSwitch = 38
    commandClassCentralScene     = 91
)
```

For each endpoint:

1. A Binary Switch power plan requires one readable boolean `currentValue` and one writeable boolean `targetValue` for Command Class 37.
2. A Multilevel Switch brightness plan requires one readable numeric `currentValue` with bounds exactly 0–99 and one writeable numeric `targetValue` for Command Class 38. It registers `hearth.brightness/v1` support `{"state":{"maximum":99},"operations":{"set":{"step":1}}}`.
3. A Multilevel Switch also provides power when no valid Binary Switch pair exists on that endpoint. State is `currentValue > 0`; off writes numeric `0`; on writes numeric `255`, the Command Class restore-previous-level value. A fresh polled `currentValue` greater than zero satisfies on, while exactly zero satisfies off.
4. If both Command Classes are valid, Binary Switch owns power and Multilevel Switch owns brightness.
5. Basic Command Class, `targetValue` reports, duration, restore-previous values observed as current State, non-integral levels, and values outside 0–99 produce no State.

6. A Central Scene Entity (below) is planned for each scene Value of the endpoint that has at least one known Event name.

One registration contains all eligible endpoint Entities for the node. Registration order is endpoint number ascending, with power and brightness first and then Central Scene Entities in ascending scene key per endpoint. A scene Entity counts as a valid plan for node eligibility. More than 64 planned Entities makes that node unsupported rather than splitting one physical node across Devices.

Device kind is `light` when any brightness Entity exists and `relay` otherwise. Device name is the trimmed node name, then trimmed device label, then `Z-Wave Node <nodeID>`. Root Entity names are `Power` and `Brightness`; endpoint Entities prefix a valid endpoint label, falling back to `Endpoint <N>`. Names longer than Hearth's bound are rejected, never truncated.

### Central Scene Entity Events

Central Scene taps are Entity Events, not State, so an Automation can use the existing `entity_event` Trigger. No Core or Automation change is involved. A scene Entity is the event-source Entity of GLOSSARY.md: a `hearth.enum_event/v1` Entity with `Events.Names` only, no State and no Operations.

**Planning.** One Entity per node, endpoint, and scene Value: Command Class 91, property `scene`, a `propertyKey` that is a JSON string of 1–8 decimal digits (for example `"001"`), and non-empty `metadata.states`. Property `slowRefresh`, any other property, a numeric or missing `propertyKey`, invalid metadata, and a scene Value reported twice on one endpoint plan nothing. The Entity key is `scene_<key>` (`scene_001-ep1` on endpoint 1), the external ID is `<homeID>/node/<nodeID>/ep/<endpoint>/scene/<key>`, and the name is the trimmed metadata `label` (for example `Scene 001`), falling back to `Scene <key>`. A non-root endpoint prefixes its endpoint label as power and brightness do. The operator can rename a scene Entity in Hearth.

**Event names.** Each `metadata.states` entry maps a numeric Value to a Z-Wave JS label. Known labels map to Event names; unknown labels and non-numeric state keys are omitted, and a scene with no known label plans no Entity. Event names are ordered by Value.

| Z-Wave JS label | Event name |
|---|---|
| `KeyPressed` | `pressed` |
| `KeyReleased` | `released` |
| `KeyHeldDown` | `held` |
| `KeyPressed2x` … `KeyPressed5x` | `pressed_2x` … `pressed_5x` |

The plan keeps the Value-to-name map used to decode notifications.

**Live taps only.** A scene Value in a snapshot is the last tap, not an occurrence: snapshots never produce Entity Events. A live `value notification` Event carries `commandClass`, `endpoint`, `property`, `propertyKey`, and `value`. The Adapter routes it through a scene route table keyed by node, endpoint, and scene key, separate from the State route table, so a keyed scene Value cannot alias a State or Command route. A `value` that is an integral number in the plan's map publishes exactly one Entity Event through `Session.PublishEntityEvent`. A value outside the map, a missing or malformed `propertyKey`, an unrouted Value, or a non-integral value publishes nothing and is logged as an ignored Event at debug level.

**Ordering and buffering.** Entity Events share the generation's publication FIFO with ordinary Observations, so they publish in reader order and never block the coordinator loop. An Event that arrives during reconciliation is buffered with the other Events and published after activation. A failed publication ends the runtime like a failed Observation publication.

**Held repeats.** Repeated `held` notifications are published as received, without deduplication or collapsing.

**Not supported.** Battery-powered and sleeping remotes remain excluded by node eligibility. A scene Entity has no Operations, so a Command to it is rejected.

### Reconciliation

The start-listening snapshot is the complete inventory authority for one connection generation. The Adapter:

1. loads all owned mappings;
2. validates network identity;
3. plans and registers every eligible node;
4. builds one immutable route snapshot keyed by canonical Entity ID;
5. marks mappings for missing nodes, incomplete nodes, and removed capabilities unavailable;
6. reports healthy and waits for acknowledgement;
7. publishes explicit current availability;
8. publishes valid snapshot Observations in registration order;
9. activates live Events and Commands already buffered by the client/runtime coordinator.

The server's `start_listening` implementation sends the state result and enables Events synchronously without an intervening await. The Adapter still queues frames received while reconciliation is in progress. A bounded queue overflow fails the connection; no Event is silently dropped.

A later node-added, node-removed, ready, interview-completed, value-removed, metadata-updated, wake-up, sleep, alive, or dead Event ends the current generation. A relevant Binary Switch or Multilevel Switch `value added` Event does the same; unrelated Values do not. The Adapter invalidates every route before reconnecting and rebuilds registration, routes, and availability from a new complete snapshot. Nodes without eligible plans receive no zero-Entity registration; their owned mappings report unavailable. This interrupts Commands for other nodes during reconciliation and adds a reconnect delay and full snapshot read for each relevant change. Omission never deletes a Hearth Device, Entity, State, history, or Binding.

## State projection

Snapshot `currentValue` fields and live `value updated` events produce ordinary typed Observations. A relevant `value added` event instead causes a fresh snapshot reconciliation. Each snapshot or event frame receives one Adapter-owned UTC receive time at the WebSocket boundary, before SDK registration. Z-Wave JS server supplies no source timestamp used by this schema, so `SourceUpdatedAt` is nil.

- Binary Switch `currentValue` JSON `true`/`false` maps directly to Hearth power.
- Multilevel Switch integral `currentValue` from 0 through 99 maps directly to Hearth brightness.
- When Multilevel Switch owns power, the same current-value report maps zero to false and 1–99 to true.
- A frame that maps to both power and brightness publishes power first.
- Numeric strings, fractions, non-finite values, 255 as current State, null, and values outside the planned support are diagnosed and skipped per Entity.
- `targetValue` is never State and never satisfies a Command.
- The Adapter keeps no cross-frame State assembly cache and never infers brightness from Binary Switch power.

An upstream post-set `value updated` event may be optimistic because Z-Wave JS server enables value-update emission after set by default. Such an event may be an ordinary Observation, consistent with Hearth's rule that an Observation is a report rather than physical proof, but it is never Command-linked. The subsequent correlated poll result is the Command evidence.

## Adapter health and Entity availability

The Adapter remains `unknown` until it has connected, negotiated schema 29, validated one Home ID, received and reconciled the complete snapshot, and installed routes. An empty network with a valid complete snapshot is healthy.

Adapter unhealthy reasons:

```text
hearth.external_system_unavailable
adapter.hearth-adapter-zwavejs.incompatible_protocol
adapter.hearth-adapter-zwavejs.invalid_snapshot
adapter.hearth-adapter-zwavejs.network_identity_mismatch
```

Connection refusal, WebSocket close including server code 1013 while the driver is not ready, read/write failure, and handshake or connection-owned request timeout use `hearth.external_system_unavailable`. An unanswered, abandonable `node.poll_value` ends only its Command attempt, not the connection generation. A schema range excluding 29 uses `incompatible_protocol`. Malformed version/snapshot data uses `invalid_snapshot`. An unhealthy transition invalidates routes before reporting health and clears active connection work. Static configuration failures and terminal SDK fencing terminate the process; upstream failures reconnect with bounded exponential backoff and jitter, reset only after completed reconciliation.

Node status values follow Z-Wave JS `Unknown`, `Asleep`, `Awake`, `Dead`, and `Alive` semantics. For each current Entity:

- ready plus `Awake` or `Alive` reports available;
- `Dead` reports unavailable with `adapter.hearth-adapter-zwavejs.node_dead`;
- `Asleep` invalidates v1 Command routes and reports unavailable with `adapter.hearth-adapter-zwavejs.node_asleep`;
- not ready or an incomplete interview reports unavailable with `adapter.hearth-adapter-zwavejs.node_not_ready`;
- a previously known node absent from the snapshot reports unavailable with `adapter.hearth-adapter-zwavejs.node_missing`;
- a previously known Entity absent from the current plan reports unavailable with `adapter.hearth-adapter-zwavejs.capability_missing`;
- a new node with `Unknown` status remains unknown; a previously assessed node returning to `Unknown` reports unavailable with `adapter.hearth-adapter-zwavejs.node_unknown`.

Availability itself is advisory and never gates Command dispatch. Independently, v1 route eligibility permits only `Awake` or `Alive` nodes; recovery requires a fresh eligible snapshot. Status Events recycle the entire connection rather than issuing immediate per-node availability reports. Recovery reports healthy first, then sends fresh availability batches of at most 256 in owned-mapping order.

## Command runtime and correlation

A private serial runtime coordinator owns connection generations, immutable routes, per-node FIFO queues, active attempts, protocol request completions, buffered Events, and deadline timers. Blocking SDK calls and WebSocket requests run outside the coordinator loop in tracked goroutines. Queue time consumes the existing absolute Hearth deadline. Different nodes may execute concurrently; one node executes one Command at a time. Dispatch occurs only through an eligible always-listening route and only while the Command deadline remains open. Once a SetValue request has been written, Z-Wave JS exposes no cancellation primitive for the remote radio transaction: the deadline bounds Hearth acceptance and outcome, not proof that a timed-out physical effect can never occur later. A timed-out SetValue request closes that connection generation and is diagnosed as an ambiguous upstream attempt; this residual limitation is explicit rather than treated as successful dispatch.

For power or brightness `set`:

1. Resolve the canonical Entity against the current connection generation's immutable routes.
2. Decode parameters once with the generated `powerv1` or `brightnessv1` codec and validate against the Entity's support.
3. Send correlated `node.set_value` to the planned target Value ID. Binary power sends a boolean; multilevel brightness sends 0–99; multilevel power sends 0 for off or 255 for on.
4. A transport failure or missing node invalidates the generation and rejects the unaccepted Command as unavailable. A deterministic upstream value rejection uses `Responder.Reject`.
5. Require a recognized successful SetValue status, then call `Responder.Accept` and retain its `CommandEvidence` beyond handler return.
6. Immediately send correlated `node.poll_value` for the planned current Value ID.
7. Decode every successful poll result through the same State translator and publish the commanded Entity through `CommandEvidence.PublishObservation`, even when it does not yet match. Publish ordinary Observations for sibling Entities derived from that same current Value ID. Linked and ordinary publications share one per-generation FIFO worker so a newer update cannot be overwritten by an older delayed poll. The queue holds at most 1024 pending batches plus one active batch. Overflow invalidates routes, cancels and joins the worker, discards pending batches, and reconnects for a fresh snapshot. Startup snapshot publication remains separate while live Events are buffered. A matching linked value satisfies the Command in Core.
8. If a poll does not match, schedule another bounded poll without depending on an upstream Event. A relevant `value updated` event can accelerate verification, but is never Command-linked evidence. Coalesce polls to at most one per 250 ms. Stop after matching linked evidence, route/generation invalidation, or the absolute deadline. A failed linked publication keeps the accepted attempt's node FIFO slot until evidence or its deadline; superseded publication completions cannot end a newer attempt.

The Adapter never claims that SetValue acceptance, supervision success, a target value, or an emitted post-set update proves the physical result. A SetValue status `Working` may therefore remain active until polling reaches the requested value or Core's ten-second Entity-type deadline expires.

A route change, WebSocket loss, or shutdown rejects only attempts not yet accepted. Accepted Commands receive no second response and naturally time out if no linked poll result can be published. A poll publication with an ambiguous JetStream acknowledgement is retried by the SDK using its original Observation identity.

## Module interfaces and implementation shape

### Adapter module

Owner: `adapters/zwavejs/provider/adapter.go`.

```go
type Session interface {
    ListOwnedMappings(context.Context, adapter.OwnedMappingPageRequest) (adapter.OwnedMappingPage, error)
    Register(context.Context, adapter.Registration) (adapter.Binding, error)
    SetHealth(context.Context, adapter.HealthReport) error
    ReportEntityAvailability(context.Context, []adapter.EntityAvailabilityReport) error
    PublishObservation(context.Context, adapter.Observation) (adapter.ObservationID, error)
    PublishEntityEvent(context.Context, adapter.EntityEvent) (adapter.EntityEventID, error)
}

type Config struct {
    URL string
}

func New(session Session, config Config, logger *slog.Logger) (*Adapter, error)
func (zwave *Adapter) Run(context.Context) error
func (zwave *Adapter) HandleCommand(context.Context, adapter.Command, adapter.Responder) error
```

`PublishEntityEvent` serves only the Central Scene event-source Entities. The consuming package defines this minimal SDK seam.

### Private WebSocket seam

Owner: `adapters/zwavejs/provider/client.go`.

```go
type zwaveDialer interface {
    Dial(context.Context, string, int, map[string]string) (zwaveConnection, error)
}

type zwaveConnection interface {
    StartListening(context.Context) (serverVersion, networkSnapshot, error)
    SetValue(context.Context, int, valueID, json.RawMessage) (setValueStatus, error)
    PollValue(context.Context, int, valueID) (pollValueResult, error)
    Events() <-chan receivedEvent
    Lost() <-chan error
    Close()
}

type receivedEvent struct {
    Event      serverEvent
    ReceivedAt time.Time
    receipt    <-chan struct{}
}

type pollValueResult struct {
    Value      json.RawMessage
    ReceivedAt time.Time
    Receipt    chan struct{}
}
```

The client puts a receipt marker in the reader-ordered Event stream for each delivered poll result, including upstream rejections. The coordinator closes that receipt after enqueueing the poll's publications or discarding an unusable result, then resumes buffered Events. A request that fails before a result arrives has no receipt. Production and scripted connections implement this same ordering contract.

The concrete implementation uses the existing `github.com/coder/websocket` dependency and `wsjson`; no Socket.IO or vendor Go client dependency is added.

### Typed Entity plans

Owner: `adapters/zwavejs/provider/entity_plan.go`.

```go
type entityPlan struct {
    Endpoint       int
    Scene          *sceneSource // non-nil for an event-only Central Scene plan; no Observe or PrepareSet
    CurrentValueID valueID
    TargetValueID  valueID
    Descriptor     adapter.EntityDescriptor
    Observe        func(string, time.Time, json.RawMessage) (adapter.Observation, error)
    PrepareSet     func(json.RawMessage) (preparedSet, error)
}

type routeSnapshot struct {
    ByEntityID map[string]entityRoute
    ByValueID  map[upstreamValueKey][]entityRoute
    ByScene    map[sceneRouteKey]entityRoute // Central Scene routes only; never in ByValueID
}
```

Concrete plan construction uses generated `sdk/adapter/powerv1` and `sdk/adapter/brightnessv1` descriptors and observations, and `sdk/adapter/enumeventv1` descriptors and Entity Events for scenes (`scene.go`). Command admission uses the generated codecs and support validators; the prepared matcher closes over the typed target. Vendor JSON does not cross this package boundary.

## Project layout

```text
adapters/
└── zwavejs/
    ├── app/
    │   ├── config.go                   # strict YAML and trusted ws:// validation
    │   ├── config_test.go              # config validation table
    │   ├── run.go                      # SDK and Adapter assembly/supervision
    │   ├── run_test.go                 # cancellation and reject-before-connect tests (external test package)
    │   └── run_supervision_test.go     # sibling cancellation and terminal-error tests
    ├── cmd/
    │   └── hearth-adapter-zwavejs/
    │       ├── main.go                 # process flags, logging, signals, config load, app run
    │       ├── cli_config.go           # YAML, environment, and flag precedence
    │       ├── cli_config_test.go
    │       ├── main_integration_test.go
    │       ├── ready.sh                # simulator readiness probe
    │       └── ready_integration_test.go
    ├── provider/
    │   ├── adapter.go                  # Adapter lifecycle, SDK seam, reconnect policy
    │   ├── availability.go             # node status and reconciliation reports
    │   ├── client.go                   # correlated schema-29 WebSocket client
    │   ├── client_test.go              # handshake, routing, limits, malformed frames, disconnects
    │   ├── command.go                  # typed command translation and poll evidence
    │   ├── command_test.go             # set status, FIFO, poll matching, deadlines, route invalidation
    │   ├── discovery.go                # snapshot/node planning, identity, mapping reconciliation
    │   ├── discovery_test.go           # nodes, endpoints, ambiguity, removals, names, network identity
    │   ├── entity_plan.go              # private plans and immutable route snapshots
    │   ├── logging.go                  # safe event/error classifications
    │   ├── observation.go              # current-value translation and typed Observations
    │   ├── scene.go                    # Central Scene event Entities, notification decoding, Entity Event publication
    │   ├── observation_test.go         # binary, 0–99, invalid values, derived power
    │   ├── publication.go              # bounded generation-scoped Observation FIFO worker
    │   ├── publication_test.go         # overflow cancellation and fresh-snapshot recovery
    │   ├── runtime.go                  # generations, routes, per-node queues, event/poll coordination
    │   ├── runtime_regression_test.go  # deadline and generation-boundary regressions
    │   ├── runtime_test.go             # reconnect and concurrency state-machine tests
    │   ├── testhelp_test.go            # fake Session, connection, and clock
    │   └── testdata/
    │       ├── switch-session.jsonl    # sanitized server transcript
    │       └── dimmer-session.jsonl    # sanitized server transcript
    ├── go.mod
    └── go.sum
configs/
└── zwavejs.example.yaml                # loopback-only example
tests/
└── journeys/
    └── zwavejs/
        ├── doc.go
        ├── adapter_services_helpers_integration_test.go
        └── run_integration_test.go     # scripted WS + real NATS/Core public-boundary test
docs/
└── architecture.md                     # accepted Z-Wave JS Adapter constraint
specs/
└── zwave-js-adapter.md                 # implementation contract
README.md                               # setup, safety boundary, supported capabilities, diagnostics
.ko.yaml                                # release image build
.github/workflows/release.yml           # publish adapter image
mise.toml                               # local ko build and simulator adapter tasks
```

No changes are expected in `contracts/v1`, `entitytypes`, `sdk/adapter`, `internal/modules/devices`, database migrations, `docker-compose.yml`, or `web`.

## Deliverables

| ID | Outcome | Effort | Owning paths | Depends on | Acceptance |
|---|---|---:|---|---|---|
| D1 | Schema-29 client and strict config can connect, negotiate, atomically receive a snapshot, route concurrent results, and fail safely | L | `adapters/zwavejs/provider/client.go`, `adapters/zwavejs/app/config.go`, tests | — | A1, A2 |
| D2 | Complete snapshot planning preserves network/node/endpoint identity and registers all valid power/brightness Entities | L | `discovery.go`, `entity_plan.go`, `observation.go`, tests/fixtures | D1 | A3, A4, A5 |
| D3 | Snapshot-based reconciliation, health, availability, reconnect, and topology changes preserve owned mappings without stale routes | L | `adapter.go`, `availability.go`, `runtime.go`, tests | D1, D2 | A6, A7, A8 |
| D4 | Per-node serialized power/brightness Commands use correlated SetValue plus fresh poll evidence under deadline and disconnect races | XL | `command.go`, `runtime.go`, tests | D2, D3 | A9, A10, A11 |
| D5 | Process assembly, packaging, operator documentation, and repository tasks ship the Adapter consistently | M | `adapters/zwavejs/cmd/hearth-adapter-zwavejs`, `adapters/zwavejs/app`, config, README, `.ko.yaml`, release workflow, `mise.toml` | D1–D4 | A12, A13 |
| D6 | Sanitized real network evidence verifies snapshot/event shapes and one approved switch and dimmer round trip without modifying network membership | M | `adapters/zwavejs/provider/testdata`, spec evidence section | D1–D5 | A14, A15 |

## Acceptance criteria

- [ ] **A1:** A compatible version frame negotiates schema 29, `initialize` and `start_listening` results correlate under concurrent requests, and malformed, duplicate, unknown, oversized, or binary frames cannot silently corrupt routing.
- [ ] **A2:** Config accepts only an explicit trusted `ws://host:port` endpoint and rejects credentials, TLS, path variants, queries, fragments, missing ports, and malformed NATS/Adapter values.
- [ ] **A3:** A complete mixed-node snapshot registers every and only valid always-listening Binary Switch and Multilevel Switch endpoint, with deterministic Device kind, ordering, names, keys, external IDs, metadata-type validation, and typed support; sleeping candidates are excluded. Central Scene values plan event-only Entities with mapped Event names.
- [ ] **A4:** Binary power, native 0–99 brightness, and Multilevel-derived power Observations decode exactly; malformed one-Entity values never suppress valid siblings.
- [ ] **A5:** Restart and rename preserve canonical IDs; a different Home ID under an existing Adapter ID is rejected as a network identity mismatch; a changed node ID creates a new Binding, while same-slot node-ID reuse follows the documented disable-and-reconcile operator safety limitation.
- [ ] **A6:** Startup lists all owned mappings, marks missing/incomplete/capability-removed resources unavailable, reports healthy before fresh availability, and publishes snapshot State only after registration.
- [ ] **A7:** Node add/remove/ready/interview/value-remove/metadata/status Events and relevant Binary/Multilevel current/target additions end the active generation and reconcile all routes and availability from a new snapshot. Unrelated Value additions leave Commands and the connection undisturbed; incomplete current/target pairs still trigger reconciliation. Sleeping and zero-Entity plans never receive routes or invalid registration; stale generations never dispatch.
- [ ] **A8:** Connection loss invalidates routes, reports unhealthy, clears in-flight unaccepted work, reconnects with bounded backoff, and requires full fresh reconciliation before recovery reports; a silent handshake times out and backoff resets only after reconciliation completes.
- [ ] **A9:** Binary and multilevel power and brightness Commands publish the exact planned Value ID/value, accept only a documented successful SetValue status, and never use target or value-update events as linked evidence.
- [ ] **A10:** A fresh correlated poll result publishes the commanded Entity through its evidence capability and sibling State as ordinary Observations; matching State satisfies, mismatching State does not, and follow-up polls can satisfy without another Event before the absolute deadline.
- [ ] **A11:** Commands are FIFO per node, concurrent across nodes, consume deadline while queued, never dispatch to a sleeping route, and handle set/poll/result/disconnect/route-change/deadline races without duplicate responses, leaked goroutines, or ordinary/linked double publication; a timed-out in-flight SetValue is recorded as ambiguous rather than accepted.
- [ ] **A12:** A process integration test crosses scripted WebSocket, Adapter, SDK NATS, Core registration/Observation/Command paths, and SQLite-backed reads for one switch and one dimmer.
- [ ] **A13:** The executable, example config, release image lists, README, format, generation, lint, tidy, race tests, and vet pass through `mise run validate`.
- [ ] **A14:** A sanitized read-only capture from the existing network confirms Z-Wave JS UI/server versions, schema range, Home ID shape, node/endpoint/value DTOs, SetValue status encoding, poll result encoding, and event argument shapes without recording DSKs, security keys, household names, or real Home ID.
- [ ] **A15:** After explicit operator approval for each physical actuation, one real binary switch and one real dimmer complete off/on and 0/mid/99 Commands using poll-linked evidence; no inclusion, exclusion, interview, association, configuration, healing, or security operation is sent.

## Test strategy

| Layer | What | How |
|---|---|---|
| Unit | Config, IDs, plans, metadata, State decoders, set encoders, status mapping | Table tests plus property tests for node/endpoint ordering and level round trips |
| Protocol | Handshake, schema negotiation, request correlation, event routing, read limits, closes | Scripted `coder/websocket` server and JSONL transcripts |
| Runtime | Generations, full-snapshot reconciliation, per-node FIFO, deadline, reconnect, poll hints, health/availability order | Deterministic fake connection, fake Session, fake clock; race detector |
| Integration | Public registration, Observation, Command, and read behavior | Scripted WebSocket server + embedded NATS/Core + SQLite repository |
| Fuzz | Snapshot/event decoding and result-envelope classification | Bounded `FuzzZWaveJSSnapshot` and `FuzzZWaveJSEvent` campaigns in `mise.toml` |
| Real device | Existing-network preservation and physical round trip | Read-only capture first; announce exact Commands and obtain explicit approval before actuation |

Go tests should target fault detection: mutate Command Class/property matching, endpoint identity, Home ID comparison, 0/99/255 boundaries, SetValue status acceptance, poll freshness, route generation checks, and health-before-availability ordering. Green helper tests alone do not establish the public boundary; A12 must assert through Core-visible Device/Entity/State/Command reads.

## Risks and mitigations

| Risk | Likelihood | Impact | Mitigation |
|---|---:|---:|---|
| Actual server event or SetValue enum encoding differs from inferred DTOs | Low after source review | High | Schema-29 DTO shapes are now derived from the tagged `zwave-js-server@3.10.1` and `node-zwave-js` sources (see the evidence note), not inferred; D6 still captures the target network's real frames, versions, and frame size, and scripted tests use those shapes |
| `emitValueUpdateAfterSetValue` creates optimistic reports | High | Medium | Never link Events to Commands; poll current Value ID and use the correlated result |
| Full snapshot exceeds the fixed frame limit on a large network | Low | High | Measure target snapshot, keep a documented 16 MiB bound, fail/reconnect rather than truncate |
| Node ID changes or is reused after re-inclusion | Medium | High | New Binding when the ID changes; define same-ID identity as a network slot; require disable-before-removal and defer explicit reconciliation |
| Same Adapter ID points at another controller | Low | High | Home ID in every Binding plus owned-mapping mismatch gate |
| Polling adds Z-Wave mesh traffic or misses slow transitions | Medium | Medium | Serialize per node, poll immediately and after mismatches, coalesce event hints, cap at one per 250 ms, obey ten-second deadline |
| A SetValue already handed to the server may complete after local timeout | Low for always-listening nodes | High | Exclude sleeping nodes, close the failed generation, classify the attempt as ambiguous, and never claim the deadline proves cancellation of radio work |
| WebSocket has no auth/TLS | High | High on untrusted network | Accept plain `ws://` only and document loopback/trusted-private deployment as mandatory |
| Node/endpoint metadata is incomplete or vendor-specific | Medium | Low | Require only exact standard CC/value pairs; isolate malformed capabilities; use deterministic fallback names |

## Success metrics

- Every eligible switch/dimmer on the existing network appears once with stable canonical identity across Adapter and Z-Wave JS UI restarts.
- A switch and dimmer can be observed and controlled with Command outcomes based only on fresh poll evidence.
- No Z-Wave identity, DTO, Command Class, or lifecycle concept is added to Core, wire contracts, Entity types, or persistence.
- The Adapter performs no network-management operation and does not require re-inclusion.

## External references

- Z-Wave JS server API and schema negotiation: <https://github.com/zwave-js/zwave-js-server/blob/3.10.1/README.md>
- Z-Wave JS server API schema history: <https://github.com/zwave-js/zwave-js-server/blob/3.10.1/API_SCHEMA.md>
- Z-Wave JS server snapshot shapes: <https://github.com/zwave-js/zwave-js-server/blob/3.10.1/src/lib/state.ts>
- Z-Wave JS server request handling: <https://github.com/zwave-js/zwave-js-server/blob/3.10.1/src/lib/server.ts>
- Z-Wave JS server schema range: <https://github.com/zwave-js/zwave-js-server/blob/3.10.1/src/lib/const.ts>
- Z-Wave JS server failure encoding: <https://github.com/zwave-js/zwave-js-server/blob/3.10.1/src/lib/error.ts>
- Z-Wave JS server event forwarding: <https://github.com/zwave-js/zwave-js-server/blob/3.10.1/src/lib/forward.ts>
- Z-Wave JS server node commands and `SetValueResult` wrapping: <https://github.com/zwave-js/zwave-js-server/blob/3.10.1/src/lib/node/message_handler.ts> and <https://github.com/zwave-js/zwave-js-server/blob/3.10.1/src/lib/common.ts>
- Z-Wave JS `SetValueStatus` enum: <https://github.com/zwave-js/node-zwave-js/blob/master/packages/cc/src/lib/SetValueResult.ts>
- Binary Switch Command Class: <https://zwave-js.github.io/node-zwave-js/#/api/CCs/BinarySwitch>
- Multilevel Switch Command Class: <https://zwave-js.github.io/node-zwave-js/#/api/CCs/MultilevelSwitch>
- Z-Wave JS UI setup: <https://zwave-js.github.io/zwave-js-ui/#/usage/setup>

## Evidence for source-derived DTO shapes

This note records what has and has not been proved about the upstream wire shapes. It is a source review, **not** a real capture: no live Z-Wave JS UI instance, controller, or physical device was contacted while producing it, and no physical actuation was performed.

Proved by reading tagged upstream sources at `zwave-js-server@3.10.1` and its `zwave-js` peer:

| Claim | Source of truth |
|---|---|
| Server 3.10.1 advertises `minSchemaVersion` 0 and `maxSchemaVersion` 50, so schema 29 is in range | `src/lib/const.ts` |
| Every schema-29 failure result is `{type:"result",success:false,messageId,errorCode:"zwave_error",zwaveErrorCode,zwaveErrorMessage}`; `zwaveErrorCodeName` and a generic `message` appear only from schema 32 | `src/lib/server.ts` `sendResultZWaveError`/`sendResultError`; `src/lib/error.ts` `ErrorCode.zwaveError = "zwave_error"` |
| `node.set_value` returns `{result: SetValueResult}` from schema 29, so a successful frame is `result.result.status` | `src/lib/common.ts` `setValueOutgoingMessage`; `src/lib/node/outgoing_message.ts` |
| `SetValueStatus` is numeric: `NoDeviceSupport` 0, `Working` 1, `Fail` 2, `EndpointNotFound` 3, `NotImplemented` 4, `InvalidValue` 5, `SuccessUnsupervised` 254, `Success` 255 | `node-zwave-js` `packages/cc/src/lib/SetValueResult.ts` |
| `node.poll_value` returns `{value}` from the freshly read Value; `node.get_state` returns `{state: dumpNode(...)}` | `src/lib/node/message_handler.ts` |
| `initialize` accepts `schemaVersion` and `additionalUserAgentComponents` and answers `{}`; `start_listening` answers `{state: ZwaveState}` | `src/lib/incoming_message.ts`; `src/lib/server.ts`; `src/lib/outgoing_message.ts`; `src/lib/state.ts` `dumpState` |
| Controller `node added` and `node removed` put the node dump in `event.node` and send no top-level `nodeId`; schema-29 `node removed` sends `reason`, not `replaced` | `src/lib/forward.ts` |
| `nodeState` carries `nodeId`, numeric `status`, string `interviewStage`, `isControllerNode`, `isListening`, `endpoints[].endpointLabel`, and `values[]` with `metadata` | `src/lib/state.ts` `dumpNode`/`dumpEndpoint`/`dumpValue` |

Not proved, and not claimed: the target household's Z-Wave JS UI version, bundled server version, actual switch and dimmer models, endpoint layout, snapshot size, real Home ID, and real capture of SetValue status or poll results (A14), and any physical actuation (A15). Those remain D6 obligations. The checked-in `adapters/zwavejs/provider/testdata` JSONL files are sanitized fixtures, not captured household traffic.

## Deliverable status

D1 through D5 are implemented. A12 is proved by `TestRunAssemblesProcessAcrossScriptedServerAndCore` in `tests/journeys/zwavejs/run_integration_test.go`, which crosses a scripted WebSocket server, the Adapter, an SDK Session over embedded JetStream NATS, Core registration, Observation, and Command transports, and SQLite-backed reads for one Binary Switch and one Multilevel Switch. No acceptance criterion is marked complete here: A1-A13 require a full `mise run validate` pass on the integrated tree, and A14-A15 require D6 real-network evidence that has not been collected.

## Open questions before implementation

- The target network's exact Z-Wave JS UI version, bundled server version, switch model, dimmer model, endpoint layout, and frame size must be captured in D6. This does not change the architecture unless schema 29 is unavailable.
- The exact JSON representation of schema-29 SetValue statuses is resolved by the evidence note above: `{"result":{"result":{"status":<number>}}}` with the numeric `SetValueStatus` enum. A real capture may still confirm how the target firmware reports `Working` versus `Success`.
- Ordinary post-set Events expose no reliable source discriminator: `zwave-js` removes the internal `source` field while translating value events. V1 therefore links only poll results and treats every value Event as ordinary evidence.
