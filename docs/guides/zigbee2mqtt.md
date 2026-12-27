# Connect Zigbee2MQTT to Hearth

This guide is for an operator connecting an existing Zigbee2MQTT installation
to Hearth and checking discovery without sending device Commands. Run commands
from the repository root.

## Prepare the services

Run Zigbee2MQTT, its coordinator, and an MQTT broker under your own supervision.
Hearth runs as one `hearthd` process containing Core and the Zigbee2MQTT
Adapter. The Adapter uses
MQTT 3.1.1 over plain `mqtt://` or `tcp://` with an explicit host and port. It
has no MQTT authentication or TLS settings. Keep MQTT, the Zigbee2MQTT management
endpoint, and the unauthenticated Hearth HTTP API on loopback or a trusted
private network. An untrusted network is unsupported. The Adapter's tests
include captures from Zigbee2MQTT 2.13.0 and 2.14.1 as well as synthetic shapes,
and its journey peer uses a local `mosquitto` broker
([`zigbee_peer.py`](../../blood/tests/zigbee_peer.py)). Other versions must
provide compatible retained payloads and behavior.

Configure Zigbee2MQTT so its effective retained `bridge/info` reports:

```yaml
mqtt:
  version: 4
availability:
  enabled: true
device_options:
  optimistic: false
```

Each device `friendly_name` must be one valid UTF-8 MQTT topic level of
1–255 bytes, without `/`, `+`, `#`, or NUL, and cannot be `bridge`. Spaces and
non-ASCII characters are allowed. Use the Zigbee2MQTT `description` for a
different display name. The Adapter's `mqtt.base_topic` must be a subject-safe
slug, not a multi-level topic. See the
[friendly-name validator](../../blood/adapters/zigbee2mqtt/src/inventory.blood)
and [configuration validation](../../blood/hearthd/src/network_settings.blood).

## Configure and start

1. Copy the example without overwriting an existing configuration:

   ```sh
   cp -n configs/zigbee2mqtt.example.yaml configs/zigbee2mqtt.yaml
   mkdir -p .data
   ```

2. Set `mqtt.url` and `mqtt.base_topic` in `configs/zigbee2mqtt.yaml` to match
   Zigbee2MQTT. The `adapters` list holds the `zigbee2mqtt` entry with its
   stable unique `adapter_id`. `mqtt.url` must name an explicit host and port
   with no credentials, path, query, or fragment. The loopback address is a
   placeholder, not a provisioned broker.
3. Supply Core's selected agent-provider credential through your supervisor or
   secret manager. The example selects OpenAI and needs `HEARTH_OPENAI_API_KEY`;
   do not put its value in YAML, command arguments, or shell history.
4. Start the broker and Zigbee2MQTT separately under your supervisor, then build
   and start the single Hearth daemon:

   ```sh
   mise run blood-build
   .data/blood-hearthd/bin/hearthd --config configs/zigbee2mqtt.yaml --create
   ```

   Use `--create` only when `sqlite_path` names a fresh database. On later
   restarts, omit `--create`:

   ```sh
   .data/blood-hearthd/bin/hearthd --config configs/zigbee2mqtt.yaml
   ```

   Household and agent settings also accept flags and `HEARTHD_` environment
   variables, which override YAML; the `adapters` list comes from YAML. Stop the
   daemon with Ctrl-C or your supervisor.

## Discover and inspect

The default example uses `127.0.0.1:8080` and Adapter ID `zigbee2mqtt`. Adjust
these read-only requests if you changed either. Follow pagination when needed.

```sh
curl -fsS http://127.0.0.1:8080/v1/adapters/zigbee2mqtt
curl -fsS http://127.0.0.1:8080/v1/devices
curl -fsS http://127.0.0.1:8080/v1/entities
```

The Adapter stays unknown until Hearth starts it, it connects to MQTT, subscribes,
receives the retained `bridge/state`, `bridge/info`, and `bridge/devices`, and
reconciles registration. A compatible online bridge then becomes healthy. Entity
availability needs an explicit device availability message; State alone does
not establish availability. One IEEE address identifies one Device; endpoints
distinguish its Entity keys, not separate Devices. Friendly names are mutable
routes, not identity. Read the discovered Entity's support and State before
considering any separately authorized operation.

Commands to one Device are serialized; a Command waiting on one Device does not
block another Device. An observed Command becomes `satisfied` only after matching
fresh, non-retained evidence received after dispatch. For an XY or hue/saturation
Command, the requested mode must be active. Each XY coordinate may differ from
the target by up to 200 units (0.0200). Hue may differ by up to 5° (wrapping at
360°) and saturation by up to 5 percentage points. A target already within these
margins of the current color can be satisfied by a report that shows no change.
These margins allow for a lamp adjusting the color to its gamut.

Stateless effects and energy reset instead report `dispatched` after MQTT
acceptance, without proof of a physical effect. The Third Reality bulb
attribute/effect fixture is synthetic; its real startup values and effects are
not established by that fixture. MQTT QoS 1 can duplicate delivery. Hearth does
not automatically retry these effects; inspect Command history before deciding
whether to act again.

Each MQTT connection is a generation. A lost broker connection, rejected
publication, or pending-queue overflow ends that generation: unaccepted Commands
are rejected, buffered reports from that connection are discarded, and the
Adapter reconnects. The next generation must resynchronize from retained bridge
topics before it becomes healthy, and evidence from an ended generation cannot
satisfy a Command.

For an existing Command, replace the placeholders in these read-only requests:

```sh
curl -fsS 'http://127.0.0.1:8080/v1/commands/<command_id>'
curl -fsS 'http://127.0.0.1:8080/v1/entities/<entity_id>'
```

The `refresh_entity` Adapter Function sends a `/get` for an owned, gettable
Entity. Discover its current catalog revision before invoking it. Success means
MQTT PUBACK, not fresh State; do not automatically retry an unknown outcome.
See [Adapter Functions](../reference/adapter-functions.md) for invocation and
history, [architecture](../architecture/architecture.md) for supported
capabilities and evidence, and the
[capability guide](zigbee2mqtt-capabilities.md) for contributors.

## Troubleshoot

- For `hearth.external_system_unavailable`, check the broker listener, URL,
  and network path. For `bridge_offline`, check Zigbee2MQTT and its coordinator.
- For `incompatible_configuration`, check all three effective `bridge/info`
  settings above. For `invalid_inventory`, correct and republish the retained
  bridge information and device inventory.
- Missing devices may have invalid or duplicate identities, unsupported exposes,
  incomplete interviews, or be disabled. Inspect Adapter logs and Zigbee2MQTT
  metadata. Unknown availability requires an explicit availability message.
- A Command timeout means no matching fresh report arrived in time. Check
  whether the device answers `/get` and inspect its current State and Command
  history before considering another action.
