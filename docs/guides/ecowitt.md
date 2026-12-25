# Connect an Ecowitt station to Hearth

This guide is for an operator connecting a GW2000 gateway and WS90 outdoor
array through Customized Server MQTT and checking read-only measurements.
Run commands from the repository root.

## Prepare the network and gateway

Run NATS and an MQTT broker separately under your own supervision. The gateway
must reach the MQTT listener over the network: a loopback-only listener on
another host cannot receive its uploads. Bind the listener to an approved
private address and restrict access to the trusted private network.

The Adapter uses plain MQTT 3.1.1, with no username, password, TLS, or
WebSocket. It never publishes to MQTT. Keep the gateway, broker, Adapter, NATS,
and unauthenticated Hearth HTTP API inside the trusted boundary; untrusted
network exposure is unsupported. The PASSKEY prevents accidental cross-station
ingestion; it does not secure the MQTT connection.

In the GW2000 **Customized Server** settings, enable MQTT and select the
private broker host and port. Set the topic exactly to `mqtt.topic` and the
upload interval exactly to `station.upload_interval_seconds` in the Adapter
configuration. The configured topic has exactly two segments. The example
topic and its address are placeholders.

The Adapter targets a `GW2000`-prefixed station and a WS90 array. The
[sanitized captured report](../../adapters/ecowitt/provider/testdata/gw2000-ws90-report.txt)
preserves representative field names and shapes from a GW2000B V3.3.2 report;
the [parser test](../../adapters/ecowitt/provider/report_test.go) identifies
its captured firmware provenance. Other firmware is compatible only if its
reports retain the required field semantics. A captured report is not proof
that every firmware or sensor works.

## Configure and start

1. Copy the examples without overwriting existing configurations:

   ```sh
   cp -n configs/hearthd.example.yaml configs/hearthd.yaml
   cp -n configs/ecowitt.example.yaml configs/ecowitt.yaml
   mkdir -p .data
   ```

2. Store the gateway's 32-character hexadecimal PASSKEY in a separate private
   file readable by the Adapter process. A PASSKEY of 32 zeros is invalid.
   Compatible reports include
   `PASSKEY=<value>`. To find it, start the broker and gateway (step 5) and
   read one report from the gateway's topic, for example with
   `mosquitto_sub -h <broker-host> -p <broker-port> -t <topic> -C 1`. Use your secret manager or a private
   editor, not shell history, flags, environment variables, or YAML values.
   Set `station.passkey_file` to its path. The Adapter reads it at startup;
   restart after a change.
3. Set the operator-managed NATS URL in both files. Set `mqtt.url` to the
   broker's explicit host and port and set the topic and upload interval to
   match the gateway. The Adapter accepts `mqtt://` and `tcp://` URLs.
4. Supply Core's selected agent-provider credential through your supervisor or
   secret manager. The example selects OpenAI and needs `HEARTH_OPENAI_API_KEY`.
   Keep the value out of YAML, command arguments, and shell history.
5. Start the brokers and gateway under their own supervision. Start Core:

   ```sh
   go run ./cmd/hearthd --config configs/hearthd.yaml
   ```

6. Choose one Adapter for this `adapter_id`. To use Blood, follow the
   [container instructions](#run-the-native-blood-adapter). To use Go,
   run this command in a separate terminal:

   ```sh
   go run ./adapters/ecowitt/cmd/hearth-adapter-ecowitt --config configs/ecowitt.yaml
   ```

   Flags and `HEARTH_ADAPTER_ECOWITT_` environment settings override YAML;
   use them for non-secret settings only. Stop foreground processes with Ctrl-C
   or use your supervisor. Stop the Adapter before Core.

## Run the native Blood Adapter

Build the `ecowitt` target for your Docker host (`linux/amd64` or `linux/arm64`).
The Adapter subscribes to MQTT 3.1.1 through libmosquitto in the same process.
It needs neither Go nor a sidecar.

```sh
docker build --load -f blood/Dockerfile --target ecowitt -t hearth-adapter-ecowitt-blood:local .
```

Set `HEARTH_CONFIG_DIR` to the absolute path of a private directory containing
`ecowitt.yaml` and `ecowitt-passkey`. Allow the container user `65532:65532`
to read both files. Blood reads the PASSKEY only from a file of at most
4,096 bytes, including surrounding whitespace. After trimming, the value must
contain exactly 32 hexadecimal characters. Set `station.passkey_file` to the
path inside the container, `/run/secrets/ecowitt-passkey`.

In your copy of [the example](../../configs/ecowitt.example.yaml), replace
the loopback addresses with private endpoints reachable from the container,
such as `nats://nats:4222` for `nats_url` and `tcp://mqtt:1883` for `mqtt.url`.
Replace `hearth` in the command below with your private Docker network.
The container needs no inbound ports.

In YAML and overrides, set `station.upload_interval_seconds` to an unquoted
decimal integer from 8 to 600 without leading zeros. For example, `010`
means octal 8. Each topic segment must be 1 to 63 characters long.
Use lowercase ASCII letters
and digits. After the first character, you can also use `-` and `_`.

Flags override `HEARTH_ADAPTER_ECOWITT_` environment settings, which
override YAML. For example, `--station-passkey-file` sets the path only.
If you export [Telemetry](telemetry.md#turn-telemetry-on), pass the `OTEL_*`
variables explicitly to Docker and use OTLP/HTTP JSON (`http/json`).

If you are switching from Go, record the Device and Entity IDs in Core and
keep the same `adapter_id` and station. Disable automatic restart and stop
Go before starting Blood. Never run both with the same `adapter_id`.

```sh
docker run -d --name hearth-ecowitt-blood --network hearth \
  --read-only --user 65532:65532 --stop-signal SIGTERM --stop-timeout 20 \
  --mount "type=bind,src=$HEARTH_CONFIG_DIR/ecowitt.yaml,dst=/etc/hearth/ecowitt.yaml,readonly" \
  --mount "type=bind,src=$HEARTH_CONFIG_DIR/ecowitt-passkey,dst=/run/secrets/ecowitt-passkey,readonly" \
  hearth-adapter-ecowitt-blood:local --config /etc/hearth/ecowitt.yaml
```

Wait for a fresh heartbeat and a live report. [Inspect measurements](#inspect-measurements)
to confirm health, availability, and the original IDs. To roll back, run
`docker stop hearth-ecowitt-blood` and wait for exit. Restart Go with the
original settings and repeat the checks.

## Inspect measurements

The example uses Core at `127.0.0.1:8080` and Adapter ID `ecowitt`. Adjust
these read-only requests for your deployment and follow pagination as needed:

```sh
curl -fsS http://127.0.0.1:8080/v1/adapters/ecowitt
curl -fsS http://127.0.0.1:8080/v1/devices
curl -fsS http://127.0.0.1:8080/v1/entities
```

The Adapter registers `gateway` and `outdoor-array` slots before connecting to
MQTT. Their Entities are read-only. Health becomes healthy only after a live,
non-retained, non-duplicate, valid compatible report on the configured topic.
After an MQTT disconnect, queued Observations can still reach history.
The station stays unhealthy until the Adapter receives a fresh compatible
report on the new connection.
After three upload intervals without an accepted report, check for
`station_silent` (48 seconds with the example settings).

A valid measurement establishes that Entity's availability. A measurement
that is absent or invalid for three configured upload intervals becomes
unavailable. A never-observed Entity remains unknown until its first valid
measurement or three intervals after the first accepted report. State alone
does not prove current availability.

Identity belongs to the configured slot, not replaceable radio hardware.
Replacing hardware in a slot preserves canonical IDs and therefore asserts
that it represents the same household station. Use a different `adapter_id`
for a separately meaningful station. See [architecture](../architecture/architecture.md)
and the [Entity schemas](../../sdk/entitytypes/) for measurements and units.

## Troubleshoot

- For `hearth.external_system_unavailable`, check the broker URL, private
  listener, and network path from the Adapter.
- For `station_silent`, check gateway power, broker reachability, Customized
  Server topic, and matching upload cadence. Verify the PASSKEY file matches
  without exposing its contents.
- For `measurement_stale` or an unknown Entity, inspect the gateway's sensor
  and firmware. Retained, wrong-topic, wrong-PASSKEY, incompatible, malformed,
  or duplicate reports cannot establish fresh evidence. One invalid measurement
  does not invalidate an otherwise valid sibling.
- Avoid collecting raw payloads or the station topic in public diagnostics:
  they can contain the PASSKEY or station MAC.
