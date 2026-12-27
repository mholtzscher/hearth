# Connect an Ecowitt station to Hearth

This guide is for an operator connecting a GW2000 gateway and WS90 outdoor
array through Customized Server MQTT and checking read-only measurements. The
`hearthd` daemon includes the Ecowitt Adapter as a configured Adapter entry.
Run commands from the repository root.

## Prepare the network and gateway

Run an MQTT broker separately under your own supervision. The `hearthd` daemon
runs the Ecowitt Adapter in-process and connects to this broker as an MQTT
subscriber; there is no separate Adapter process or message broker for Hearth.
The gateway must reach the MQTT listener over the network: a loopback-only
listener on another host cannot receive its uploads. Bind the listener to an
approved private address and restrict access to the trusted private network.

The Adapter uses plain MQTT 3.1.1, with no username, password, TLS, or
WebSocket. It never publishes to MQTT. Keep the gateway, broker, daemon, and
unauthenticated Hearth HTTP API inside the trusted boundary; untrusted
network exposure is unsupported. The PASSKEY prevents accidental cross-station
ingestion; it does not secure the MQTT connection.

In the GW2000 **Customized Server** settings, enable MQTT and select the
private broker host and port. Set the topic exactly to `mqtt.topic` and the
upload interval exactly to `station.upload_interval_seconds` in the Adapter
configuration. The configured topic has exactly two segments, each a lowercase
slug. The example topic and its address are placeholders.

The Adapter targets a `GW2000`-prefixed station and a WS90 array. The parser
tests in
[`blood/adapters/ecowitt/src/report_tests.blood`](../../blood/adapters/ecowitt/src/report_tests.blood)
use a synthetic report with the GW2000B V3.3.2 identity; a sanitized captured
GW2000B V3.3.2 report preserves representative field names and shapes. Other
firmware is compatible only if its reports retain the required field semantics.
A captured report is not proof that every firmware or sensor works.

## Configure and start

1. Copy [the config example](../../configs/ecowitt.example.yaml) to a private
   daemon configuration file, such as `configs/ecowitt.yaml`, or copy its
   `adapters` entry into your existing `configs/hearthd.yaml`. Create
   `.data` if it does not exist.
2. Store the gateway's 32-character hexadecimal, nonzero PASSKEY in a separate
   private file readable by the daemon process, or name an environment variable
   holding it in `station.passkey_env`. Specify exactly one of
   `station.passkey_file` or `station.passkey_env`; both or neither fails
   startup. Compatible reports include `PASSKEY=<value>`. To find it, start
   the broker and gateway and read one report from the gateway's topic with a
   private client, keeping the output out of shared logs and shell history. Use
   your secret manager or a private editor. Never put the PASSKEY value in YAML,
   flags, command arguments, or logs. The Adapter reads it at startup; restart
   the daemon after a change.
3. Set `mqtt.url` to the broker's explicit host and port and set
   `mqtt.topic` and `station.upload_interval_seconds` to match the gateway.
   The Adapter accepts `mqtt://` and `tcp://` URLs. Set the gateway and
   outdoor-array display names under `station`.
4. Supply the household Agent provider credential through your supervisor or
   secret manager. The example selects OpenAI and needs
   `HEARTH_OPENAI_API_KEY`. Keep Agent keys out of YAML and command arguments.
5. Build and start the daemon from the repository root:

   ```sh
   mise run blood-build
   .data/blood-hearthd/bin/hearthd --config configs/ecowitt.yaml --create
   ```

   Use `--create` only when `sqlite_path` does not exist yet; omit it on every
   later start. Run the daemon in the foreground under your supervisor. SIGINT
   or SIGTERM cancels MQTT work, joins Adapter workers, and closes SQLite.
   Restart the daemon to apply configuration or credential changes. A failed or
   stalled Adapter worker is fenced offline and requires a daemon restart. Stop
   the MQTT broker and gateway under their own supervision.

Adapter entries and `settings` are YAML-only. Household settings resolve from
CLI flags, `HEARTHD_` environment variables, YAML, then defaults; an explicit
`--config` path must exist. There are no Adapter-specific CLI flags or
environment overrides; `station.passkey_env` only names the environment variable
that holds the PASSKEY. Configuration and credential references are validated
before any Adapter worker starts.

Configuration fields are:

| Field | Requirement |
| --- | --- |
| `kind` | Literal `ecowitt` |
| `adapter_id` | Stable subject-safe slug; unique among configured Adapters |
| `settings.mqtt.url` | `mqtt://` or `tcp://` with explicit host and port; no credentials, path, query, or fragment |
| `settings.mqtt.topic` | Exactly two slug segments; match the gateway Customized Server topic |
| `settings.station.gateway_name` | Trimmed display name, 1–128 characters |
| `settings.station.outdoor_array_name` | Trimmed display name, 1–128 characters |
| `settings.station.upload_interval_seconds` | Integer 8–600; match the gateway upload interval |
| `settings.station.passkey_file` or `settings.station.passkey_env` | Exactly one secret reference; 32 hexadecimal characters, not all zero |

## Inspect measurements

The example uses the HTTP API at `127.0.0.1:8080` and Adapter ID `ecowitt`.
Adjust these read-only requests for your deployment and follow pagination as
needed:

```sh
curl -fsS http://127.0.0.1:8080/v1/adapters/ecowitt
curl -fsS http://127.0.0.1:8080/v1/devices
curl -fsS http://127.0.0.1:8080/v1/entities
```

The Adapter registers `gateway` and `outdoor-array` slots before connecting to
MQTT. Their Entities are read-only; the Adapter registers no Commands, Functions,
or notification destinations. Health becomes healthy only after a live,
non-retained, non-duplicate, valid compatible report on the configured topic. A valid
measurement establishes that Entity's availability. A measurement that is absent
or invalid for three configured upload intervals becomes unavailable with
`adapter.hearth-adapter-ecowitt.measurement_stale`. A never-observed Entity
remains unknown until its first valid measurement or three intervals after the
first accepted report. Without an accepted report on the configured topic for
three intervals, health becomes unhealthy with
`adapter.hearth-adapter-ecowitt.station_silent`; a failed or lost MQTT
connection reports `hearth.external_system_unavailable`. State
alone does not prove current availability. Core retains the last State when
evidence becomes unavailable, and missing or invalid measurements never become
zero. A disabled Entity stays disabled across restart; the Adapter reports
availability but skips Observation reports for Entities that registered
disabled.

Identity belongs to the configured slot, not replaceable radio hardware.
Replacing hardware in a slot preserves canonical IDs and therefore asserts
that it represents the same household station. Use a different `adapter_id`
for a separately meaningful station. See [architecture](../architecture/architecture.md)
and [quantity metadata and read units](../reference/units.md) for measurements and units.

## Troubleshoot

- For `hearth.external_system_unavailable`, check the broker URL, private
  listener, and network path from the daemon host.
- For `adapter.hearth-adapter-ecowitt.station_silent`, check gateway power,
  broker reachability, Customized Server topic, and matching upload cadence.
  Verify the PASSKEY matches without exposing its contents.
- For `adapter.hearth-adapter-ecowitt.measurement_stale` or an unknown Entity,
  inspect the gateway's sensor and firmware. Retained, wrong-topic,
  wrong-PASSKEY, incompatible, malformed, or duplicate reports cannot establish
  fresh evidence. One invalid measurement does not invalidate an otherwise
  valid sibling.
- Avoid collecting raw payloads or the station topic in public diagnostics:
  they can contain the PASSKEY or station MAC.

Synthetic tests under `blood/adapters/ecowitt/src` cover report decoding,
identity, unit conversion, availability freshness, subscription generations,
reconnection, and shutdown. The isolated public journey
`scripts/blood-journey --case station` exercises GW2000 reports through a local
MQTT broker and checks registration, health, availability, stale transitions,
and State observations.
