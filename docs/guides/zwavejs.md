# Connect Z-Wave JS to Hearth

This guide is for an operator connecting an existing Z-Wave JS network to
Hearth and inspecting discovery without sending device Commands. Run commands
from the repository root.

## Protect the existing network

Keep the USB controller, network cache, and S0/S2 keys with the operator-managed
Z-Wave JS UI service. Enable its embedded Z-Wave JS server. The Adapter never
reads the keys or performs network management, including inclusion, exclusion,
interviews, healing, configuration, and firmware updates.

The Adapter uses server API schema 29. The server's advertised schema range
must include 29, and the Home ID in its version frame must match the snapshot.
The Adapter accepts an absolute lowercase `ws://` URL with explicit host and
port, no credentials, query, or fragment, and only an empty or root path.
The server has no authentication or TLS, and `wss://` is unsupported. Keep its
listener and the unauthenticated Hearth HTTP API on loopback or a trusted
private network. Untrusted-network exposure is unsupported.

## Configure and start

1. Copy the example without overwriting an existing configuration:

   ```sh
   cp -n configs/zwavejs.example.yaml configs/zwavejs.yaml
   mkdir -p .data
   ```

2. Set `zwave_js.url` to the existing server's trusted `ws://host:port`
   endpoint. The `adapters` list holds the `zwavejs` entry with its stable
   unique `adapter_id`. Disabling optimistic value updates in Z-Wave JS UI is
   recommended, but command satisfaction does not depend on it.
3. Supply Core's selected agent-provider credential through your supervisor or
   secret manager. The example selects OpenAI and needs `HEARTH_OPENAI_API_KEY`;
   do not put its value in YAML, command arguments, or shell history.
4. Build and start the single Hearth daemon. It runs Core, the HTTP API, Agent,
   and all configured Adapters in one process:

   ```sh
   mise run blood-build
   .data/blood-hearthd/bin/hearthd --config configs/zwavejs.yaml --create
   ```

   Use `--create` only when `sqlite_path` names a fresh database. On later
   restarts, omit `--create`:

   ```sh
   .data/blood-hearthd/bin/hearthd --config configs/zwavejs.yaml
   ```

   Household and agent settings also accept flags and `HEARTHD_` environment
   variables, which override YAML; the `adapters` list comes from YAML. Stop the
   daemon with Ctrl-C or your supervisor. Discovery sends no device Commands.

## Inspect discovery and identity

The default example uses `127.0.0.1:8080` and Adapter ID `zwavejs`. Adjust these
read-only requests if you changed either. Each list response holds one page. If
it has `next_cursor`, repeat the same request, keeping its filters, with
`cursor=<next_cursor>` added to the query string:

```sh
curl -fsS 'http://127.0.0.1:8080/v1/adapters/zwavejs'
curl -fsS 'http://127.0.0.1:8080/v1/devices'
curl -fsS 'http://127.0.0.1:8080/v1/entities'
```

The Adapter remains unknown until it negotiates schema 29, validates Home ID,
and reconciles a complete snapshot. A valid empty network can be healthy.
Discovery registers ready, completely interviewed, always-listening,
non-controller nodes with eligible Binary Switch or Multilevel Switch value
pairs. Sleeping and frequently-listening actuators are excluded. Inspect Entity
support and explicit availability before any separately authorized operation.

A snapshot and its routes belong to one connection generation. A status or
topology event such as `sleep`, `dead`, `wake up`, `alive`, node add or remove,
ready, interview, metadata, or a relevant value addition or removal, or a
WebSocket loss ends that generation: Hearth invalidates its routes and in-flight
work, and requires a fresh complete snapshot before routing resumes. Evidence
or routes from the ended generation cannot satisfy a later Command.

Identity is the Home ID and node ID network slot, not immutable hardware
identity. Re-inclusion with a new node ID creates a new Device and leaves the
old one unavailable. A controller can reuse a removed node ID and thus reuse
the old Hearth identity. **Disable the node's Hearth Entities before removing
it**; safe slot reuse requires reconciliation support that is not yet present.
To disable one Entity, send
`PATCH /v1/entities/<entity_id>` with `Content-Type: application/merge-patch+json`
and body `{"enabled":false}`. Repeat for each Entity that
`GET /v1/entities?device_id=<device_id>` lists for the node, following
`next_cursor` with `GET /v1/entities?device_id=<device_id>&cursor=<next_cursor>`.
If owned mappings have another Home ID, the Adapter registers nothing and
reports `network_identity_mismatch`. Restore the intended endpoint or use a
new `adapter_id` for a different network.

## Use Central Scene taps in Automations

A switch with Central Scene support (Command Class 91) gets one event Entity per
scene, named "Scene 001", "Scene 002", and so on, besides its power and
brightness Entities. A scene Entity has no State and no Commands; each tap is
an Entity Event. Rename them in Hearth to match the hardware, for example "Top
paddle". Event names are `pressed`, `released`, `held`, `pressed_2x`,
`pressed_3x`, `pressed_4x`, and `pressed_5x`. A scene offers only the names
its device reports.

To react to a tap, give an Automation an `entity_event` Trigger on the scene
Entity and the Event name, such as `pressed_2x`. Taps made while the Adapter
is disconnected are not replayed, and the scene's last tap in the Z-Wave JS
snapshot is not an Event. A held paddle sends repeated `held` Events, one per
notification from the device, so make the Automation tolerate repeats.

Only always-listening nodes are planned. Battery-powered remotes are not
supported yet. A scene that appears later, for example after re-interviewing a
switch, reconnects to the server once to register it.

## Understand Command evidence

Commands to one node are serialized; Commands to different nodes can run
concurrently. Power and brightness Commands are accepted only after a recognized
successful `node.set_value` result. Satisfaction requires a fresh correlated
`node.poll_value` report; a post-set update event can be optimistic and is not
linked evidence. A timed-out write closes the connection generation and requires
a fresh snapshot, but may still complete later because Z-Wave JS cannot cancel
work already handed to the driver. Re-read State and Command history before
deciding what to do; do not assume a timeout prevented a physical effect.
Brightness requests use percentages; native 0–99 level conversion means a
requested 50% can report 51% and still satisfy the Command.

To inspect an existing Command and Entity, replace the placeholders:

```sh
curl -fsS 'http://127.0.0.1:8080/v1/commands/<command_id>'
curl -fsS 'http://127.0.0.1:8080/v1/entities/<entity_id>'
```

Read-only discovery and State projection have been smoke-tested against a live
Home Assistant Z-Wave JS app. Physical Commands remain unvalidated; the scripted
WebSocket tests in
[`adapter_tests.blood`](../../blood/adapters/zwavejs/src/adapter_tests.blood) and
[`command_tests.blood`](../../blood/adapters/zwavejs/src/command_tests.blood)
are synthetic and do not prove physical compatibility. The
[open hardware acceptance spec](../../specs/zwave-js-adapter.md#acceptance-criteria)
describes the missing sanitized evidence and explicitly approved switch and
dimmer trials. Do not perform those trials without authorization.

## Troubleshoot

- For `hearth.external_system_unavailable`, check the server listener, URL,
  and network path. For `incompatible_protocol`, check that the server's schema
  range includes 29. For `invalid_snapshot`, inspect the Z-Wave JS driver logs.
- For `network_identity_mismatch`, check the controller and Adapter ID before
  changing any mappings. Do not silently reuse an existing network identity.
- A missing or unavailable node may be asleep, dead, not ready, incompletely
  interviewed, or missing an eligible value pair. Inspect Adapter logs and
  the server's node status.
- After a Command timeout, inspect the node's `currentValue`, its reachability,
  and the retained Command outcome. A timeout does not cancel radio work.
